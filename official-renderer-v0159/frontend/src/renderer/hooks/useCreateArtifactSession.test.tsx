import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiClient } from "../lib/api-client";
import { useUiStore } from "../stores/ui-store";
import { useCreateArtifactSession } from "./useCreateArtifactSession";

const cloud = vi.hoisted(() => ({ getProject: vi.fn(), createSession: vi.fn() }));
const navigate = vi.hoisted(() => vi.fn());
vi.mock("./useCloudCp", () => ({ useCloudCp: () => ({ client: cloud, ready: true, baseUrl: "https://cp.test" }) }));
vi.mock("../lib/navigate-to-session", () => ({ useNavigateToSession: () => navigate }));
vi.mock("./useAgentReadinessQuery", () => ({ useAgentReadinessQuery: () => ({ data: { agents: [] } }) }));
vi.mock("../lib/telemetry", () => ({ captureRendererEvent: () => Promise.resolve() }));
const settings = vi.hoisted(() => ({ current: { defaultSessionMode: "chat" } as { defaultSessionMode?: string } }));
vi.mock("./useSettings", () => ({ useSettings: () => ({ settings: settings.current }) }));

function wrapper({ children }: { children: ReactNode }) {
	return <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>;
}

it.each([false, true])("asks before launching a Pi Chat artifact without approvals (confirmed %s)", async (confirmed) => {
	vi.stubEnv("VITE_AO_WEB", "1");
	settings.current = { defaultSessionMode: "chat" };
	navigate.mockReset();
	const confirm = vi.spyOn(window, "confirm").mockReturnValue(confirmed);
	const post = vi.spyOn(apiClient, "POST")
		.mockResolvedValueOnce({ response: new Response(null, { status: 409 }), error: {
			code: "SESSION_MODE_UNSUPPORTED",
			details: { missingCapabilities: ["approvals"], allowedApprovalModes: ["bypass-permissions"] },
		} })
		.mockResolvedValueOnce({ response: new Response(null, { status: 201 }), data: { session: { id: "artifact-1" } } });
	try {
		const { result } = renderHook(() => useCreateArtifactSession(), { wrapper });
		await act(() => result.current.create());
		expect(confirm).toHaveBeenCalledWith(expect.stringContaining("run commands and edit files"));
		expect(post).toHaveBeenNthCalledWith(1, "/api/v1/sessions", { body: {
			kind: "worker", requestedOutput: "artifact", displayName: "New artifact", harness: "pi", mode: "chat",
		} });
		expect(post).toHaveBeenCalledTimes(confirmed ? 2 : 1);
		if (confirmed) {
			expect(post).toHaveBeenLastCalledWith("/api/v1/sessions", { body: expect.objectContaining({ approvalMode: "bypass-permissions", mode: "chat" }) });
			expect(navigate).toHaveBeenCalledWith(undefined, "artifact-1");
		} else expect(navigate).not.toHaveBeenCalled();
	} finally {
		post.mockRestore();
		confirm.mockRestore();
		vi.unstubAllEnvs();
	}
});

describe("useCreateArtifactSession for a cloud project", () => {
	beforeEach(() => {
		cloud.getProject.mockReset();
		cloud.createSession.mockReset().mockResolvedValue({ session: { id: "s-1" } });
		navigate.mockReset();
	});

	it("starts an artifact session with the project's worker agent", async () => {
		cloud.getProject.mockResolvedValue({ project: { config: { worker: { agent: "codex" } } } });
		const { result } = renderHook(() => useCreateArtifactSession(), { wrapper });
		await act(() => result.current.create("p-1", "org-1"));
		expect(cloud.createSession).toHaveBeenCalledWith("org-1", expect.objectContaining({
			projectId: "p-1", kind: "worker", harness: "codex", requestedOutput: "artifact", prompt: "",
			defaultInterfaceMode: "chat",
		}));
		expect(navigate).toHaveBeenCalledWith("p-1", "s-1");
	});

	it("falls back to Claude Code when the project names no worker agent", async () => {
		cloud.getProject.mockResolvedValue({ project: { config: {} } });
		const { result } = renderHook(() => useCreateArtifactSession(), { wrapper });
		await act(() => result.current.create("p-1", "org-1"));
		expect(cloud.createSession).toHaveBeenCalledWith("org-1", expect.objectContaining({ harness: "claude-code" }));
	});

	it("shows the control plane's refusal and opens nothing", async () => {
		cloud.getProject.mockResolvedValue({ project: { config: {} } });
		cloud.createSession.mockRejectedValue(new Error("Your plan has no capacity for another session."));
		const toast = vi.spyOn(useUiStore.getState(), "showGlobalToast");
		const { result } = renderHook(() => useCreateArtifactSession(), { wrapper });
		await act(() => result.current.create("p-1", "org-1"));
		expect(toast).toHaveBeenCalledWith("Your plan has no capacity for another session.", undefined, "error");
		expect(navigate).not.toHaveBeenCalled();
		expect(result.current.pending).toBe(false);
	});
});
