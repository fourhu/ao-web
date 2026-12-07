import React from "react";
import { ChatLoginBand, type ChatLoginState } from "./ChatLoginBand";
import { UnsentMessageStrip } from "./UnsentMessageStrip";

/**
 * Core composer slice adapted toward upstream ChatComposer responsibilities:
 * - visible login band
 * - unsent/retry strip
 * - message input and send controls
 */
export function ChatComposerCore(props: {
  sessionId: string;
  message: string;
  sending: boolean;
  sendState: string;
  sendErr: string;
  lastFailedMessage: string;
  lastFailedDiscarded: boolean;
  loginBandState: ChatLoginState | null;
  harness: string;
  agent: string;
  onChangeMessage: (v: string) => void;
  onSend: () => void;
  onRetry: () => void;
  onAgentLoginAction: () => void;
  onSetFailedDiscarded: (v: boolean) => void;
}) {
  const {
    sessionId,
    message,
    sending,
    sendState,
    sendErr,
    lastFailedMessage,
    lastFailedDiscarded,
    loginBandState,
    harness,
    agent,
    onChangeMessage,
    onSend,
    onRetry,
    onAgentLoginAction,
    onSetFailedDiscarded,
  } = props;

  return (
    <div className="composer">
      {loginBandState ? (
        <ChatLoginBand
          harness={harness}
          agent={agent}
          state={loginBandState}
          queued={!!lastFailedMessage}
          signedOut={loginBandState === "signedOut"}
          error={sendErr || undefined}
          onLogin={onAgentLoginAction}
          onSendAgain={lastFailedMessage ? onRetry : undefined}
        />
      ) : null}

      {lastFailedMessage ? (
        <UnsentMessageStrip
          discarded={lastFailedDiscarded ? true : false}
          {...(lastFailedDiscarded
            ? { onUndo: () => onSetFailedDiscarded(false) }
            : {
                text: lastFailedMessage,
                attachmentCount: 0,
                sending,
                retryDisabled: sending,
                onRetry,
                onDiscard: () => onSetFailedDiscarded(true),
              })}
        />
      ) : null}

      <textarea
        value={message}
        onChange={(e) => onChangeMessage(e.target.value)}
        rows={4}
        placeholder="向当前会话发送消息"
        disabled={!sessionId || sending}
      />
      <div className="row between">
        <span className="muted">{sendState}</span>
        <div className="row">
          <button disabled={!sessionId || sending || !lastFailedMessage} onClick={onRetry}>重试</button>
          <button disabled={!sessionId || sending} onClick={onSend}>{sending ? "发送中..." : "发送"}</button>
        </div>
      </div>
      <p className="error">{sendErr}</p>
    </div>
  );
}
