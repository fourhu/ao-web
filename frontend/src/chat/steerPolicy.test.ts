import { describe, expect, it } from "vitest";
import { steerNonAcceptance, steerRefusal } from "./steerPolicy";

describe("steer policy (adapted from upstream)", () => {
  it("maps CHAT_NO_ACTIVE_TURN to send-instead guidance", () => {
    const msg = steerRefusal({ code: "CHAT_NO_ACTIVE_TURN", message: "x" });
    expect(msg).toContain("Send it as a message instead");
  });

  it("treats CHAT_STEER_UNSUPPORTED as definitive non-acceptance", () => {
    const out = steerNonAcceptance({ code: "CHAT_STEER_UNSUPPORTED", message: "unsupported" });
    expect(out?.status).toBe("not-accepted");
  });
});
