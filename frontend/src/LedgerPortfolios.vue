<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from "vue";
import {
  errorText,
  LedgerError,
  query,
  requestConditional,
  type Account,
  type Page,
} from "./ledger";
import {
  hydrateLedgerPersist,
  peekPersisted,
  putPersisted,
} from "./ledgerPersistCache";
import { validPortfolio, type Portfolio } from "./ledgerPortfolios";
import { useLedgerRead } from "./useLedgerRead";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import LedgerOverview from "./LedgerOverview.vue";
import LedgerPortfolioDialog from "./LedgerPortfolioDialog.vue";
import { appMode } from "./appMode";
import { useAccountSwipe } from "./useAccountSwipe";
import "./ledgerPortfolios.css";

const props = defineProps<{ accounts: Account[]; refreshKey: number }>();
const emit = defineEmits<{
  account: [event: { id: string; portfolio: string }];
  locate: [
    event: { id: string; date: string; accountId: string; portfolio: string },
  ];
  edgeNext: [];
}>();
const { navigationLocked, locked, dialogs, invalidateWrites } =
  useLedgerWorkspace();
const list = reactive(useLedgerRead<Portfolio[]>());
const selected = ref("");
const mobilePortfolioStrip = ref<HTMLElement>();
const current = computed(() => list.data?.find((p) => p.id === selected.value));
const activeIndex = computed(
  () => list.data?.findIndex((p) => p.id === selected.value) ?? -1,
);
const modal = ref<"" | "create" | "edit" | "delete">("");
const actions = ref<HTMLDetailsElement>();
const pendingEdge = ref<"" | "last">("");
let generation = 0;

const PORTFOLIOS_CACHE_KEY = "list:portfolios";
function validPortfolioList(items: Portfolio[]): boolean {
  return (
    !items.some((p) => !validPortfolio(p)) &&
    new Set(items.map((p) => p.id)).size === items.length
  );
}
async function load(preferred = selected.value) {
  const currentGeneration = ++generation;
  const explicitPreferred = preferred !== "";
  if (explicitPreferred) selected.value = preferred;
  await hydrateLedgerPersist();
  if (currentGeneration !== generation) return;
  const cached = peekPersisted<Portfolio[]>(PORTFOLIOS_CACHE_KEY);
  if (cached?.value && validPortfolioList(cached.value)) {
    list.data = cached.value;
    if (pendingEdge.value === "last" && cached.value.length) {
      selected.value = cached.value[cached.value.length - 1]!.id;
      pendingEdge.value = "";
    } else {
      const target = explicitPreferred ? preferred : selected.value;
      selected.value = cached.value.some((p) => p.id === target)
        ? target
        : (cached.value[0]?.id ?? "");
    }
  }
  const selectionBeforeFetch = selected.value;
  await list.load(async (signal) => {
    const first = await requestConditional<Page<Portfolio>>(
      `/portfolios${query({ limit: "100" })}`,
      { signal, etag: cached?.etag || "" },
    );
    if (first.notModified && cached?.value) {
      return cached.value;
    }
    if (first.notModified) throw new LedgerError("invalid_response");
    const page = first.data;
    if (
      !page ||
      !Array.isArray(page.items) ||
      page.items.length > 100 ||
      (page.next_cursor !== undefined && typeof page.next_cursor !== "string")
    )
      throw new LedgerError("invalid_response");
    const items = [...page.items];
    let cursor = page.next_cursor ?? "";
    const cursors = new Set<string>([""]);
    while (cursor) {
      if (signal.aborted) throw new LedgerError("request_canceled");
      if (cursors.has(cursor) || cursors.size >= 100)
        throw new Error(
          "记录较多或分页发生变化，无法完整读取。请重新加载，不展示部分合计。",
        );
      cursors.add(cursor);
      const next = await requestConditional<Page<Portfolio>>(
        `/portfolios${query({ limit: "100", cursor })}`,
        { signal },
      );
      if (next.notModified) throw new LedgerError("invalid_response");
      const nextPage = next.data;
      if (
        !nextPage ||
        !Array.isArray(nextPage.items) ||
        nextPage.items.length > 100 ||
        (nextPage.next_cursor !== undefined &&
          typeof nextPage.next_cursor !== "string")
      )
        throw new LedgerError("invalid_response");
      items.push(...nextPage.items);
      cursor = nextPage.next_cursor ?? "";
    }
    if (!validPortfolioList(items)) throw new LedgerError("invalid_response");
    putPersisted(
      PORTFOLIOS_CACHE_KEY,
      items,
      !page.next_cursor ? first.etag : "",
    );
    return items;
  });
  if (currentGeneration !== generation || !list.data || list.error) return;
  if (pendingEdge.value === "last" && list.data.length) {
    selected.value = list.data[list.data.length - 1]!.id;
    pendingEdge.value = "";
    return;
  }
  const userChanged =
    selected.value !== "" && selected.value !== selectionBeforeFetch;
  const target = userChanged
    ? selected.value
    : explicitPreferred
      ? preferred
      : selected.value;
  selected.value = list.data.some((p) => p.id === target)
    ? target
    : (list.data[0]?.id ?? "");
}

