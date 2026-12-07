import React from "react";
import { createRef } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SessionChatSurfaceCore } from "./SessionChatSurfaceCore";

describe("SessionChatSurfaceCore", () => {
  it("renders history and composer surface", () => {
    const html = renderToStaticMarkup(
      <SessionChatSurfaceCore
        sessionId="s1"
        selected={{ id: "s1", status: "working", displayStatus: "Working", mode: "chat", harness: "pi", activity: { state: "active" } }}
        turns={[{ userRequest: "u", assistantResponse: "a", createdAt: new Date().toISOString() }]}
        events={[{ at: new Date().toISOString(), text: "tick" }]}
        historyRef={createRef<HTMLDivElement>()}
        captureHistoryAnchor={() => ({ fromBottom: 10 })}
        restoreHistoryAnchor={vi.fn()}
        message=""
        sending={false}
        sendState=""
        sendErr=""
        lastFailedMessage=""
        lastFailedDiscarded={false}
        loginBandState={null}
        onChangeMessage={vi.fn()}
        onSend={vi.fn()}
        onRetry={vi.fn()}
        onAgentLoginAction={vi.fn()}
        onSetFailedDiscarded={vi.fn()}
      />,
    );
    expect(html).toContain("会话历史");
    expect(html).toContain("chat-box-header");
    expect(html).toContain("向当前会话发送消息");
  });
});
