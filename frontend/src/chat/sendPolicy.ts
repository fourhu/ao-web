import { errorCode, errorMessage, steerNonAcceptance, type ApiErrorLike } from "./steerPolicy";
import type { SendPlan } from "../bridge";

export type SendFailurePolicy = {
  text: string;
  allowRetry: boolean;
  tryFallback: boolean;
  suppressAutoReplay: boolean;
};

// Contract-aligned policy:
// - Never auto-replay CHAT_STEER_UNCERTAIN.
// - Allow one safe fallback to /send only when steer is unsupported/not implemented.
export function classifySendFailure(error: unknown, plan: SendPlan): SendFailurePolicy {
  const code = errorCode(error);
  const msg = errorMessage(error);
  const status = (error as ApiErrorLike | undefined)?.status || 0;

  if (status === 401) {
    return {
      text: "401：登录状态失效，请重新登录。",
      allowRetry: false,
      tryFallback: false,
      suppressAutoReplay: true,
    };
  }

  if (plan.kind === "steer-or-send" && code === "CHAT_STEER_UNCERTAIN") {
    return {
      text: "409：CHAT_STEER_UNCERTAIN，provider 可能已接收该引导；不要自动重放，只能同一恢复动作手动重试。",
      allowRetry: true,
      tryFallback: false,
      suppressAutoReplay: true,
    };
  }

  if (plan.kind === "steer-or-send") {
    const nonAcceptance = steerNonAcceptance(error);
    if (nonAcceptance?.status === "not-accepted") {
      // CHAT_STEER_UNSUPPORTED should fall back to /send once.
      const unsupported = code === "CHAT_STEER_UNSUPPORTED";
      return {
        text: `steer 未被接受：${nonAcceptance.reason}`,
        allowRetry: true,
        tryFallback: unsupported,
        suppressAutoReplay: true,
      };
    }
  }

  if (plan.kind === "steer-or-send" && status === 501) {
    return {
      text: "501：当前会话不支持 steer-or-send，将尝试一次安全回退到 /send。",
      allowRetry: true,
      tryFallback: true,
      suppressAutoReplay: true,
    };
  }

  if (status === 403) {
    return {
      text: `403：权限或边界限制（${code || "NO_CODE"}）。`,
      allowRetry: false,
      tryFallback: false,
      suppressAutoReplay: true,
    };
  }

  if (status === 409) {
    return {
      text: `409：会话状态冲突（${code || "NO_CODE"}）。`,
      allowRetry: true,
      tryFallback: false,
      suppressAutoReplay: true,
    };
  }

  return {
    text: `${status || ""}：${msg}`.trim(),
    allowRetry: true,
    tryFallback: false,
    suppressAutoReplay: true,
  };
}
