#!/usr/bin/env node
// Run after verify-embedded-ui.sh and installing the paired Pi adapter.
// Only the model HTTP endpoint is simulated. The UI, web server, AO and Pi run locally.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const http = require("node:http");
const { randomUUID } = require("node:crypto");
const { execFileSync, spawn } = require("node:child_process");
const { setTimeout: sleep } = require("node:timers/promises");
const { chromium } = require("../official-renderer-v0159/frontend/node_modules/playwright");

const root = path.resolve(__dirname, "..");
const bin = execFileSync("bash", ["scripts/build-synced-daemon.sh"], { cwd: root, encoding: "utf8" }).trim();
fs.accessSync(path.join(bin, "pi-acp"), fs.constants.X_OK);
// Keep Unix socket paths short, including the long IDs of Pi background jobs.
const tmp = fs.mkdtempSync("/tmp/qa");
const home = path.join(tmp, "h");
const data = path.join(tmp, "d");
const token = randomUUID();
const env = {
  PATH: bin + path.delimiter + process.env.PATH, HOME: home, USER: process.env.USER,
  LANG: "en_US.UTF-8", AO_DATA_DIR: data, AO_AGENT: "pi", PI_ACP_DAEMON_IDLE_SECONDS: "2",
  AO_CLOUD_CONTROL_PLANE_URL: "http://127.0.0.1:1", AO_CLOUD_OFFERING: "off",
  AO_TELEMETRY_REMOTE: "off", AO_TELEMETRY_EVENTS: "off", AO_HARNESS_UPDATE_CHECKS: "off", DO_NOT_TRACK: "1",
};
const children = [];
const prompts = [];
const model = http.createServer(async (req, res) => {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  const request = JSON.parse(raw);
  const content = request.messages.at(-1).content;
  const input = typeof content === "string" ? content : content[0]?.text;
  const isTurn = ["First local test", "SLOW queue", "Send when idle", "SLOW steer", "Please steer"].includes(input);
  if (isTurn) prompts.push(input);
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  function emit(delta, finish_reason = null) {
    res.write("data: " + JSON.stringify({
      id: "qa", object: "chat.completion.chunk", created: Math.floor(Date.now()/1000),
      model: request.model, choices: [{ index: 0, delta, finish_reason }],
    }) + "\n\n");
  }
  emit({ role: "assistant", content: isTurn ? "LOCAL_" : "QA " });
  if (isTurn && input.includes("SLOW")) await sleep(5000);
  emit({ content: isTurn ? "PI_OK" : "session" });
  emit({}, "stop");
  res.end("data: [DONE]\n\n");
});

async function listen(server) {
  await new Promise((resolve, reject) => server.once("error", reject).listen(0, "127.0.0.1", resolve));
  return server.address().port;
}
async function start(config) {
  const daemon = !config;
  const probe = http.createServer();
  const port = await listen(probe);
  await new Promise(resolve => probe.close(resolve));
  const url = "http://127.0.0.1:" + port;
  const fd = fs.openSync(path.join(tmp, "test.log"), "a");
  const child = spawn(daemon ? path.join(bin, "ao") : path.join(tmp, "web"),
    daemon ? ["serve", "--foreground", "--port", String(port)] : [], {
      env: { ...env, ...config, AO_WEB_LISTEN: "127.0.0.1:" + port },
      cwd: tmp, stdio: ["ignore", fd, fd],
    });
  fs.closeSync(fd);
  children.push(child);
  for (let n = 0; n < 150; n++) {
    assert.equal(child.exitCode, null, "server exited during startup");
    const response = await fetch(url + "/healthz", { signal: AbortSignal.timeout(1000) }).catch(() => null);
    if (response?.ok) {
      const info = await response.json();
      assert.equal(info.pid, children[0].pid);
      assert.equal(fs.realpathSync(info.workingDirectory), fs.realpathSync(data));
      return url;
    }
    await sleep(200);
  }
  throw new Error("server did not become ready");
}

