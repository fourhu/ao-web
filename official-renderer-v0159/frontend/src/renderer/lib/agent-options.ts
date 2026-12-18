import {
	AGENT_LABELS,
	AGENT_OPTIONS as ALL_AGENT_OPTIONS,
	agentLabel,
	hasAgentCapability,
} from "@aoagents/product-ui";

const configuredWebAgents = new Set(
	(import.meta.env.VITE_AO_WEB_VISIBLE_AGENTS ?? "pi,codex,opencode")
		.split(",")
		.map((agent) => agent.trim())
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

/** Web-only visibility filter; desktop builds retain the full upstream catalog. */
export function isWebAgentVisible(agentId: string): boolean {
	return import.meta.env.VITE_AO_WEB !== "1" || configuredWebAgents.has(agentId) || agentId === getWebDefaultAgent();
}

export const AGENT_OPTIONS = ALL_AGENT_OPTIONS.filter(isWebAgentVisible);
export { AGENT_LABELS, agentLabel, hasAgentCapability };
export type {
	AgentAvailability,
	AgentCapability,
	AgentId,
	AgentIdentity,
	AgentOption,
	AgentProfile,
} from "@aoagents/product-ui";
