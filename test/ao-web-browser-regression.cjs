#!/usr/bin/env node
/*
 * Read-only browser regression for the embedded AO Web renderer.
 *
 * Run with the existing Web service:
 *   NODE_PATH=/path/to/playwright/node_modules \
 *   AO_WEB_LOGIN_TOKEN=... \
 *   node test/ao-web-browser-regression.cjs
 *
 * The test never reaches a real task write: Chat send is intercepted in the
 * browser and returned as a synthetic 409; TUI receives no character input.
 */

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require("playwright");

const baseURL = (process.env.AO_WEB_BASE_URL ?? "http://127.0.0.1:8080").replace(/\/$/, "");
const token = process.env.AO_WEB_LOGIN_TOKEN;
const screenshotPath = process.env.AO_E2E_SCREENSHOT ?? "/tmp/ao-web-browser-regression.png";
if (!token) throw new Error("AO_WEB_LOGIN_TOKEN is required");

const forbiddenWritePaths = [
	"/send",
	"/steer-or-send",
	"/conversation/messages",
	"/conversation/interrupt",
	"/conversation/approvals/",
	"/conversation/inputs/",
	"/spawn",
	"/projects",
	"/sessions/cleanup",
];
const allowedNonTaskWrites = [
	"/auth/login",
	"/agents/readiness/ensure",
	"/chat-view",
	"/conversation/prompt-suggestion",
];

function apiPath(url) {
	try {
		const parsed = new URL(url);
		return parsed.origin === new URL(baseURL).origin ? parsed.pathname : null;
	} catch {
		return null;
	}
}

function sessionTitle(session) {
	return session.displayName ?? session.title ?? session.name ?? session.id;
}

