import React, { type HTMLAttributes, type ReactNode } from "react";

/**
 * Adapted from AO upstream renderer component:
 * - frontend/src/renderer/components/chat/ChatBox.tsx
 */
export const CHAT_BOX_CLASS =
  "chat-box mt-1 mb-1 flex min-w-0 flex-col overflow-hidden rounded border";

export function ChatBoxHeader({
  icon,
  label,
  title,
  extra,
  copyText,
  copyLabel,
  ...rest
}: {
  icon?: ReactNode;
  label: ReactNode;
  title?: string;
  extra?: ReactNode;
  copyText?: string | (() => string);
  copyLabel?: string;
} & Omit<HTMLAttributes<HTMLDivElement>, "title">) {
  return (
    <div {...rest} className="chat-box-header" data-chat-box-header="">
      {icon}
      <span className="chat-box-label" title={title}>{label}</span>
      {extra}
      {copyText !== undefined && copyLabel ? (
        <button
          type="button"
          className="btn ghost"
          aria-label={copyLabel}
          onClick={() => {
            const text = typeof copyText === "function" ? copyText() : copyText;
            void navigator.clipboard?.writeText(text || "");
          }}
        >复制</button>
      ) : null}
    </div>
  );
}
