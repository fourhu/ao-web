import { describe, expect, it, vi } from "vitest";
import { HistoryAnchorSnapshot } from "./HistoryAnchorSnapshot";

describe("HistoryAnchorSnapshot", () => {
  it("captures snapshot only when historyKey changes", () => {
    const capture = vi.fn(() => ({ fromBottom: 42 }));
    const restore = vi.fn();
    const component = new HistoryAnchorSnapshot({ historyKey: "next", capture, restore });

    const same = component.getSnapshotBeforeUpdate({ historyKey: "next", capture, restore });
    expect(same).toBeNull();
    expect(capture).toHaveBeenCalledTimes(0);

    const changed = component.getSnapshotBeforeUpdate({ historyKey: "prev", capture, restore });
    expect(changed).toEqual({ fromBottom: 42 });
    expect(capture).toHaveBeenCalledTimes(1);
  });

  it("restores only when snapshot exists", () => {
    const capture = vi.fn();
    const restore = vi.fn();
    const component = new HistoryAnchorSnapshot({ historyKey: "k", capture, restore });

    component.componentDidUpdate({ historyKey: "p", capture, restore }, {}, null);
    expect(restore).toHaveBeenCalledTimes(0);

    component.componentDidUpdate({ historyKey: "p", capture, restore }, {}, { fromBottom: 12 });
    expect(restore).toHaveBeenCalledTimes(1);
    expect(restore).toHaveBeenCalledWith({ fromBottom: 12 });
  });
});
