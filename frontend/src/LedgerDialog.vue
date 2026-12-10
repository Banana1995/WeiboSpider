<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from "vue";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import { errorText } from "./ledger";
import { appMode } from "./appMode";
import { pushBackHandler } from "./appHistory";

const props = withDefaults(
  defineProps<{
    title: string;
    caption?: string;
    dirty?: boolean;
    showWriteStatus?: boolean;
  }>(),
  { showWriteStatus: true },
);
const emit = defineEmits<{ close: [] }>();
const { locked, pending, busy, error, retry, label, dialogs } =
  useLedgerWorkspace();
const dialog = ref<HTMLDialogElement>();
const sheetPanel = ref<HTMLElement>();
const sheetScroll = ref<HTMLElement>();
const titleId = useId();
let opener: HTMLElement | null = null;
let releaseBack: (() => void) | null = null;

const sheetDragY = ref(0);
const sheetDragging = ref(false);
let sheetStartX = 0;
let sheetStartY = 0;
let sheetStartTime = 0;
let sheetAxis: "none" | "drag" | "scroll" = "none";
let sheetFromHeader = false;

function requestClose() {
  if (locked.value) return;
  emit("close");
}

function onSheetTouchStart(event: TouchEvent, fromHeader = false) {
  sheetAxis = "none";
  sheetDragging.value = false;
  sheetDragY.value = 0;
  if (!appMode || locked.value || event.touches.length !== 1) {
    sheetAxis = "scroll";
    return;
  }
  const scrollEl = sheetScroll.value;
  if (!fromHeader && scrollEl && scrollEl.scrollTop > 2) {
    sheetAxis = "scroll";
    return;
  }
  const touch = event.touches[0]!;
  sheetStartX = touch.clientX;
  sheetStartY = touch.clientY;
  sheetStartTime = Date.now();
  sheetFromHeader = fromHeader;
}

function onSheetTouchMove(event: TouchEvent) {
  if (!appMode || sheetAxis === "scroll" || event.touches.length !== 1) return;
  const touch = event.touches[0]!;
  const dx = touch.clientX - sheetStartX;
  const dy = touch.clientY - sheetStartY;

  if (sheetAxis === "none") {
    if (Math.hypot(dx, dy) < 6) return;
    const scrollEl = sheetScroll.value;
    const atTop = sheetFromHeader || !scrollEl || scrollEl.scrollTop <= 2;
    if (dy > 0 && dy > Math.abs(dx) * 1.1 && atTop) {
      sheetAxis = "drag";
      sheetDragging.value = true;
    } else {
      sheetAxis = "scroll";
      return;
    }
  }

  if (sheetAxis !== "drag") return;
  if (event.cancelable) event.preventDefault();
  sheetDragY.value = dy > 0 ? Math.min(340, dy) : 0;
}

function onSheetTouchEnd(cancelled = false) {
  if (sheetAxis === "drag") {
    const elapsed = Math.max(1, Date.now() - sheetStartTime);
    const velocity = sheetDragY.value / elapsed;
    const shouldClose =
      !cancelled &&
      (sheetDragY.value >= 64 || (sheetDragY.value >= 34 && velocity >= 0.45));
    sheetDragging.value = false;
    sheetDragY.value = 0;
    sheetAxis = "none";
    if (shouldClose) requestClose();
    return;
  }
  sheetDragging.value = false;
  sheetDragY.value = 0;
  sheetAxis = "none";
}

watch(error, (value) => {
  if (value && props.showWriteStatus !== false)
    void nextTick(() =>
      dialog.value?.querySelector<HTMLElement>(".lp-error")?.focus(),
    );
});

function backdrop(event: MouseEvent) {
  const element = dialog.value;
  if (!element || event.target !== element) return;
  if (appMode) {
    requestClose();
    return;
  }
  const r = element.getBoundingClientRect();
  if (
    event.clientX < r.left ||
    event.clientX > r.right ||
    event.clientY < r.top ||
    event.clientY > r.bottom
  )
    requestClose();
}

function beforeUnload(event: BeforeUnloadEvent) {
  if (locked.value || props.dirty) {
    event.preventDefault();
    event.returnValue = "";
  }
}

onMounted(() => {
  dialogs.value++;
  opener =
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
  dialog.value?.showModal();
  window.addEventListener("beforeunload", beforeUnload);
  if (appMode) {
    releaseBack = pushBackHandler(() => {
      if (!locked.value) emit("close");
    });
  }
});

