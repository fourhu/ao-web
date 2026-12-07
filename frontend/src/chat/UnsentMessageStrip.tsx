import React, { useState } from "react";

/**
 * Adapted from AO upstream renderer component:
 * - frontend/src/renderer/components/chat/UnsentMessageStrip.tsx
 *
 * Web adaptation notes:
 * - Keeps upstream behavior intent (retry/discard/undo, preview-expand) with local UI primitives.
 */
export function UnsentMessageStrip(props:
  | {
      discarded?: false;
      text: string;
      attachmentCount: number;
      sending: boolean;
      retryDisabled: boolean;
      onRetry: () => void;
      onDiscard: () => void;
    }
  | { discarded: true; onUndo: () => void },
) {
  const [expanded, setExpanded] = useState(false);

  if (props.discarded) {
    return (
      <div className="unsent-strip" data-testid="unsent-message-strip" role="status">
        <div className="unsent-row">
          <span className="unsent-mark">✓</span>
          <span className="unsent-title">已丢弃未确认消息</span>
          <button type="button" className="btn ghost" onClick={props.onUndo}>撤销</button>
        </div>
      </div>
    );
  }

  const { text, attachmentCount, sending, retryDisabled, onRetry, onDiscard } = props;
  const preview = text.replace(/\s+/g, " ").trim() || "（仅附件）";

  return (
    <div className="unsent-strip" data-testid="unsent-message-strip">
      <div className="unsent-row">
        <span className="unsent-mark">{sending ? "…" : "!"}</span>
        <span className="unsent-title">{sending ? "发送中" : "有未确认发送"}</span>
        <p className="unsent-preview" title={expanded ? undefined : text}>
          {expanded ? "可重试同一条消息（保持原意）" : preview}
        </p>
        {!sending ? (
          <div className="unsent-actions">
            <button type="button" className="btn ghost" onClick={() => setExpanded((v) => !v)}>{expanded ? "收起" : "展开"}</button>
            <button type="button" className="btn ghost" disabled={retryDisabled} onClick={onRetry}>重试</button>
            <button type="button" className="btn ghost" onClick={onDiscard}>丢弃</button>
          </div>
        ) : null}
      </div>
      {expanded && !sending ? (
        <div className="unsent-detail">
          <pre>{text}</pre>
          <div className="unsent-foot">
            <span>{attachmentCount > 0 ? `附件 ${attachmentCount}` : ""}</span>
            <button type="button" className="btn ghost" onClick={() => void navigator.clipboard?.writeText(text)}>复制</button>
          </div>
        </div>
      ) : null}
    </div>
  );
}
