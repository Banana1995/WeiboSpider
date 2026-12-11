// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { useAccountSwipe } from "./useAccountSwipe";

function touchEvent(
  clientX: number,
  clientY: number,
  target: EventTarget | null = null,
  currentTarget: EventTarget | null = null,
  preventDefault = vi.fn(),
): TouchEvent {
  return {
    touches: [{ clientX, clientY }],
    target,
    currentTarget,
    cancelable: true,
    preventDefault,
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

  it("commits on light quick flicks, diagonal thumb arcs, and calls preventDefault once locked", () => {
    vi.useFakeTimers();
    try {
      const onStep = vi.fn();
      const swipe = useAccountSwipe({
        canSwipe: () => true,
        hasPrev: () => true,
        hasNext: () => true,
        onStep,
      });

      // Pause briefly after touchstart, then do a short, quick 24px flick.
      const prevent = vi.fn();
      vi.setSystemTime(1000);
      swipe.onTouchStart(touchEvent(220, 300));
      vi.setSystemTime(1200);
      swipe.onTouchMove(touchEvent(208, 308, null, null, prevent));
      vi.setSystemTime(1230);
      swipe.onTouchMove(touchEvent(196, 314, null, null, prevent));
      expect(swipe.swiping.value).toBe(true);
      expect(prevent).toHaveBeenCalled();
      swipe.onTouchEnd();

      expect(onStep).toHaveBeenCalledWith(1);
      swipe.cleanup();
    } finally {
      vi.useRealTimers();
    }
  });

  it("hands off horizontal scroll rail at its edge while preserving inner rail scrolling", () => {
    const onStep = vi.fn();
    const swipe = useAccountSwipe({
      canSwipe: () => true,
      hasPrev: () => true,
      hasNext: () => true,
      onStep,
    });

    const container = document.createElement("main");
    const rail = document.createElement("div");
    rail.style.overflowX = "auto";
    Object.defineProperty(rail, "scrollWidth", {
      value: 600,
      configurable: true,
    });
    Object.defineProperty(rail, "clientWidth", {
      value: 300,
      configurable: true,
    });
    let scrollLeft = 0;
    Object.defineProperty(rail, "scrollLeft", {
      get: () => scrollLeft,
      set: (v) => {
        scrollLeft = v;
      },
      configurable: true,
    });
    const card = document.createElement("button");
    rail.appendChild(card);
    container.appendChild(rail);

    // At left edge (scrollLeft = 0): swiping left scrolls rail -> ignore account swipe.
    swipe.onTouchStart(touchEvent(260, 200, card, container));
    swipe.onTouchMove(touchEvent(180, 202, card, container));
    swipe.onTouchEnd();
    expect(onStep).not.toHaveBeenCalled();

    // At left edge (scrollLeft = 0): swiping right cannot scroll rail further -> switch to prev account!
    swipe.onTouchStart(touchEvent(120, 200, card, container));
    swipe.onTouchMove(touchEvent(180, 204, card, container));
    swipe.onTouchEnd();
    expect(onStep).toHaveBeenCalledWith(-1);

    // At right edge (scrollLeft = 300): swiping left cannot scroll rail further -> switch to next account!
    scrollLeft = 300;
    swipe.onTouchStart(touchEvent(260, 200, card, container));
    swipe.onTouchMove(touchEvent(200, 202, card, container));
    swipe.onTouchEnd();
    expect(onStep).toHaveBeenCalledWith(1);
    swipe.cleanup();
  });
});
