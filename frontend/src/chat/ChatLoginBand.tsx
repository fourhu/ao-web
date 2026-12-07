import React from "react";

/**
 * Adapted from AO upstream renderer component:
 * - frontend/src/renderer/components/chat/ChatLoginBand.tsx
 *
 * Web adaptation notes:
 * - Replaced i18n and desktop-specific UI primitives with local plain React markup.
 * - Kept the original state model and user-action semantics.
 */
export type ChatLoginState = "signedOut" | "waiting" | "sending" | "loggedIn" | "failed";

export interface ChatLoginBandProps {
  harness: string;
  agent: string;
  host?: string;
  state: ChatLoginState;
  queued: boolean;
  onLogin: () => void;
  onSendAgain?: () => void;
  error?: string;
  signedOut?: boolean;
}

function stateCopy(props: ChatLoginBandProps): {
  title: string;
  detail?: string;
  showLogin: boolean;
  showSendAgain: boolean;
  tone: "normal" | "ok" | "error";
} {
  const { state, queued, signedOut, host, agent, error } = props;

  if (state === "waiting") {
    return {
      title: "请在登录页完成认证",
      detail: queued ? "消息已排队，登录后可继续发送。" : undefined,
      showLogin: true,
      showSendAgain: true,
      tone: "normal",
    };
  }
  if (state === "failed") {
    return {
      title: "重发失败",
      detail: error,
      showLogin: !!signedOut,
      showSendAgain: true,
      tone: "error",
    };
  }
  if (state === "sending" && signedOut) {
    return {
      title: "正在发送重试消息",
      detail: undefined,
      showLogin: false,
      showSendAgain: false,
      tone: "normal",
    };
  }
  if (state === "sending" || state === "loggedIn") {
    return {
      title: `已登录 ${agent}`,
      detail: state === "sending" ? "正在发送消息…" : "可重新发送上一条消息。",
      showLogin: false,
      showSendAgain: state === "loggedIn",
      tone: "ok",
    };
  }
  return {
    title: host ? `${agent}（${host}）未登录` : `${agent} 未登录`,
    detail: queued ? "登录后会继续发送该消息。" : "登录后可重试发送。",
    showLogin: true,
    showSendAgain: true,
    tone: "normal",
  };
}

export function ChatLoginBand(props: ChatLoginBandProps) {
  const { title, detail, showLogin, showSendAgain, tone } = stateCopy(props);
  return (
    <div
      data-testid="login-band"
      data-login-state={props.state}
      className={`login-band ${tone}`}
      role="status"
      aria-live="polite"
    >
      <div className="login-band-main">
        <span className="login-band-mark" aria-hidden="true">{tone === "ok" ? "✓" : tone === "error" ? "!" : "●"}</span>
        <p className="login-band-copy">
          <span className="title">{title}</span>
          {detail ? <span className="detail"> · {detail}</span> : null}
        </p>
      </div>
      <div className="login-band-actions">
        {showSendAgain && props.onSendAgain ? (
          <button type="button" className="btn ghost" onClick={props.onSendAgain}>重发</button>
        ) : null}
        {showLogin ? (
          <button type="button" className="btn primary" onClick={props.onLogin}>登录</button>
        ) : null}
      </div>
    </div>
  );
}
