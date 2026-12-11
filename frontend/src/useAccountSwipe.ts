import { ref } from "vue";

export interface AccountSwipeOptions {
  canSwipe: () => boolean;
  hasPrev: () => boolean;
  hasNext: () => boolean;
  onStep: (delta: -1 | 1) => void;
}

const HARD_IGNORE_SELECTOR =
  "dialog, canvas, input, textarea, select, [contenteditable], .lp-chart, .lp-legend, .m-account-strip, [data-no-account-swipe]";

const AXIS_LOCK_DISTANCE = 7;
const AXIS_LOCK_RATIO = 1.05;
const COMMIT_DISTANCE = 38;
const FLICK_MIN_DISTANCE = 20;
const FLICK_MIN_VELOCITY = 0.25; // px/ms
const VELOCITY_WINDOW_MS = 100;
const DRAG_FOLLOW_FACTOR = 0.78;
const EDGE_RESIST_FACTOR = 0.18;
const MAX_DRAG_OFFSET = 140;

function isHorizontallyScrollable(el: Element): el is HTMLElement {
  if (!(el instanceof HTMLElement)) return false;
  if (el.scrollWidth <= el.clientWidth + 4) return false;
  const overflowX = window.getComputedStyle(el).overflowX;
  return overflowX === "auto" || overflowX === "scroll";
}

function findScrollContainer(
  target: EventTarget | null,
  boundary: Element | null,
): HTMLElement | null {
  let node = target instanceof Element ? target : null;
  while (node && node !== boundary) {
    if (isHorizontallyScrollable(node)) return node;
    node = node.parentElement;
  }
  return null;
}

function canScrollInSwipeDirection(el: HTMLElement, dx: number): boolean {
  if (dx < 0) {
    // Swiping left scrolls the horizontal container toward the right end.
    return el.scrollLeft + el.clientWidth < el.scrollWidth - 2;
  }
  if (dx > 0) {
    // Swiping right scrolls the horizontal container toward the left end.
    return el.scrollLeft > 2;
  }
  return false;
}

export function shouldIgnoreSwipeTarget(
  target: EventTarget | null,
  boundary: Element | null,
): boolean {
  let node = target instanceof Element ? target : null;
  while (node && node !== boundary) {
    if (node.matches(HARD_IGNORE_SELECTOR)) {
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
  let samples: { x: number; t: number }[] = [];
  let scrollContainer: HTMLElement | null = null;
  let axis: "none" | "x" | "y" = "none";
  let ignored = false;
  let slideTimer: ReturnType<typeof setTimeout> | undefined;

  function clearSlideTimer() {
    if (slideTimer) {
      clearTimeout(slideTimer);
      slideTimer = undefined;
    }
  }

  function playSlide(dir: "left" | "right") {
    clearSlideTimer();
    slideDirection.value = "";
    slideDirection.value = dir;
    slideTimer = setTimeout(() => {
      slideDirection.value = "";
      slideTimer = undefined;
    }, 220);
  }

  function triggerSlide(dir: "left" | "right", delta: -1 | 1) {
    clearSlideTimer();
    slideDirection.value = "";
    options.onStep(delta);
    playSlide(dir);
  }

  function recordSample(x: number, t: number) {
    samples.push({ x, t });
    const cutoff = t - VELOCITY_WINDOW_MS;
    while (samples.length > 2 && samples[0]!.t < cutoff) {
      samples.shift();
    }
  }

  function recentSwipeMotion(now: number): { dx: number; velocity: number } {
    if (samples.length < 2) return { dx: 0, velocity: 0 };
    const latest = samples[samples.length - 1]!;
    const cutoff = now - VELOCITY_WINDOW_MS;
    let anchor = samples[0]!;
    for (let i = samples.length - 2; i >= 0; i--) {
      anchor = samples[i]!;
      if (anchor.t <= cutoff) break;
    }
    const dx = latest.x - anchor.x;
    const dt = Math.max(1, latest.t - anchor.t);
    return { dx, velocity: Math.abs(dx) / dt };
  }

  function onTouchStart(event: TouchEvent) {
    axis = "none";
    dragX.value = 0;
    swiping.value = false;
    scrollContainer = null;
    samples = [];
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
    scrollContainer = findScrollContainer(event.target, boundary);
    const touch = event.touches[0]!;
    ignored = false;
    startX = touch.clientX;
    startY = touch.clientY;
    lastX = touch.clientX;
    recordSample(touch.clientX, Date.now());
  }

  function onTouchMove(event: TouchEvent) {
    if (ignored || !options.canSwipe() || event.touches.length !== 1) return;
    const touch = event.touches[0]!;
    const dx = touch.clientX - startX;
    const dy = touch.clientY - startY;
    lastX = touch.clientX;
    recordSample(touch.clientX, Date.now());

    if (axis === "none") {
      if (Math.hypot(dx, dy) < AXIS_LOCK_DISTANCE) return;
      if (Math.abs(dx) >= Math.abs(dy) * AXIS_LOCK_RATIO) {
        if (scrollContainer && canScrollInSwipeDirection(scrollContainer, dx)) {
          ignored = true;
          axis = "y";
          return;
        }
        axis = "x";
        swiping.value = true;
      } else {
        axis = "y";
        return;
      }
    }

    if (axis !== "x") return;

    // Prevent WebView vertical scroll takeover / touchcancel once horizontal swipe locks.
    if (event.cancelable) {
      event.preventDefault();
    }

    const blockedEdge =
      (dx > 0 && !options.hasPrev()) || (dx < 0 && !options.hasNext());
    const factor = blockedEdge ? EDGE_RESIST_FACTOR : DRAG_FOLLOW_FACTOR;
    dragX.value = Math.max(
      -MAX_DRAG_OFFSET,
      Math.min(MAX_DRAG_OFFSET, dx * factor),
    );
  }

  function finishTouch(cancelled: boolean) {
    if (!ignored && axis === "x" && !cancelled && options.canSwipe()) {
      const dx = lastX - startX;
      const recent = recentSwipeMotion(Date.now());
      const pulledBack =
        Math.abs(recent.dx) >= 12 &&
        Math.sign(recent.dx) !== Math.sign(dx) &&
        Math.abs(dx) < COMMIT_DISTANCE * 1.4;
      const sameDirFlick =
        recent.dx === 0 || Math.sign(recent.dx) === Math.sign(dx);
      const shouldCommit =
        !pulledBack &&
        (Math.abs(dx) >= COMMIT_DISTANCE ||
          (sameDirFlick &&
            Math.abs(dx) >= FLICK_MIN_DISTANCE &&
            recent.velocity >= FLICK_MIN_VELOCITY));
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
    scrollContainer = null;
    samples = [];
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
    playSlide,
    onTouchStart,
    onTouchMove,
    onTouchEnd,
    onTouchCancel,
    cleanup,
  };
}
