import { ref } from "vue";

export interface AccountSwipeOptions {
  canSwipe: () => boolean;
  hasPrev: () => boolean;
  hasNext: () => boolean;
  onStep: (delta: -1 | 1) => void;
}

function isHorizontallyScrollable(el: Element): boolean {
  if (!(el instanceof HTMLElement)) return false;
  if (el.scrollWidth <= el.clientWidth + 4) return false;
  const overflowX = window.getComputedStyle(el).overflowX;
  return overflowX === "auto" || overflowX === "scroll";
}

export function shouldIgnoreSwipeTarget(
  target: EventTarget | null,
  boundary: Element | null,
): boolean {
  let node = target instanceof Element ? target : null;
  while (node && node !== boundary) {
    if (
      node.matches(
        "dialog, canvas, input, textarea, select, [contenteditable], .lp-chart, .lp-legend, .m-account-strip, [data-no-account-swipe]",
      )
    ) {
      return true;
    }
    if (isHorizontallyScrollable(node)) {
      return true;
    }
    node = node.parentElement;
  }
  return false;
}

export function useAccountSwipe(options: AccountSwipeOptions) {
  const dragX = ref(0);
  const swiping = ref(false);
  const slideDirection = ref<"left" | "right" | "">("");

  let startX = 0;
  let startY = 0;
  let lastX = 0;
  let startTime = 0;
  let axis: "none" | "x" | "y" = "none";
  let ignored = false;
  let slideTimer: ReturnType<typeof setTimeout> | undefined;

  function clearSlideTimer() {
    if (slideTimer) {
      clearTimeout(slideTimer);
      slideTimer = undefined;
    }
  }

  function triggerSlide(dir: "left" | "right", delta: -1 | 1) {
    clearSlideTimer();
    slideDirection.value = dir;
    options.onStep(delta);
    slideTimer = setTimeout(() => {
      slideDirection.value = "";
      slideTimer = undefined;
    }, 240);
  }

  function onTouchStart(event: TouchEvent) {
    axis = "none";
    dragX.value = 0;
    swiping.value = false;
    if (!options.canSwipe() || event.touches.length !== 1) {
      ignored = true;
      return;
    }
    const boundary =
      event.currentTarget instanceof Element ? event.currentTarget : null;
    if (shouldIgnoreSwipeTarget(event.target, boundary)) {
      ignored = true;
      return;
    }
    const touch = event.touches[0]!;
    ignored = false;
    startX = touch.clientX;
    startY = touch.clientY;
    lastX = touch.clientX;
    startTime = Date.now();
  }

  function onTouchMove(event: TouchEvent) {
    if (ignored || !options.canSwipe() || event.touches.length !== 1) return;
    const touch = event.touches[0]!;
    const dx = touch.clientX - startX;
    const dy = touch.clientY - startY;
    lastX = touch.clientX;

    if (axis === "none") {
      if (Math.hypot(dx, dy) < 12) return;
      if (Math.abs(dx) > Math.abs(dy) * 1.35) {
        axis = "x";
        swiping.value = true;
      } else {
        axis = "y";
        return;
      }
    }

    if (axis !== "x") return;

    const blockedEdge =
      (dx > 0 && !options.hasPrev()) || (dx < 0 && !options.hasNext());
    const factor = blockedEdge ? 0.18 : 0.45;
    dragX.value = Math.max(-96, Math.min(96, dx * factor));
  }

  function finishTouch(cancelled: boolean) {
    if (!ignored && axis === "x" && !cancelled && options.canSwipe()) {
      const dx = lastX - startX;
      const elapsed = Math.max(1, Date.now() - startTime);
      const velocity = Math.abs(dx) / elapsed;
      const shouldCommit =
        Math.abs(dx) >= 56 || (Math.abs(dx) >= 32 && velocity >= 0.45);
      if (shouldCommit) {
        if (dx < 0 && options.hasNext()) {
          triggerSlide("left", 1);
        } else if (dx > 0 && options.hasPrev()) {
          triggerSlide("right", -1);
        }
      }
    }
    axis = "none";
    ignored = false;
    dragX.value = 0;
    swiping.value = false;
  }

  function onTouchEnd() {
    finishTouch(false);
  }

  function onTouchCancel() {
    finishTouch(true);
  }

  function cleanup() {
    clearSlideTimer();
  }

  return {
    dragX,
    swiping,
    slideDirection,
    onTouchStart,
    onTouchMove,
    onTouchEnd,
    onTouchCancel,
    cleanup,
  };
}
