import { isWebAgentVisible } from "./agent-options";

const ALL_CHAT_SWITCH_TARGETS = [
	"claude-code", "codex", "cursor", "opencode", "opencode-v2", "droid", "kimi",
	"kimchi", "pi", "omp", "qwen", "deepseek-harness", "unreal-agent",
] as const;

// Agents a Chat session can switch to: the ones with a structured Chat driver.
// Web builds may narrow this list with VITE_AO_WEB_VISIBLE_AGENTS.
export const CHAT_SWITCH_TARGETS = ALL_CHAT_SWITCH_TARGETS.filter(isWebAgentVisible);
// Agents a Terminal session can switch to: the Chat agents that also run in a terminal (Unreal
// Agent is Chat-only), plus terminal agents that take the handoff note on their command line.
// Agents that have it typed in after start stay out until each passes a real switch.
// Gemini CLI is no longer supported.
const ALL_TERMINAL_SWITCH_TARGETS = [
	...ALL_CHAT_SWITCH_TARGETS.filter((agent) => agent !== "unreal-agent"),
	"continue", "devin", "muse", "kilocode", "mimo-code", "prime-agent",
	"auggie", "copilot", "agy", "autohand", "vibe",
] as const;

export const TERMINAL_SWITCH_TARGETS = ALL_TERMINAL_SWITCH_TARGETS.filter(isWebAgentVisible);
// Terminal targets that answer one task and exit: greyed out with the reason there, still switchable in Chat.
export const TERMINAL_ONE_SHOT_TARGETS: ReadonlySet<string> = new Set(["deepseek-harness"]);
