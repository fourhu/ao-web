import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { UnsentMessageStrip } from "./UnsentMessageStrip";

describe("UnsentMessageStrip", () => {
  it("renders active unsent strip with retry controls", () => {
    const html = renderToStaticMarkup(
      <UnsentMessageStrip
        text="hello"
        attachmentCount={0}
        sending={false}
        retryDisabled={false}
        onRetry={vi.fn()}
        onDiscard={vi.fn()}
      />,
    );
    expect(html).toContain("有未确认发送");
    expect(html).toContain("重试");
    expect(html).toContain("丢弃");
  });

  it("renders discarded state", () => {
    const html = renderToStaticMarkup(<UnsentMessageStrip discarded onUndo={vi.fn()} />);
    expect(html).toContain("已丢弃未确认消息");
    expect(html).toContain("撤销");
  });
});
