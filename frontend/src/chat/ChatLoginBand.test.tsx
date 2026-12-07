import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ChatLoginBand } from "./ChatLoginBand";

describe("ChatLoginBand", () => {
  it("shows signed-out copy and both actions", () => {
    const html = renderToStaticMarkup(
      <ChatLoginBand
        harness="pi"
        agent="Pi"
        state="signedOut"
        queued={true}
        signedOut={true}
        onLogin={vi.fn()}
        onSendAgain={vi.fn()}
      />,
    );
    expect(html).toContain("未登录");
    expect(html).toContain("重发");
    expect(html).toContain("登录");
  });

  it("shows failed state with error text", () => {
    const html = renderToStaticMarkup(
      <ChatLoginBand
        harness="pi"
        agent="Pi"
        state="failed"
        queued={false}
        signedOut={true}
        error="401 unauthorized"
        onLogin={vi.fn()}
        onSendAgain={vi.fn()}
      />,
    );
    expect(html).toContain("重发失败");
    expect(html).toContain("401 unauthorized");
  });

  it("shows loggedIn state with resend only", () => {
    const html = renderToStaticMarkup(
      <ChatLoginBand
        harness="pi"
        agent="Pi"
        state="loggedIn"
        queued={false}
        onLogin={vi.fn()}
        onSendAgain={vi.fn()}
      />,
    );
    expect(html).toContain("已登录 Pi");
    expect(html).toContain("重发");
  });
});
