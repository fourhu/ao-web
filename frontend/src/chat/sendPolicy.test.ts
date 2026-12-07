import { describe, expect, it } from "vitest";
import { classifySendFailure } from "./sendPolicy";
import type { SendPlan } from "../bridge";

const steerPlan: SendPlan = {
  kind: "steer-or-send",
  sessionId: "s1",
  body: { text: "hello" },
};

describe("classifySendFailure", () => {
  it("does not auto fallback/replay on CHAT_STEER_UNCERTAIN", () => {
    const policy = classifySendFailure(
      { status: 409, code: "CHAT_STEER_UNCERTAIN", message: "uncertain" },
      steerPlan,
    );
    expect(policy.tryFallback).toBe(false);
    expect(policy.allowRetry).toBe(true);
    expect(policy.text).toContain("CHAT_STEER_UNCERTAIN");
  });

  it("allows safe fallback for CHAT_STEER_UNSUPPORTED", () => {
    const policy = classifySendFailure(
      { status: 409, code: "CHAT_STEER_UNSUPPORTED", message: "unsupported" },
      steerPlan,
    );
    expect(policy.tryFallback).toBe(true);
  });

  it("allows safe fallback for steer 501", () => {
    const policy = classifySendFailure(
      { status: 501, code: "NOT_IMPLEMENTED", message: "not implemented" },
      steerPlan,
    );
    expect(policy.tryFallback).toBe(true);
  });
});