async function main() {
	const browser = await chromium.launch({ headless: true });
	const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
	const page = await context.newPage();
	const failures = [];
	const forbiddenWrites = [];
	const allowedWrites = [];
	const interceptedInputWrites = [];
	const expectedInputFailures = [];
	const agentVisibilityQueries = [];
	let inputProbeActive = false;
	const sockets = [];
	const consoleErrors = [];
	page.on("request", (request) => {
		const method = request.method();
		const pathname = apiPath(request.url());
		if (pathname === "/api/v1/agents/chat/unavailable") {
			agentVisibilityQueries.push(new URL(request.url()).searchParams.get("agents") ?? "");
		}
		if (["GET", "HEAD", "OPTIONS"].includes(method)) return;
		if (!pathname) return;
		if (pathname === "/auth/login") return;
		if (inputProbeActive && /\/api\/v1\/sessions\/[^/]+\/(send|steer-or-send|conversation\/messages)$/.test(pathname)) {
			interceptedInputWrites.push({ method, pathname });
			return;
		}
		if (allowedNonTaskWrites.some((suffix) => pathname.endsWith(suffix))) {
			allowedWrites.push({ method, pathname });
			return;
		}
		if (forbiddenWritePaths.some((suffix) => pathname.endsWith(suffix) || pathname.includes(suffix))) {
			forbiddenWrites.push({ method, pathname });
		}
	});
	page.on("response", (response) => {
		if (response.status() < 400) return;
		const pathname = apiPath(response.url());
		if (!pathname) return;
		const failure = { method: response.request().method(), status: response.status(), pathname };
		if (inputProbeActive && failure.status === 409 && /\/api\/v1\/sessions\/[^/]+\/(send|steer-or-send|conversation\/messages)$/.test(pathname)) {
			expectedInputFailures.push(failure);
			return;
		}
		failures.push(failure);
	});
	page.on("console", (message) => {
		if (message.type() === "error") consoleErrors.push(message.text());
	});
	page.on("websocket", (socket) => {
		const record = { url: socket.url(), sent: 0, received: 0 };
		sockets.push(record);
		socket.on("framesent", () => record.sent++);
		socket.on("framereceived", () => record.received++);
	});

	const chatProbeResults = [];
	const tuiProbeResults = [];
	async function probeChatInput(session) {
		const chatIntercepted = [];
		const failureCount = expectedInputFailures.length;
		const writeCount = interceptedInputWrites.length;
		await page.route(`**/api/v1/sessions/${session.id}/**`, async (route) => {
			const request = route.request();
			const pathname = new URL(request.url()).pathname;
			if (inputProbeActive && request.method() === "POST" && /\/(send|steer-or-send|conversation\/messages)$/.test(pathname)) {
				chatIntercepted.push(pathname);
				await route.fulfill({
					status: 409,
					contentType: "application/json",
					body: JSON.stringify({ code: "CHAT_STEER_UNCERTAIN", message: "provider may have received this message", requestId: `browser-input-probe-${session.id}` }),
				});
				return;
			}
			await route.continue();
		});
		try {
			await page.goto(`${baseURL}/#/projects/${session.projectId}/sessions/${session.id}`, { waitUntil: "domcontentloaded" });
			await page.waitForTimeout(7_000);
			const chatEditor = page.locator('[aria-label="Message the agent"]:visible');
			assert.equal(await chatEditor.count(), 1, `${session.id}: chat input editor is missing`);
			assert.equal(await chatEditor.getAttribute("role"), "combobox");
			assert.equal(await page.locator('[data-testid="session-terminal"]:visible').count(), 0, `${session.id}: chat mode rendered a TUI terminal`);
			const chatSend = page.locator('[data-telemetry-id="composer.send"]:visible');
			assert.equal(await chatSend.count(), 1, `${session.id}: chat send button is missing`);
			assert.equal(await chatSend.isDisabled(), true, `${session.id}: empty chat input should disable send`);
			await page.waitForTimeout(500);
			assert.ok(agentVisibilityQueries.some((value) => new Set(value.split(",").filter(Boolean)).size === 2 && value.split(",").includes("pi") && value.split(",").includes("opencode")), `unexpected visible agent config: ${JSON.stringify(agentVisibilityQueries)}`);
			await chatEditor.click();
			assert.equal(await page.evaluate(() => document.activeElement?.getAttribute("aria-label")), "Message the agent");
			inputProbeActive = true;
			await page.keyboard.type(`browser-input-probe-${session.id}`);
			assert.equal(await chatSend.isEnabled(), true, `${session.id}: non-empty chat input should enable send`);
			await Promise.all([
				page.waitForRequest((request) => request.method() === "POST" && new RegExp(`/api/v1/sessions/${session.id}/(send|steer-or-send|conversation/messages)$`).test(new URL(request.url()).pathname), { timeout: 10_000 }),
				page.keyboard.press("Control+Enter"),
			]);
			await page.waitForTimeout(1_000);
			assert.equal(chatIntercepted.length, 1, `${session.id}: expected one intercepted chat send, got ${JSON.stringify(chatIntercepted)}`);
			assert.equal(chatIntercepted[0].endsWith("/conversation/messages"), true, `${session.id}: unexpected chat send endpoint`);
			assert.equal(expectedInputFailures.length, failureCount + 1, `${session.id}: simulated chat failure was not surfaced`);
			await page.locator('[role="alert"]:visible').filter({ hasText: "provider may have received this message" }).first().waitFor({ timeout: 10_000 });
			const uncertainStrip = page.locator('[data-testid="unsent-message-strip"]:visible').last();
			assert.equal(await uncertainStrip.count(), 1, `${session.id}: uncertain delivery strip is missing`);
			const uncertainText = await uncertainStrip.innerText();
			assert.match(uncertainText, /Delivery uncertain/);
			assert.doesNotMatch(uncertainText, /Not sent/);
			assert.equal(await uncertainStrip.getByRole("button", { name: "Retry", exact: true }).count(), 0, `${session.id}: uncertain delivery must not offer Retry`);
			assert.deepEqual(interceptedInputWrites.slice(writeCount), [{ method: "POST", pathname: `/api/v1/sessions/${session.id}/conversation/messages` }]);
			chatProbeResults.push({ id: session.id, projectId: session.projectId, kind: session.kind, mode: session.mode, endpoint: chatIntercepted[0], status: 409, upstream: false });
		} finally {
			inputProbeActive = false;
			await page.unroute(`**/api/v1/sessions/${session.id}/**`);
		}
	}

	async function probeTuiInput(session) {
		const socketCount = sockets.length;
		await page.goto(`${baseURL}/#/projects/${session.projectId}/sessions/${session.id}`, { waitUntil: "domcontentloaded" });
		await page.waitForTimeout(10_000);
		const mux = sockets.slice(socketCount).find((socket) => socket.url.endsWith("/mux")) ?? sockets.find((socket) => socket.url.endsWith("/mux") && socket.received > 0);
		assert.ok(mux, `${session.id}: TUI worker did not open the authenticated mux WebSocket`);
		assert.ok(mux.received > 0, `${session.id}: mux received no terminal frames`);
		const terminal = page.locator('[data-testid="session-terminal"]:visible');
		assert.equal(await terminal.count(), 1, `${session.id}: TUI terminal surface is missing`);
		assert.equal(await page.locator('[aria-label="Message the agent"]:visible').count(), 0, `${session.id}: TUI session rendered a Chat composer`);
		const terminalInput = page.locator('[data-testid="session-terminal"]:visible .xterm-helper-textarea[aria-label="Terminal input"]:visible');
		assert.equal(await terminalInput.count(), 1, `${session.id}: TUI terminal input is missing`);
		assert.equal(await terminalInput.getAttribute("tabindex"), "0", `${session.id}: TUI input is not keyboard focusable`);
		await terminalInput.focus();
		assert.equal(await page.evaluate(() => document.activeElement?.getAttribute("aria-label")), "Terminal input");
		const terminalText = await terminal.innerText();
		assert.doesNotMatch(terminalText, /PASS demo terminal is populated for screenshots/);
		tuiProbeResults.push({ id: session.id, projectId: session.projectId, kind: session.kind, mode: session.mode, mux: { url: mux.url, sent: mux.sent, received: mux.received }, characterInput: false });
	}

	try {
		await page.goto(`${baseURL}/`, { waitUntil: "domcontentloaded" });
		const login = page.locator('input[name="token"]');
		if (await login.count()) {
			await login.fill(token);
			await page.locator('button[type="submit"]').click();
		}
		await page.getByText("Projects", { exact: true }).waitFor({ timeout: 20_000 });
		await page.waitForTimeout(3_000);

		const projects = await page.evaluate(async () => (await fetch("/api/v1/projects")).json());
		const sessions = await page.evaluate(async () => (await fetch("/api/v1/sessions")).json());
		const projectIds = new Set((projects.projects ?? []).map((project) => project.id));
		assert.ok(projectIds.has("ao-web"), "real ao-web project is missing");
		assert.ok(projectIds.has("orchestrator"), "real orchestrator project is missing");
		assert.ok(projectIds.has("openshell-credential-bridge"), "real bridge project is missing");
		assert.equal(await page.getByText("Sign in", { exact: true }).count(), 0, "Cloud sign-in entry leaked into Web mode");

		// The project-level Orchestrator button must open an existing real session.
		const orchestratorSession = (sessions.sessions ?? []).find((session) => session.projectId === "orchestrator" && session.kind === "orchestrator");
		assert.ok(orchestratorSession, "real orchestrator session is missing");
		await page.getByRole("button", { name: "Open orchestrator orchestrator" }).click();
		await page.waitForURL(/#\/projects\/orchestrator\/sessions\//, { timeout: 20_000 });
		await page.waitForTimeout(5_000);
		const openedOrchestratorId = page.url().match(/\/sessions\/([^/?#]+)$/)?.[1];
		const openedSessions = await page.evaluate(async () => (await fetch("/api/v1/sessions")).json());
		const openedOrchestrator = (openedSessions.sessions ?? []).find((session) => session.id === openedOrchestratorId);
		assert.ok(openedOrchestrator, "Orchestrator button opened a session missing from real session data");
		assert.equal(openedOrchestrator.projectId, "orchestrator");
		assert.equal(openedOrchestrator.kind, "orchestrator");
		const orchestratorBody = await page.locator("body").innerText();
		assert.match(orchestratorBody, /Agent Reports|Message the agent/, "Orchestrator session surface did not render");
		assert.doesNotMatch(orchestratorBody, /PASS demo terminal is populated for screenshots/);

		// Cross-role Chat input matrix. Both sends are intercepted in the browser;
		// neither reaches the BFF/daemon or creates a real turn.
		assert.equal(openedOrchestrator.mode, "chat", "Orchestrator button did not open a Chat session");
		const chatWorker = (sessions.sessions ?? []).find((session) => session.kind === "worker" && session.mode === "chat" && ["idle", "working"].includes(session.status) && !session.isTerminated);
		assert.ok(chatWorker, "real Chat Worker session is missing");
		await probeChatInput(openedOrchestrator);
		await probeChatInput(chatWorker);

		// Artifacts and Automations must stay visible and backed by real endpoints.
		await page.getByRole("button", { name: "Artifacts", exact: true }).click();
		await page.waitForURL(/#\/artifacts$/, { timeout: 10_000 });
		await page.waitForTimeout(2_000);
		assert.match(await page.locator("body").innerText(), /Artifacts/);
		const keptArtifacts = await page.evaluate(async () => (await fetch("/api/v1/kept-artifacts")).json());
		assert.ok(Array.isArray(keptArtifacts.sets), "kept-artifacts is not a real response");

		await page.getByRole("button", { name: "Automations", exact: true }).click();
		await page.waitForURL(/#\/automations$/, { timeout: 10_000 });
		await page.waitForTimeout(2_000);
		assert.match(await page.locator("body").innerText(), /Automations/);
		const automations = await page.evaluate(async () => (await fetch("/api/v1/automations")).json());
		assert.ok(Array.isArray(automations.automations), "automations is not a real response");

		// Cross-role TUI input matrix. Focus is checked on the real xterm input;
		// no character or Enter key is sent to either working session.
		const orchestratorTui = (sessions.sessions ?? []).find((session) => session.kind === "orchestrator" && session.mode === "tui" && ["idle", "working"].includes(session.status) && !session.isTerminated);
		const workerTui = (sessions.sessions ?? []).find((session) => session.kind === "worker" && session.projectId === "ao-web" && session.mode === "tui" && ["idle", "working"].includes(session.status) && !session.isTerminated);
		assert.ok(orchestratorTui, "real TUI Orchestrator session is missing");
		assert.ok(workerTui, "real TUI Worker session is missing");
		await probeTuiInput(orchestratorTui);
		await probeTuiInput(workerTui);

		assert.equal(chatProbeResults.length, 2, `expected Chat probes for both roles, got ${JSON.stringify(chatProbeResults)}`);
		assert.equal(tuiProbeResults.length, 2, `expected TUI probes for both roles, got ${JSON.stringify(tuiProbeResults)}`);
		assert.equal(interceptedInputWrites.length, 2, `expected two browser-intercepted Chat sends, got ${JSON.stringify(interceptedInputWrites)}`);
		assert.equal(expectedInputFailures.length, 2, `expected two simulated Chat failures, got ${JSON.stringify(expectedInputFailures)}`);
		assert.deepEqual(forbiddenWrites, [], `forbidden task writes occurred: ${JSON.stringify(forbiddenWrites)}`);
		const expectedMissingPreviewFiles = failures.filter((failure) => failure.pathname.includes("/preview/files/"));
		const unexpectedFailures = failures.filter((failure) => !failure.pathname.includes("/preview/files/"));
		assert.deepEqual(unexpectedFailures, [], `unexpected API failures occurred: ${JSON.stringify(unexpectedFailures)}`);
		fs.mkdirSync(path.dirname(screenshotPath), { recursive: true });
		await page.screenshot({ path: screenshotPath, fullPage: true });
		console.log(JSON.stringify({
			baseURL,
			projects: [...projectIds],
			orchestratorSession: { id: openedOrchestrator.id, kind: openedOrchestrator.kind, harness: openedOrchestrator.harness, model: openedOrchestrator.model },
			chatProbes: chatProbeResults,
			tuiProbes: tuiProbeResults,
			agentVisibilityQueries,
			interceptedInputWrites,
			expectedInputFailures,
			allowedNonTaskWrites: allowedWrites,
			forbiddenWrites,
			apiFailures: failures,
			expectedMissingPreviewFiles,
			consoleErrors,
			screenshotPath,
		}, null, 2));
	} finally {
		await browser.close();
	}
}

main().catch((error) => {
	console.error(error.stack ?? error);
	process.exitCode = 1;
});
