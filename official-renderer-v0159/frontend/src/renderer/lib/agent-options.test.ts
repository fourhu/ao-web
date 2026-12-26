import { AGENT_OPTIONS, agentLabel, getWebCodexApprovalMode, isWebAgentVisible } from "./agent-options";

describe("AGENT_OPTIONS", () => {
	it("offers fx as a spawn harness exactly once", () => {
		expect(AGENT_OPTIONS.filter((agent: string) => agent === "fx")).toHaveLength(1);
	});
	it("contains recent harnesses exactly once and has no duplicate harness ids", () => {
		expect(AGENT_OPTIONS.filter((agent) => agent === "prime-agent")).toHaveLength(1);
		expect(AGENT_OPTIONS.filter((agent) => agent === "omp")).toHaveLength(1);
		expect(AGENT_OPTIONS.filter((agent) => agent === "codewhale")).toHaveLength(1);
		expect(AGENT_OPTIONS.filter((agent) => agent === "openhands")).toHaveLength(1);
		expect(new Set(AGENT_OPTIONS).size).toBe(AGENT_OPTIONS.length);
	});
	it("uses the concise DeepSeek display name", () => {
		expect(agentLabel("deepseek-harness")).toBe("DeepSeek");
	});

	it("calls both OpenCode versions OpenCode", () => {
		expect(AGENT_OPTIONS).toContain("opencode-v2");
		expect(agentLabel("opencode-v2")).toBe("OpenCode");
		expect(agentLabel("opencode")).toBe("OpenCode");
		expect(agentLabel("opencode")).toBe("OpenCode");
	});

	it("narrows Web picker targets to pi, codex and opencode", () => {
		vi.stubEnv("VITE_AO_WEB", "1");
		expect(isWebAgentVisible("pi")).toBe(true);
		expect(isWebAgentVisible("codex")).toBe(true);
		expect(isWebAgentVisible("opencode")).toBe(true);
		expect(isWebAgentVisible("claude-code")).toBe(false);
		expect(isWebAgentVisible("opencode-v2")).toBe(false);
		vi.unstubAllEnvs();
	});

	it.each(["auto", "accept-edits", "default"])("reads the runtime Codex permission default %s", (mode) => {
		vi.stubEnv("VITE_AO_WEB", "1");
		const meta = document.createElement("meta");
		meta.name = "ao-web-codex-approval-mode";
		meta.content = mode;
		document.head.append(meta);
		try {
			expect(getWebCodexApprovalMode("codex")).toBe(mode);
			expect(getWebCodexApprovalMode("pi")).toBeUndefined();
		} finally {
			meta.remove();
			vi.unstubAllEnvs();
		}
	});
});