onBeforeUnmount(() => {
  dialogs.value--;
  window.removeEventListener("beforeunload", beforeUnload);
  if (releaseBack) {
    releaseBack();
    releaseBack = null;
  }
  dialog.value?.close();
  void nextTick(() => {
    const remainingDialog = Array.from(
      document.querySelectorAll<HTMLDialogElement>("dialog[open]"),
    ).at(-1);
    const target =
      opener?.isConnected &&
      !opener.matches(":disabled") &&
      (!remainingDialog || remainingDialog.contains(opener))
        ? opener
        : (remainingDialog?.querySelector<HTMLElement>(
            ".lp-close:not(:disabled)",
          ) ??
          remainingDialog ??
          document.querySelector<HTMLElement>(
            ".ledger-page [data-ledger-focus]",
          ) ??
          document.querySelector<HTMLElement>(
            '.lp-account-tabs [aria-selected="true"]',
          ));
    target?.focus({ preventScroll: !!remainingDialog });
  });
});
</script>

<template>
  <dialog
    v-if="appMode"
    ref="dialog"
    class="lp-dialog m-sheet-portal"
    :aria-labelledby="titleId"
    :aria-busy="showWriteStatus !== false && busy && !!pending"
    @cancel.prevent="requestClose"
    @click="backdrop"
  >
    <div
      class="m-sheet-scrim"
      data-test="sheet-scrim"
      aria-hidden="true"
      :style="
        sheetDragY > 0
          ? { opacity: Math.max(0.18, 1 - sheetDragY / 360) }
          : undefined
      "
      @click.stop="requestClose"
    />
    <div
      ref="sheetPanel"
      class="m-sheet-panel"
      :class="{ 'm-sheet-dragging': sheetDragging }"
      :style="
        sheetDragY > 0
          ? { transform: `translateY(${sheetDragY}px)` }
          : undefined
      "
      @touchstart.passive="onSheetTouchStart($event, false)"
      @touchmove="onSheetTouchMove"
      @touchend="onSheetTouchEnd(false)"
      @touchcancel="onSheetTouchEnd(true)"
    >
      <header
        class="lp-dialog-header"
        @touchstart.stop.passive="onSheetTouchStart($event, true)"
      >
        <div>
          <span v-if="caption" class="lp-caption">{{ caption }}</span>
          <h2 :id="titleId">{{ title }}</h2>
          <slot name="title-extra" />
        </div>
        <button
          type="button"
          class="lp-close"
          aria-label="关闭弹窗"
          :disabled="locked"
          @click="requestClose"
        >
          ×
        </button>
      </header>
      <div ref="sheetScroll" class="m-sheet-scroll">
        <span
          v-if="
            showWriteStatus !== false && pending && busy && !pending.uncertain
          "
          class="sr-only"
          role="status"
          >正在保存{{ label }}…</span
        >
        <p
          v-if="showWriteStatus !== false && error"
          class="lp-error"
          role="alert"
          tabindex="-1"
        >
          {{ errorText(error) }}
        </p>
        <div
          v-if="
            showWriteStatus !== false && pending && (!busy || pending.uncertain)
          "
          class="lp-dialog-body lp-reference"
          role="status"
        >
          <strong>{{
            busy ? `正在确认${label}` : `${label}结果待确认`
          }}</strong>
          <p>请保留此页。账户、内容和请求已锁定，不要重复填写或刷新。</p>
          <button type="button" :disabled="busy" @click="retry">
            按原请求重试确认
          </button>
        </div>
        <slot :request-close="requestClose" />
      </div>
    </div>
  </dialog>
  <dialog
    v-else
    ref="dialog"
    class="lp-dialog"
    :aria-labelledby="titleId"
    :aria-busy="showWriteStatus !== false && busy && !!pending"
    @cancel.prevent="requestClose"
    @click="backdrop"
  >
    <header class="lp-dialog-header">
      <div>
        <span class="lp-caption">{{ caption }}</span>
        <h2 :id="titleId">{{ title }}</h2>
        <slot name="title-extra" />
      </div>
      <button
        type="button"
        class="lp-close"
        aria-label="关闭弹窗"
        :disabled="locked"
        @click="requestClose"
      >
        ×
      </button>
    </header>
    <span
      v-if="showWriteStatus !== false && pending && busy && !pending.uncertain"
      class="sr-only"
      role="status"
      >正在保存{{ label }}…</span
    >
    <p
      v-if="showWriteStatus !== false && error"
      class="lp-error"
      role="alert"
      tabindex="-1"
    >
      {{ errorText(error) }}
    </p>
    <div
      v-if="
        showWriteStatus !== false && pending && (!busy || pending.uncertain)
      "
      class="lp-dialog-body lp-reference"
      role="status"
    >
      <strong>{{ busy ? `正在确认${label}` : `${label}结果待确认` }}</strong>
      <p>请保留此页。账户、内容和请求已锁定，不要重复填写或刷新。</p>
      <button type="button" :disabled="busy" @click="retry">
        按原请求重试确认
      </button>
    </div>
    <slot :request-close="requestClose" />
  </dialog>
</template>
