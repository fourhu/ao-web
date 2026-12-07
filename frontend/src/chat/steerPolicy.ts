// Adapted from upstream AO Desktop renderer:
// - frontend/src/renderer/hooks/useConversation.ts
//   steerRefusal / steerNonAcceptance / DEFINITIVE_STEER_NON_ACCEPTANCE_CODES
// This web adaptation keeps outcome semantics aligned with real AO contracts.

export type ApiErrorLike = {
  status?: number;
  code?: string;
  message?: string;
  payload?: { code?: string; message?: string } | null;
};

export type ChatSteerOutcome =
  | { status: "accepted" }
  | { status: "not-accepted"; reason: string };

function apiErrorCode(error: unknown): string | undefined {
  const e = error as ApiErrorLike | undefined;
  return e?.code || e?.payload?.code;
}

function apiErrorMessage(error: unknown): string {
  const e = error as ApiErrorLike | undefined;
  return e?.message || e?.payload?.message || "请求失败";
}

export function steerRefusal(error: unknown): string | undefined {
  const code = apiErrorCode(error);
  if (!code) return undefined;
  switch (code) {
    case "CHAT_NO_ACTIVE_TURN":
      return "The turn finished before this landed. Send it as a message instead.";
    case "CHAT_INTERFACE_TRANSITION":
      return "The session is switching interfaces. This guidance was not delivered; send it after the switch finishes.";
    case "CHAT_TURN_NOT_STEERABLE": {
      const message = apiErrorMessage(error).trim();
      return `${/[.!?]$/.test(message) ? message : `${message}.`} Try again once it finishes.`;
    }
    case "CHAT_STEER_UNSUPPORTED":
      return undefined;
    case "CHAT_STEER_TEXT_REQUIRED":
      return "Type something to steer with.";
    case "CHAT_OPEN_ELSEWHERE":
      return "chat.draft.openElsewhere";
    default:
      return apiErrorMessage(error);
  }
}

export const DEFINITIVE_STEER_NON_ACCEPTANCE_CODES = new Set([
  "CHAT_NO_ACTIVE_TURN",
  "CHAT_INTERFACE_TRANSITION",
  "CHAT_TURN_NOT_STEERABLE",
  "CHAT_STEER_UNSUPPORTED",
  "CHAT_STEER_TEXT_REQUIRED",
  "CHAT_UNSUPPORTED_STEER_CONTENT",
  "CHAT_PROVIDER_REFUSED",
  "SESSION_MODE_MISMATCH",
  "SESSION_NOT_FOUND",
  "CHAT_CONTROLLER_NOT_READY",
  "CHAT_AUTH_REQUIRED",
  "CHAT_OPEN_ELSEWHERE",
]);

export function steerNonAcceptance(error: unknown): ChatSteerOutcome | undefined {
  const code = apiErrorCode(error);
  if (!code || !DEFINITIVE_STEER_NON_ACCEPTANCE_CODES.has(code)) return undefined;
  return {
    status: "not-accepted",
    reason: steerRefusal(error) ?? apiErrorMessage(error),
  };
}

export function errorCode(error: unknown): string {
  return apiErrorCode(error) || "";
}

export function errorMessage(error: unknown): string {
  return apiErrorMessage(error);
}
