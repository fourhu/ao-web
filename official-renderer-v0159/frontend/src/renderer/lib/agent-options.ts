import {
	AGENT_LABELS,
	AGENT_OPTIONS as ALL_AGENT_OPTIONS,
	agentLabel,
	hasAgentCapability,
	otherOpenCode,
} from "@aoagents/product-ui";
import type { ApprovalMode } from "../types/conversation";

const configuredWebAgents = new Set(
	(import.meta.env.VITE_AO_WEB_VISIBLE_AGENTS ?? "pi,codex,opencode")
		.split(",")
		.map((agent: string) => agent.trim())
		.filter(Boolean),
);

/** The Web launcher supplies this value in the served HTML on each start. */
export function getWebDefaultAgent(): string | undefined {
	if (import.meta.env.VITE_AO_WEB !== "1") return undefined;
	const agent = typeof document !== "undefined"
		? document.querySelector<HTMLMetaElement>('meta[name="ao-web-default-agent"]')?.content
		: undefined;
	return agent === "codex" || agent === "opencode" ? agent : "pi";
}

export function getWebDefaultRoleAgent(role: "worker" | "orchestrator" | "reviewer"): string | undefined {
	if (import.meta.env.VITE_AO_WEB !== "1") return undefined;
	const agent = typeof document !== "undefined"
		? document.querySelector<HTMLMetaElement>(`meta[name="ao-web-${role}-agent"]`)?.content
		: undefined;
	return agent === "pi" || agent === "codex" || agent === "opencode" ? agent : getWebDefaultAgent();
}

export function getWebCodexApprovalMode(agentId: string): ApprovalMode | undefined {
	if (agentId !== "codex" || import.meta.env.VITE_AO_WEB !== "1" || typeof document === "undefined") return undefined;
	const mode = document.querySelector<HTMLMetaElement>('meta[name="ao-web-codex-approval-mode"]')?.content;
	return mode === "auto" || mode === "accept-edits" || mode === "default" ? mode : undefined;
}

/** Web-only visibility filter; desktop builds retain the full upstream catalog. */
export function isWebAgentVisible(agentId: string): boolean {
	return import.meta.env.VITE_AO_WEB !== "1" || configuredWebAgents.has(agentId) ||
		agentId === getWebDefaultAgent() || agentId === getWebDefaultRoleAgent("worker") ||
		agentId === getWebDefaultRoleAgent("orchestrator") || agentId === getWebDefaultRoleAgent("reviewer");
}

export const AGENT_OPTIONS = ALL_AGENT_OPTIONS.filter(isWebAgentVisible);
export { AGENT_LABELS, agentLabel, hasAgentCapability, otherOpenCode };
export type {
	AgentAvailability,
	AgentCapability,
	AgentId,
	AgentIdentity,
	AgentOption,
	AgentProfile,
} from "@aoagents/product-ui";
