import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { CHAT_BOX_CLASS, ChatBoxHeader } from "./ChatBox";

describe("ChatBox", () => {
  it("exports upstream-like chat box class token", () => {
    expect(CHAT_BOX_CLASS).toContain("chat-box");
    expect(CHAT_BOX_CLASS).toContain("rounded");
  });

  it("renders header with label", () => {
    const html = renderToStaticMarkup(<ChatBoxHeader label="Assistant" />);
    expect(html).toContain("Assistant");
  });
});
