import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ChatComposerCore } from "./ChatComposerCore";

describe("ChatComposerCore", () => {
  it("renders login band and unsent strip when provided", () => {
    const html = renderToStaticMarkup(
      <ChatComposerCore
        sessionId="s1"
        message="hello"
        sending={false}
        sendState=""
        sendErr="err"
        lastFailedMessage="failed msg"
        lastFailedDiscarded={false}
        loginBandState="failed"
        harness="pi"
        agent="Pi"
        onChangeMessage={vi.fn()}
        onSend={vi.fn()}
        onRetry={vi.fn()}
        onAgentLoginAction={vi.fn()}
        onSetFailedDiscarded={vi.fn()}
      />,
    );
    expect(html).toContain("login-band");
    expect(html).toContain("unsent-message-strip");
  });
});
