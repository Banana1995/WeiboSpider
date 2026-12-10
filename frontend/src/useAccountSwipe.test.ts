// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { useAccountSwipe } from "./useAccountSwipe";

function touchEvent(
  clientX: number,
  clientY: number,
  target: EventTarget | null = null,
  currentTarget: EventTarget | null = null,
): TouchEvent {
  return {
    touches: [{ clientX, clientY }],
    target,
    currentTarget,
  } as unknown as TouchEvent;
}

describe("useAccountSwipe", () => {
  it("switches to next account on horizontal left swipe", () => {
    const onStep = vi.fn();
    const swipe = useAccountSwipe({
      canSwipe: () => true,
      hasPrev: () => false,
      hasNext: () => true,
      onStep,
    });

    swipe.onTouchStart(touchEvent(260, 200));
    swipe.onTouchMove(touchEvent(180, 204));
    expect(swipe.swiping.value).toBe(true);
    expect(swipe.dragX.value).toBeLessThan(0);

    swipe.onTouchEnd();
    expect(onStep).toHaveBeenCalledWith(1);
    expect(swipe.dragX.value).toBe(0);
    expect(swipe.swiping.value).toBe(false);
    swipe.cleanup();
  });

  it("switches to previous account on horizontal right swipe", () => {
    const onStep = vi.fn();
    const swipe = useAccountSwipe({
      canSwipe: () => true,
      hasPrev: () => true,
      hasNext: () => false,
      onStep,
    });

    swipe.onTouchStart(touchEvent(100, 200));
    swipe.onTouchMove(touchEvent(190, 205));
    swipe.onTouchEnd();
    expect(onStep).toHaveBeenCalledWith(-1);
    swipe.cleanup();
  });

  it("ignores vertical scrolling gestures", () => {
    const onStep = vi.fn();
    const swipe = useAccountSwipe({
      canSwipe: () => true,
      hasPrev: () => true,
      hasNext: () => true,
      onStep,
    });

    swipe.onTouchStart(touchEvent(200, 200));
    swipe.onTouchMove(touchEvent(190, 320));
    swipe.onTouchMove(touchEvent(120, 340));
    swipe.onTouchEnd();

    expect(onStep).not.toHaveBeenCalled();
    expect(swipe.swiping.value).toBe(false);
    swipe.cleanup();
  });

  it("ignores touches starting inside charts, inputs, or open dialogs", () => {
    const onStep = vi.fn();
    const swipe = useAccountSwipe({
      canSwipe: () => true,
      hasPrev: () => true,
      hasNext: () => true,
      onStep,
    });

    const container = document.createElement("main");
    const chart = document.createElement("div");
    chart.className = "lp-chart";
    const inner = document.createElement("span");
    chart.appendChild(inner);
    container.appendChild(chart);

    swipe.onTouchStart(touchEvent(260, 200, inner, container));
    swipe.onTouchMove(touchEvent(140, 202, inner, container));
    swipe.onTouchEnd();

    expect(onStep).not.toHaveBeenCalled();
    swipe.cleanup();
  });

  it("applies edge resistance and does not step past boundaries", () => {
    const onStep = vi.fn();
    const swipe = useAccountSwipe({
      canSwipe: () => true,
      hasPrev: () => false,
      hasNext: () => true,
      onStep,
    });

    swipe.onTouchStart(touchEvent(100, 200));
    swipe.onTouchMove(touchEvent(200, 200));
    expect(swipe.dragX.value).toBeCloseTo(18, 0);
    swipe.onTouchEnd();

    expect(onStep).not.toHaveBeenCalled();
    swipe.cleanup();
  });
});
