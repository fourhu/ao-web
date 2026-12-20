const { chromium } = require("../official-renderer-v0159/frontend/node_modules/playwright");

(async () => {
	const base = process.argv[2];
	const browser = await chromium.launch({ headless: true });
	try {
		const context = await browser.newContext();
		const login = await context.request.post(`${base}/auth/login`, {
			data: { token: process.env.AO_WEB_BROWSER_FIXTURE_TOKEN },
			headers: { Origin: base },
		});
		if (login.status() !== 200) throw new Error(`login status ${login.status()}`);
		const page = await context.newPage();
		const external = [];
		await page.route("**/*", async (route) => {
			if (new URL(route.request().url()).origin !== base) {
				external.push(route.request().url());
				await route.abort();
				return;
			}
			await route.continue();
		});
		await page.goto(`${base}/auth/login`);
		await page.evaluate(() => {
			const frame = document.createElement("iframe");
			frame.title = "Turns by day";
			frame.sandbox.value = "";
			frame.style.height = "300px";
			frame.src = "/api/v1/sessions/s1/renders/r1";
			document.body.append(frame);
		});
		const frame = page.frameLocator('iframe[title="Turns by day"]');
		await frame.getByText("Visible cell").waitFor({ state: "visible" });
		await page.waitForTimeout(200);
		if (!(await frame.getByText("Visible cell").isVisible())) throw new Error("render navigated away");
		const color = await frame.locator("td").evaluate((node) => getComputedStyle(node).color);
		if (color !== "rgb(12, 34, 56)") throw new Error(`inline CSS missing: ${color}`);
		if (await page.locator("body").getAttribute("data-leaked")) throw new Error("agent script reached parent");
		if (await frame.locator("script, iframe, form, meta, link").count()) throw new Error("unsafe elements survived");
		if (external.length) throw new Error(`external requests: ${external.join(", ")}`);
		console.log("visible static render; inline CSS; no script, frame, form, or external request");
	} finally {
		await browser.close();
	}
})().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