async function check(browser, base, login) {
  const p = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  p.setDefaultTimeout(16000);
  const button = name => p.getByRole("button", { name, exact: true }).first();
  const text = value => p.getByText(value, { exact: true }).first();
  const problems = [];
  let signingOut;
  p.on("pageerror", err => problems.push(err.message));
  p.on("response", r => {
    if (r.status() < 400) return;
    if (r.status() === 409 && r.request().method() === "POST" && r.url() === base + "/api/v1/sessions") return;
    // An in-flight poll can reach the protected server after logout revoked its cookie.
    if (r.status() === 401 && new URL(r.url()).origin === signingOut) return;
    problems.push(r.status() + " " + r.url());
  });
  for (const host of ["localhost", "127.0.0.1"]) {
    await p.goto(login.replace("127.0.0.1", host), { waitUntil: "domcontentloaded" });
    await p.getByLabel("Web token").fill(token);
    await button("Log in").click();
    await text("daemon ready").waitFor({ state: "attached" });
    await p.reload({ waitUntil: "domcontentloaded" });
    assert.equal(await p.evaluate(async () => (await (await fetch("/auth/me")).json()).authenticated), true);
    signingOut = new URL(p.url()).origin;
    assert.equal(await p.evaluate(async () => (await fetch("/auth/logout", { method: "POST" })).status), 204);
    await p.reload({ waitUntil: "domcontentloaded" });
    await p.getByLabel("Web token").waitFor();
    assert.equal(await p.evaluate(async () => (await fetch("/api/v1/sessions")).status), 401);
    signingOut = undefined;
  }
  console.log("PASS login, reload and logout on both loopback names");
  await p.goto(base, { waitUntil: "domcontentloaded" });
  await button("Got it").click({ timeout: 3500 }).catch(() => {});
  const send = async msg => {
    const input = p.locator("[contenteditable=true]:visible").last();
    await input.fill(msg);
    await input.press("Enter");
  };
  const create = r => r.request().method() === "POST" && r.url() === base + "/api/v1/sessions";
  const first = p.waitForResponse(create);
  await text("ao-local-probe").waitFor();
  await send("First local test");
  const challenge = await first;
  assert.equal(challenge.status(), 409);
  assert.equal(challenge.request().postDataJSON().mode, "chat");
  assert.equal(challenge.request().postDataJSON().approvalMode, undefined);
  const retry = p.waitForResponse(create);
  await button("Start without approvals").click();
  const created = await retry;
  assert.equal(created.status(), 201);
  assert.equal(created.request().postDataJSON().approvalMode, "bypass-permissions");
  assert.equal(created.request().postDataJSON().mode, "chat");
  const replies = p.getByText("LOCAL_PI_OK", { exact: true });
  await replies.first().waitFor({ timeout: 45000 });
  console.log("PASS no-password browser, explicit Pi approval choice and first Chat response");
  for (const steer of [false, true]) {
    const ready = p.waitForResponse(r => r.status() === 202 && r.url().endsWith("/conversation/messages"));
    await send(steer ? "SLOW steer" : "SLOW queue");
    await ready;
    await sleep(750);
    const followUp = steer ? "Please steer" : "Send when idle";
    await send(followUp);
    const action = button("Steer this queued message into the running turn");
    await action.waitFor();
    if (steer) {
      const posted = p.waitForResponse(r => r.url().endsWith("/steer"));
      await action.click();
      assert.equal((await posted).status(), 202);
    }
    for (let n = 0; !prompts.some(msg => msg.includes(followUp)) && n < 100; n++) await sleep(200);
    // Pi can split the in-flight answer across the Steer marker.
    if (steer) {
      await text("Steered").waitFor();
      await p.waitForFunction(() => document.body.innerText.split("PI_OK").length === 6);
    } else {
      await replies.nth(2).waitFor({ timeout: 30000 });
    }
    assert.equal(prompts.filter(msg => msg.includes(followUp)).length, 1);
  }
  assert.deepEqual(prompts, ["First local test", "SLOW queue", "Send when idle", "SLOW steer", "Please steer"]);
  await p.reload({ waitUntil: "domcontentloaded" });
  await p.waitForFunction(() => document.body.innerText.includes("Please steer") && document.body.innerText.split("PI_OK").length === 6);
  assert.equal(prompts.length, 5);
  console.log("PASS queued turn, steering, unique delivery and history after reload");
  await p.locator('button[data-telemetry-id="sidebar.settings"][tabindex="0"]').first().click();
  for (const label of ["Agents", "Notifications", "Dictation", "Shortcuts", "General"]) {
    await text(label).click();
    if (label === "Dictation") await text("Microphone").waitFor({ state: "attached" });
  }
  const toggle = p.getByRole("switch", { name: "Orchestrator V2" });
  await toggle.click();
  await button("Got it").click();
  await button("Add orchestrator").waitFor();
  await button("Settings").click();
  await p.getByRole("menuitem", { name: "Settings" }).click();
  await toggle.click();
  await p.keyboard.press("Escape");
  await button("New project").waitFor();
  console.log("PASS settings and V1 → V2 → V1");
  for (const label of ["Search", "Automations", "Artifacts", "Usage"]) {
    console.log("Opening", label);
    await button(label).click();
    if (label === "Search") {
      await p.locator('[data-slot="command-dialog-overlay"]').waitFor();
      await p.locator('[role="dialog"] input:visible').first().fill("First");
      await p.locator('[role="dialog"] input:visible').first().fill("");
      await p.keyboard.press("Escape");
      await p.locator('[data-slot="command-dialog-overlay"]').waitFor({ state: "hidden" });
    }
    if (label === "Automations") await text("New automation").waitFor();
    if (label === "Artifacts") await text("Create artifact").waitFor();
  }
  const report = p.waitForResponse(r => r.url().includes("/api/v1/usage/report"));
  await text("Spend").click();
  assert.equal((await report).status(), 200);
  await p.setViewportSize({ width: 390, height: 844 });
  await sleep(500);
  assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  assert.equal(await text("Something went wrong!").count(), 0);
  await p.setViewportSize({ width: 1440, height: 900 });
  await button("New project").click();
  await button("Open a local folder").click();
  await p.getByLabel("Folder path on host").fill(fs.realpathSync(path.join(tmp, "sample")));
  const imported = p.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith("/projects"));
  await button("Use this folder").click();
  assert.equal((await imported).status(), 201);
  await button("Open sample orchestrator").waitFor();
  console.log("PASS typed local folder import");
  await button("Automations").click();
  await button("New automation").click();
  await button("Project: Select a project").click();
  await p.getByText("sample", { exact: true }).last().click();
  await p.getByLabel("Name", { exact: true }).fill("QA schedule");
  await p.locator("textarea:visible").first().fill("Run local QA check");
  await button("Create automation").click();
  await text("QA schedule").click();
  await p.getByLabel("Disable QA schedule").click();
  await p.getByLabel("Enable QA schedule").waitFor();
  console.log("PASS create and disable automation");
  await button("Close").click();
  await button("Artifacts").click();
  await button("Create artifact").click();
  let confirmation;
  p.once("dialog", async dialog => {
    confirmation = dialog.message();
    await dialog.accept();
  });
  const artifact = p.waitForResponse(r => create(r) && r.status() === 201);
  await p.getByText("sample", { exact: true }).last().click();
  const result = await artifact;
  assert.match(confirmation, /run commands and edit files/);
  assert.equal(result.request().postDataJSON().approvalMode, "bypass-permissions");
  assert.equal((await result.json()).session.mode, "chat");
  console.log("PASS project artifact opened as Pi Chat");
  assert.deepEqual(problems, []);
  console.log("PASS search, automations, artifacts, local spend report, narrow viewport");
}

