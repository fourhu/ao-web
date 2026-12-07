import React, { type RefObject } from "react";
import type { Session, SessionHistoryTurn } from "../bridge";
import { assistantTextFromTurn } from "../bridge";
import { HistoryAnchorSnapshot } from "./HistoryAnchorSnapshot";
import { ChatBoxHeader, CHAT_BOX_CLASS } from "./ChatBox";
import { ChatComposerCore } from "./ChatComposerCore";
import type { ChatLoginState } from "./ChatLoginBand";

function fmtTime(ts?: string) {
  if (!ts) return "-";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString();
}

function statusText(session: Session | null) {
  if (!session) return "未选择";
  return session.displayStatus || session.status || "-";
}

/**
 * Core session chat surface slice adapted toward upstream SessionChatSurface:
 * session status + activity, events, message timeline and composer area.
 */
export function SessionChatSurfaceCore(props: {
  sessionId: string;
  selected: Session | null;
  turns: SessionHistoryTurn[];
  events: Array<{ at: string; text: string }>;
  historyRef: RefObject<HTMLDivElement>;
  captureHistoryAnchor: () => { fromBottom: number } | undefined;
  restoreHistoryAnchor: (snapshot: { fromBottom: number }) => void;

  message: string;
  sending: boolean;
  sendState: string;
  sendErr: string;
  lastFailedMessage: string;
  lastFailedDiscarded: boolean;
  loginBandState: ChatLoginState | null;

  onChangeMessage: (v: string) => void;
  onSend: () => void;
  onRetry: () => void;
  onAgentLoginAction: () => void;
  onSetFailedDiscarded: (v: boolean) => void;
}) {
  const {
    sessionId,
    selected,
    turns,
    events,
    historyRef,
    captureHistoryAnchor,
    restoreHistoryAnchor,
    message,
    sending,
    sendState,
    sendErr,
    lastFailedMessage,
    lastFailedDiscarded,
    loginBandState,
    onChangeMessage,
    onSend,
    onRetry,
    onAgentLoginAction,
    onSetFailedDiscarded,
  } = props;

  return (
    <section className="card right">
      <div className="row between">
        <h2>会话历史</h2>
        <span className="tag">{sessionId || "未选择"}</span>
      </div>

      {selected && (
        <div className="panel">
          <div>状态: {statusText(selected)}</div>
          <div>活动态: {selected.activity?.state || "-"}</div>
          <div>最近活动: {fmtTime(selected.activity?.lastActivityAt || selected.updatedAt)}</div>
          <div>模式: {selected.mode || "-"}</div>
        </div>
      )}

      {sessionId && (
        <div className="events panel">
          <div className="events-head">实时活动流（最新在上）</div>
          {events.length ? events.map((e, i) => (
            <div key={`${e.at}-${i}`} className="event-item">
              <div className="event-time">{fmtTime(e.at)}</div>
              <div>{e.text}</div>
            </div>
          )) : <div className="event-item">暂无活动事件</div>}
        </div>
      )}

      <HistoryAnchorSnapshot
        historyKey={`${sessionId}:${turns.length}:${turns[0]?.updatedAt || turns[0]?.createdAt || ""}`}
        capture={captureHistoryAnchor}
        restore={restoreHistoryAnchor}
      />

      <div className="history" ref={historyRef}>
        {!sessionId ? (
          <div className="empty">请选择会话</div>
        ) : !turns.length ? (
          <div className="empty">暂无可读 turns（进行中 turn 可能暂未完成）</div>
        ) : turns.slice().reverse().map((t, i) => (
          <div key={i} className="turn">
            <div className={CHAT_BOX_CLASS}>
              <ChatBoxHeader label={`User · ${fmtTime(t.createdAt || t.updatedAt)}`} />
              <pre className="msg">{t.userRequest || ""}</pre>
            </div>
            <div className={CHAT_BOX_CLASS}>
              <ChatBoxHeader label="Assistant" copyText={() => assistantTextFromTurn(t)} copyLabel="复制 Assistant 消息" />
              <pre className="msg">{assistantTextFromTurn(t)}</pre>
            </div>
          </div>
        ))}
      </div>

      <ChatComposerCore
        sessionId={sessionId}
        message={message}
        sending={sending}
        sendState={sendState}
        sendErr={sendErr}
        lastFailedMessage={lastFailedMessage}
        lastFailedDiscarded={lastFailedDiscarded}
        loginBandState={loginBandState}
        harness={selected?.harness || "unknown"}
        agent={selected?.harness || selected?.roleAgent || "Agent"}
        onChangeMessage={onChangeMessage}
        onSend={onSend}
        onRetry={onRetry}
        onAgentLoginAction={onAgentLoginAction}
        onSetFailedDiscarded={onSetFailedDiscarded}
      />
    </section>
  );
}
