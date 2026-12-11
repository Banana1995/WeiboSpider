import { ref } from "vue";

export interface PullToRefreshOptions {
  canPull: () => boolean;
  onRefresh: () => void | Promise<void>;
}

const THRESHOLD = 64;
const MAX_PULL = 104;

export function usePullToRefresh(options: PullToRefreshOptions) {
  const pullY = ref(0);
  const pulling = ref(false);
  const refreshing = ref(false);

  let startX = 0;
  let startY = 0;
  let axis: "none" | "y" | "other" = "none";
  let timer: ReturnType<typeof setTimeout> | undefined;

  function clearTimer() {
    if (timer) {
      clearTimeout(timer);
      timer = undefined;
    }
  }

  function onTouchStart(event: TouchEvent) {
    axis = "none";
    pulling.value = false;
    pullY.value = 0;
    if (
      refreshing.value ||
      !options.canPull() ||
      event.touches.length !== 1 ||
      (typeof window !== "undefined" && window.scrollY > 2)
    ) {
      axis = "other";
      return;
    }
    const target = event.target instanceof Element ? event.target : null;
    if (
      target?.closest(
        "dialog, .lp-chart, canvas, .m-ch-rail, .m-account-strip, .m-legend-rail, input, textarea, select",
      )
    ) {
      axis = "other";
      return;
    }
    const touch = event.touches[0]!;
    startX = touch.clientX;
    startY = touch.clientY;
  }

  function onTouchMove(event: TouchEvent) {
    if (axis === "other" || refreshing.value || event.touches.length !== 1)
      return;
    const touch = event.touches[0]!;
    const dx = touch.clientX - startX;
    const dy = touch.clientY - startY;

    if (axis === "none") {
      if (Math.hypot(dx, dy) < 10) return;
      if (dy > 0 && dy > Math.abs(dx) * 1.5 && window.scrollY <= 2) {
        axis = "y";
        pulling.value = true;
      } else {
        axis = "other";
        return;
      }
    }

    if (axis !== "y") return;
    if (dy <= 0) {
      pullY.value = 0;
      return;
    }
    // Damped resistance curve so pulling feels tactile like iOS/Android native
    pullY.value = Math.min(MAX_PULL, Math.round(dy * 0.48));
  }

  function finish(cancelled: boolean) {
    if (axis === "y" && !cancelled && pullY.value >= THRESHOLD) {
      refreshing.value = true;
      pulling.value = false;
      pullY.value = 52;
      void Promise.resolve(options.onRefresh()).finally(() => {
        clearTimer();
        timer = setTimeout(() => {
          refreshing.value = false;
          pullY.value = 0;
          timer = undefined;
        }, 650);
      });
    } else {
      pulling.value = false;
      pullY.value = 0;
    }
    axis = "none";
  }

  function onTouchEnd() {
    finish(false);
  }

  function onTouchCancel() {
    finish(true);
  }

  function cleanup() {
    clearTimer();
  }

  return {
    pullY,
    pulling,
    refreshing,
    threshold: THRESHOLD,
    onTouchStart,
    onTouchMove,
    onTouchEnd,
    onTouchCancel,
    cleanup,
  };
}
