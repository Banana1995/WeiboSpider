// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { pushBackHandler, resetBackStackForTest } from "./appHistory";

describe("appHistory", () => {
  afterEach(() => {
    resetBackStackForTest();
    vi.restoreAllMocks();
  });

  it("invokes the top handler on popstate in LIFO order", () => {
    const pushSpy = vi
      .spyOn(window.history, "pushState")
      .mockImplementation(() => {});
    const backSpy = vi
      .spyOn(window.history, "back")
      .mockImplementation(() => {});

    const first = vi.fn();
    const second = vi.fn();
    const releaseFirst = pushBackHandler(first);
    const releaseSecond = pushBackHandler(second);
    expect(pushSpy).toHaveBeenCalledTimes(2);

    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(second).toHaveBeenCalledTimes(1);
    expect(first).not.toHaveBeenCalled();

    // Calling release after popstate already popped it should NOT call history.back()
    releaseSecond();
    expect(backSpy).not.toHaveBeenCalled();

    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(first).toHaveBeenCalledTimes(1);
    releaseFirst();
    expect(backSpy).not.toHaveBeenCalled();
  });

  it("cleans up history entry without triggering lower handler when released manually", async () => {
    vi.spyOn(window.history, "pushState").mockImplementation(() => {});
    const backSpy = vi.spyOn(window.history, "back").mockImplementation(() => {
      window.dispatchEvent(new PopStateEvent("popstate"));
    });

    const bottom = vi.fn();
    const top = vi.fn();
    const releaseBottom = pushBackHandler(bottom);
    const releaseTop = pushBackHandler(top);

    releaseTop();
    await Promise.resolve();
    expect(backSpy).toHaveBeenCalledTimes(1);
    expect(top).not.toHaveBeenCalled();
    expect(bottom).not.toHaveBeenCalled();

    // Now a real user back press still triggers bottom
    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(bottom).toHaveBeenCalledTimes(1);
    releaseBottom();
  });

  it("coalesces multiple releases in one tick into a single history.go(-N)", async () => {
    vi.spyOn(window.history, "pushState").mockImplementation(() => {});
    const goSpy = vi.spyOn(window.history, "go").mockImplementation(() => {
      window.dispatchEvent(new PopStateEvent("popstate"));
    });

    const first = vi.fn();
    const second = vi.fn();
    const releaseFirst = pushBackHandler(first);
    const releaseSecond = pushBackHandler(second);

    releaseSecond();
    releaseFirst();
    await Promise.resolve();

    expect(goSpy).toHaveBeenCalledTimes(1);
    expect(goSpy).toHaveBeenCalledWith(-2);
    expect(first).not.toHaveBeenCalled();
    expect(second).not.toHaveBeenCalled();
  });

  it("reuses history slot via replaceState when release and push happen in the same tick", async () => {
    const pushSpy = vi
      .spyOn(window.history, "pushState")
      .mockImplementation(() => {});
    const replaceSpy = vi
      .spyOn(window.history, "replaceState")
      .mockImplementation(() => {});
    const backSpy = vi
      .spyOn(window.history, "back")
      .mockImplementation(() => {});

    const first = vi.fn();
    const second = vi.fn();
    const releaseFirst = pushBackHandler(first);
    expect(pushSpy).toHaveBeenCalledTimes(1);

    releaseFirst();
    const releaseSecond = pushBackHandler(second);
    await Promise.resolve();

    expect(replaceSpy).toHaveBeenCalledTimes(1);
    expect(backSpy).not.toHaveBeenCalled();
    expect(pushSpy).toHaveBeenCalledTimes(1);

    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(second).toHaveBeenCalledTimes(1);
    expect(first).not.toHaveBeenCalled();
    releaseSecond();
  });
});