let browser, base;
async function main() {
  const port = await listen(model);
  const dir = path.join(home, ".pi/agent");
  fs.mkdirSync(dir, { recursive: true });
  const write = (name, value) => fs.writeFileSync(path.join(dir, name), JSON.stringify(value));
  write("models.json", { providers: { local: {
    baseUrl: "http://127.0.0.1:" + port + "/v1", api: "openai-completions", apiKey: "fake",
    models: [{ id: "ao-local-probe", name: "AO Local Probe", contextWindow: 131072, maxTokens: 2048 }],
  } } });
  write("settings.json", { defaultProvider: "local", defaultModel: "ao-local-probe" });
  const buildEnv = { ...process.env, GOFLAGS: "-mod=readonly" };
  delete buildEnv.GOROOT;
  execFileSync("go", ["build", "-o", path.join(tmp, "web"), "./cmd/ao-web"], { cwd: root, env: buildEnv });
  const git = (...args) => execFileSync("git", args, { cwd: tmp, env, stdio: "pipe" });
  git("init", "-b", "main", "sample");
  git("-C", "sample", "-c", "user.name=QA", "-c", "user.email=qa@example.invalid", "commit", "--allow-empty", "-m", "Initial");
  git("clone", "--bare", "sample", "origin.git");
  git("-C", "sample", "remote", "add", "origin", path.join(tmp, "origin.git"));
  git("-C", "sample", "fetch", "origin");
  git("-C", "sample", "remote", "set-head", "origin", "-a");
  const daemon = await start();
  base = await start({ AO_WEB_AO_URL: daemon, AO_WEB_NO_PASSWORD: "1" });
  const login = await start({ AO_WEB_AO_URL: daemon, AO_WEB_LOGIN_TOKEN: token });
  browser = await chromium.launch({ headless: true });
  await check(browser, base, login);
}
async function cleanup() {
  await browser?.close();
  if (base) {
    const { sessions } = await (await fetch(base + "/api/v1/sessions")).json();
    for (const { id } of sessions) {
      await fetch(base + "/api/v1/sessions/" + encodeURIComponent(id) + "/kill", {
        method: "POST", headers: { Origin: base, "Content-Type": "application/json" }, body: "{}",
      });
    }
  }
}
main().catch(e => {
  console.error(e);
  process.exitCode = 1;
}).finally(async () => {
  try {
    await cleanup();
  } finally {
    for (const child of children.reverse()) {
      if (child.exitCode === null && child.signalCode === null) {
        const stopped = new Promise(resolve => child.once("exit", resolve));
        child.kill("SIGTERM");
        const timer = setTimeout(() => child.kill("SIGKILL"), 8000);
        await stopped;
        clearTimeout(timer);
      }
    }
    // Pi runs a separate daemon for each session, including title suggestions.
    // Shut down only sockets inside this test's private data directory.
    const adapters = path.join(data, "pi-acp");
    if (fs.existsSync(adapters)) {
      await Promise.all(fs.readdirSync(adapters).map(id => new Promise(resolve => {
        const socketPath = path.join(adapters, id, "run/pi-acp-control.sock");
        const req = http.request({ socketPath, path: "/shutdown", method: "POST" }, res => {
          res.on("end", resolve);
          res.resume();
        });
        req.on("error", resolve);
        req.setTimeout(1000, () => req.destroy());
        req.end();
      })));
    }
    model.close();
    model.closeAllConnections();
    if (process.exitCode && fs.existsSync(path.join(tmp, "test.log"))) {
      console.error(fs.readFileSync(path.join(tmp, "test.log"), "utf8").slice(-1800));
    }
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});