function select(id: string) {
  if (navigationLocked.value) return;
  selected.value = id;
  if (actions.value) actions.value.open = false;
  void nextTick(() =>
    document
      .getElementById(`portfolio-tab-${id}`)
      ?.scrollIntoView?.({ block: "nearest", inline: "nearest" }),
  );
}
function tabsKey(event: KeyboardEvent) {
  if (
    navigationLocked.value ||
    !["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)
  )
    return;
  const tabs = Array.from(
    (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>(
      '[role="tab"]',
    ),
  );
  const index = tabs.indexOf(event.target as HTMLButtonElement);
  if (index < 0 || !tabs.length) return;
  event.preventDefault();
  const next =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? tabs.length - 1
        : (index + (event.key === "ArrowRight" ? 1 : -1) + tabs.length) %
          tabs.length;
  tabs[next]!.click();
  tabs[next]!.focus();
}
function open(mode: "create" | "edit" | "delete") {
  if (navigationLocked.value) return;
  if (actions.value) actions.value.open = false;
  modal.value = mode;
}
function closeActions(event: Event) {
  const menu = actions.value;
  if (menu?.open && !menu.contains(event.target as Node)) menu.open = false;
}
function actionsEscape(event: KeyboardEvent) {
  const menu = actions.value;
  if (event.key !== "Escape" || !menu?.open) return;
  event.stopPropagation();
  menu.open = false;
  menu.querySelector("summary")?.focus();
}
onMounted(() => {
  document.addEventListener("click", closeActions, true);
  document.addEventListener("keydown", actionsEscape);
});
function selectMobilePortfolio(id: string) {
  if (navigationLocked.value) return;
  selected.value = id;
  void nextTick(() => {
    mobilePortfolioStrip.value
      ?.querySelector<HTMLElement>(`[data-portfolio-id="${CSS.escape(id)}"]`)
      ?.scrollIntoView?.({
        behavior: "smooth",
        block: "nearest",
        inline: "center",
      });
  });
}
function stepMobilePortfolio(delta: -1 | 1) {
  const items = list.data ?? [];
  const idx = activeIndex.value;
  const target = idx >= 0 ? items[idx + delta] : undefined;
  if (target) {
    selectMobilePortfolio(target.id);
    return;
  }
  if (delta === 1) {
    emit("edgeNext");
  }
}
const portfolioSwipe = useAccountSwipe({
  canSwipe: () => appMode && !navigationLocked.value && dialogs.value === 0,
  hasPrev: () => activeIndex.value > 0,
  hasNext: () => true,
  onStep: stepMobilePortfolio,
});
function enterFromRight() {
  const items = list.data ?? [];
  if (items.length) {
    pendingEdge.value = "";
    selectMobilePortfolio(items[items.length - 1]!.id);
  } else {
    pendingEdge.value = "last";
  }
  portfolioSwipe.playSlide("right");
}
defineExpose({ enterFromRight });
onBeforeUnmount(() => {
  portfolioSwipe.cleanup();
  document.removeEventListener("click", closeActions, true);
  document.removeEventListener("keydown", actionsEscape);
});
function reload() {
  modal.value = "";
  invalidateWrites();
  void load();
}
const memberName = (id: string) =>
  props.accounts.find((a) => a.id === id)?.name ?? "已删除的账户";
watch(
  () => props.refreshKey,
  () => void load(),
  { immediate: true },
);
</script>

<template>
  <section
    v-if="appMode"
    aria-label="账户组合"
    class="m-portfolios-screen"
    data-test="app-portfolios"
  >
    <header class="m-topbar m-portfolio-topbar">
      <div
        v-if="list.data?.length"
        ref="mobilePortfolioStrip"
        class="m-account-strip m-account-strip-full"
        role="tablist"
        aria-label="选择组合"
        data-test="app-portfolio-strip"
      >
        <button
          v-for="p in list.data"
          :key="p.id"
          type="button"
          role="tab"
          class="m-account-chip"
          :data-portfolio-id="p.id"
          :aria-selected="selected === p.id"
          :disabled="navigationLocked"
          @click="selectMobilePortfolio(p.id)"
        >
          <span class="m-account-chip-name">{{ p.name }}</span>
        </button>
      </div>
      <span v-else class="m-brand-fallback">账户组合</span>
    </header>

    <div
      v-if="list.data && list.data.length > 1"
      class="m-swipe-dots"
      aria-label="左右滑动切换组合"
      data-test="app-portfolio-dots"
    >
      <button
        v-for="p in list.data"
        :key="p.id"
        type="button"
        class="m-swipe-dot"
        :class="{ 'is-active': selected === p.id }"
        :aria-label="`切换到${p.name}`"
        :aria-current="selected === p.id ? 'true' : undefined"
        @click="selectMobilePortfolio(p.id)"
      />
    </div>

    <p v-if="list.loading && !list.data" class="m-loading-state" role="status">
      正在读取账户组合…
    </p>
    <div v-else-if="list.error" class="m-empty-card">
      <p class="lp-error" role="alert">{{ errorText(list.error) }}</p>
      <button
        type="button"
        class="m-btn-ghost"
        :disabled="locked || list.loading"
        @click="load()"
      >
        重新读取组合
      </button>
    </div>
    <div
      v-else
      class="m-swipe-stage"
      :class="{
        'is-swiping': portfolioSwipe.swiping.value,
        'is-slide-left': portfolioSwipe.slideDirection.value === 'left',
        'is-slide-right': portfolioSwipe.slideDirection.value === 'right',
      }"
      :style="
        portfolioSwipe.dragX.value !== 0
          ? { transform: `translate3d(${portfolioSwipe.dragX.value}px, 0, 0)` }
          : undefined
      "
      @touchstart.passive="portfolioSwipe.onTouchStart"
      @touchmove="portfolioSwipe.onTouchMove"
      @touchend="portfolioSwipe.onTouchEnd"
      @touchcancel="portfolioSwipe.onTouchCancel"
    >
      <LedgerOverview
        v-if="current"
        :key="current.id"
        :account="current"
        :portfolio="current"
        :refresh-key="refreshKey"
        @account="emit('account', { id: $event, portfolio: current.name })"
        @locate="emit('locate', { ...$event, portfolio: current.name })"
      />
      <div v-else-if="list.data && !list.loading" class="m-empty-card">
        <strong class="m-empty-title">暂无账户组合</strong>
        <p>
          在网页端创建账户组合后，即可在此合并查看总资产、合并收益走势与各账户贡献。
        </p>
      </div>
    </div>
  </section>
  <section v-else aria-label="账户组合" class="lp-portfolios">
    <div v-if="list.data?.length" class="lp-portfolio-navigation">
      <div
        class="lp-account-tabs"
        role="tablist"
        aria-label="选择组合"
        @keydown="tabsKey"
      >
        <button
          v-for="p in list.data"
          :id="`portfolio-tab-${p.id}`"
          :key="p.id"
          role="tab"
          :aria-selected="selected === p.id"
          :aria-controls="`portfolio-panel-${p.id}`"
          :tabindex="selected === p.id ? 0 : -1"
          :title="p.name"
          :disabled="navigationLocked"
          @click="select(p.id)"
        >
          {{ p.name }}
        </button>
      </div>
      <button
        class="lp-text-button lp-new-portfolio"
        :disabled="navigationLocked"
        @click="open('create')"
      >
        ＋ 新建组合
      </button>
    </div>
    <p v-if="list.loading && !list.data" class="lp-empty" role="status">
      正在读取账户组合…
    </p>
    <div v-if="list.error" class="lp-empty">
      <p class="lp-error" role="alert">{{ errorText(list.error) }}</p>
      <button :disabled="locked || list.loading" @click="load()">
        重新读取组合
      </button>
    </div>
    <div
      v-else-if="current"
      :id="`portfolio-panel-${current.id}`"
      role="tabpanel"
      :aria-labelledby="`portfolio-tab-${current.id}`"
    >
      <div class="lp-portfolio-membership">
        <div class="lp-member-names">
          <span class="lp-muted"
            >{{ current.currency }} ·
            {{ current.account_ids.length }} 个成员</span
          ><span
            v-for="id in current.account_ids"
            :key="id"
            class="lp-member-chip"
            >{{ memberName(id) }}</span
          >
        </div>
        <div class="lp-actions">
          <button
            class="lp-text-button"
            :disabled="navigationLocked"
            @click="open('edit')"
          >
            调整成员
          </button>
          <details ref="actions" class="lp-portfolio-menu">
            <summary aria-label="组合操作">···</summary>
            <div>
              <button :disabled="navigationLocked" @click="open('edit')">
                重命名组合</button
              ><button :disabled="navigationLocked" @click="open('delete')">
                删除组合
              </button>
            </div>
          </details>
        </div>
      </div>
      <LedgerOverview
        :key="current.id"
        :account="current"
        :portfolio="current"
        :refresh-key="refreshKey"
        @account="emit('account', { id: $event, portfolio: current.name })"
        @locate="emit('locate', { ...$event, portfolio: current.name })"
      />
    </div>
    <section v-else-if="list.data && !list.loading" class="lp-income lp-empty">
      <h2>把分散的账户放在一起看</h2>
      <p>选择成员、给组合起名，就能查看合并收益和各账户贡献。</p>
      <button
        class="lp-primary"
        :disabled="navigationLocked || !accounts.length"
        @click="open('create')"
      >
        新建账户组合
      </button>
      <p v-if="!accounts.length" class="lp-muted">
        先在单账户中创建或导入投资记录。
      </p>
    </section>
    <template v-for="p in list.data" :key="p.id"
      ><div
        v-if="p.id !== selected"
        :id="`portfolio-panel-${p.id}`"
        role="tabpanel"
        :aria-labelledby="`portfolio-tab-${p.id}`"
        hidden
    /></template>
    <LedgerPortfolioDialog
      v-if="modal"
      :accounts="accounts"
      :portfolio="modal === 'create' ? undefined : current"
      :remove="modal === 'delete'"
      @close="modal = ''"
      @saved="load($event)"
      @deleted="load('')"
      @reload="reload"
    />
  </section>
</template>
