<script setup lang="ts">
import ModuleHeader from "./ModuleHeader.vue";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  provide,
  reactive,
  ref,
  shallowRef,
  watch,
} from "vue";
import LedgerOverview from "./LedgerOverview.vue";
import LedgerPortfolios from "./LedgerPortfolios.vue";
import AccountRecords from "./AccountRecords.vue";
import LedgerRecordDialog from "./LedgerRecordDialog.vue";
import LedgerAccountDialog from "./LedgerAccountDialog.vue";
import LedgerDialog from "./LedgerDialog.vue";
import ImportDiffDialog from "./ImportDiffDialog.vue";
import LedgerManagement from "./LedgerManagement.vue";
import LedgerHoldings from "./LedgerHoldings.vue";
import MobileProfileView from "./MobileProfileView.vue";
import {
  all,
  errorText,
  failure,
  LedgerError,
  query,
  requestConditional,
  setAccountArchived,
  type Account,
  type Instrument,
  type Page,
} from "./ledger";
import {
  hydrateLedgerPersist,
  peekPersisted,
  putPersisted,
} from "./ledgerPersistCache";
import { opaqueID, validDay, versionString } from "./ledgerView";
import {
  createLedgerWorkspace,
  ledgerWorkspaceKey,
} from "./useLedgerWorkspace";
import { useLedgerRead } from "./useLedgerRead";
import { useLedgerPrefetch } from "./useLedgerPrefetch";
import { applyTabOrder, loadTabOrder, saveTabOrder } from "./ledgerTabOrder";
import { importResultText, type ImportReport } from "./ledgerImport";
import { appMode } from "./appMode";
import { pushBackHandler } from "./appHistory";
import { useAccountSwipe } from "./useAccountSwipe";
import { usePullToRefresh } from "./usePullToRefresh";
import "./ledger.css";
import "./mobileApp.css";

const emit = defineEmits<{ locked: [value: boolean] }>();
const accounts = reactive(useLedgerRead<Account[]>());
const instruments = reactive(useLedgerRead<Instrument[]>());
const selected = ref("");
const tabOrder = ref<string[]>(loadTabOrder());
const orderedAccounts = computed(() =>
  applyTabOrder(accounts.data ?? [], tabOrder.value),
);
const activeAccounts = computed(() =>
  orderedAccounts.value.filter((a) => !a.archived),
);
const archivedAccounts = computed(() =>
  orderedAccounts.value.filter((a) => Boolean(a.archived)),
);
const tablist = ref<HTMLElement>();
const draggingId = ref("");
let suppressTabClick = false;
let tabDrag: {
  id: string;
  pointerId: number;
  startX: number;
  moved: boolean;
} | null = null;
const workspaceView = ref<"accounts" | "portfolios">("accounts");
const portfoliosOpened = ref(false);
const returnsOpened = ref(!appMode);
const recordsOpened = ref(!appMode);
const returnPortfolio = ref("");
const archiveOrigin = ref<"" | "profile" | "portfolios">("");
const restoringArchived = ref(false);
const account = computed(() =>
  accounts.data?.find((a) => a.id === selected.value),
);
const viewingArchived = computed(() => Boolean(account.value?.archived));
const manage = ref(false);
const managementTab = ref("info");
const refreshKey = ref(0);
const records = ref<InstanceType<typeof AccountRecords>>();
const holdingsRef = ref<InstanceType<typeof LedgerHoldings>>();
const portfoliosRef = ref<InstanceType<typeof LedgerPortfolios>>();
type AppTab = "portfolios" | "holdings" | "returns" | "records" | "profile";
const APP_TABS: readonly AppTab[] = [
  "portfolios",
  "holdings",
  "returns",
  "records",
  "profile",
];
const appTab = ref<AppTab>("holdings");
const activeTabIndex = computed(() => APP_TABS.indexOf(appTab.value));
const mobileAccountStrip = ref<HTMLElement>();
let releaseTabBack: (() => void) | null = null;
let releaseDrillBack: (() => void) | null = null;
const activeAccountIndex = computed(() =>
  activeAccounts.value.findIndex((a) => a.id === selected.value),
);
const importedAccount = ref("");
const importReport = shallowRef<ImportReport>();
const modal = ref<"" | "create" | "edit" | "detail" | "account">("");
const recordId = ref("");
const workspace = createLedgerWorkspace(() => {
  refreshKey.value++;
});
provide(ledgerWorkspaceKey, workspace);
const { locked, navigationLocked, pending, busy, error, notice, retry, label } =
  workspace;
const readyAccount = ref("");
watch(refreshKey, () => workspace.invalidateReads(), { flush: "sync" });
watch(
  [selected, workspace.cacheEpoch],
  () => {
    readyAccount.value = "";
  },
  { flush: "sync" },
);
useLedgerPrefetch(
  () => ({
    accounts: activeAccounts.value,
    selected: viewingArchived.value ? "" : selected.value,
    ready: readyAccount.value,
    paused:
      navigationLocked.value ||
      manage.value ||
      viewingArchived.value ||
      workspaceView.value !== "accounts" ||
      (appMode && appTab.value === "portfolios"),
    epoch: workspace.cacheEpoch.value,
    holdingsOnly: appMode && !returnsOpened.value,
  }),
  workspace.accountCache,
  workspace.benchmarkCache,
);
watch(navigationLocked, (value) => emit("locked", value), {
  immediate: true,
  flush: "sync",
});
let noticeTimer: ReturnType<typeof setTimeout> | undefined;
watch(notice, (value) => {
  clearTimeout(noticeTimer);
  noticeTimer = value
    ? setTimeout(() => {
        notice.value = "";
        noticeTimer = undefined;
      }, 5000)
    : undefined;
});
let accountRequest = 0;
const ACCOUNTS_CACHE_KEY = "list:accounts";
function validAccountsList(items: Account[]): boolean {
  return (
    !items.some(
      (a) =>
        !a ||
        !opaqueID(a.id) ||
        typeof a.name !== "string" ||
        !["CNY", "HKD", "USD"].includes(a.currency) ||
        a.current_holdings_input !== "manual_snapshot" ||
        !validDay(a.opening_date) ||
        !versionString(a.version) ||
        (a.archived !== undefined && typeof a.archived !== "boolean") ||
        (a.archived_at !== undefined && typeof a.archived_at !== "string"),
    ) && new Set(items.map((a) => a.id)).size === items.length
  );
}
function resolveSelection(
  list: Account[],
  target: string,
  allowArchived: boolean,
): string {
  const hit = list.find((a) => a.id === target);
  if (hit && (allowArchived || !hit.archived)) return hit.id;
  return activeAccounts.value[0]?.id ?? "";
}
async function loadAccounts(preferred = selected.value) {
  const generation = ++accountRequest;
  const explicitPreferred = preferred !== "";
  if (explicitPreferred) selected.value = preferred;
  await hydrateLedgerPersist();
  if (generation !== accountRequest) return;
  const cached = peekPersisted<Account[]>(ACCOUNTS_CACHE_KEY);
  if (cached?.value && validAccountsList(cached.value)) {
    accounts.data = cached.value;
    const target = explicitPreferred ? preferred : selected.value;
    selected.value = resolveSelection(
      cached.value,
      target,
      Boolean(archiveOrigin.value) || explicitPreferred,
    );
  } else {
    accounts.clear();
  }
  const selectionBeforeFetch = selected.value;
  await accounts.load(async (signal) => {
    const first = await requestConditional<Page<Account>>(
      `/accounts${query({ limit: "100" })}`,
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
      const next = await requestConditional<Page<Account>>(
        `/accounts${query({ limit: "100", cursor })}`,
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
    if (!validAccountsList(items)) throw new LedgerError("invalid_response");
    putPersisted(
      ACCOUNTS_CACHE_KEY,
      items,
      !page.next_cursor ? first.etag : "",
    );
    return items;
  });
  if (generation === accountRequest && accounts.data) {
    // Preserve any account the user already switched to while the background
    // /accounts refresh was in flight, otherwise default to the first saved tab.
    const userChanged =
      selected.value !== "" && selected.value !== selectionBeforeFetch;
    const target = userChanged
      ? selected.value
      : explicitPreferred
        ? preferred
        : selected.value;
    const nextSelected = resolveSelection(
      accounts.data,
      target,
      Boolean(archiveOrigin.value) || (explicitPreferred && preferred !== ""),
    );
    const selectionChanged = selected.value !== nextSelected;
    selected.value = nextSelected;
    await nextTick();
    if (generation !== accountRequest) return;
    if (!appMode || selectionChanged) {
      document
        .getElementById(`account-tab-${selected.value}`)
        ?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    }
    if (
      generation === accountRequest &&
      importedAccount.value === selected.value &&
      records.value
    ) {
      records.value.open();
      importedAccount.value = "";
    }
  }
}
function loadInstruments() {
  instruments.clear();
  void instruments.load(async (signal) => {
    const result = await all<Instrument>("/instruments", signal);
    if (
      result.some(
        (i) =>
          !i ||
          !opaqueID(i.id) ||
          typeof i.name !== "string" ||
          typeof i.market !== "string" ||
          typeof i.code !== "string" ||
          !["CNY", "HKD", "USD"].includes(i.currency),
      ) ||
      new Set(result.map((i) => i.id)).size !== result.length
    )
      throw new LedgerError("invalid_response");
    return result;
  });
}
function onHoldingsReady(id: string) {
  if (appTab.value === "holdings") readyAccount.value = id;
}
function onDataChanged() {
  workspace.invalidateWrites();
  refreshKey.value++;
}
function refresh() {
  if (navigationLocked.value) return;
  refreshKey.value++;
  if (manage.value) void loadAccounts(selected.value);
}
function selectAccount(id: string) {
  if (navigationLocked.value) return;
  if (selected.value !== id) {
    notice.value = "";
    error.value = "";
  }
  selected.value = id;
}
function selectWorkspace(view: "accounts" | "portfolios") {
  if (navigationLocked.value) return;
  workspaceView.value = view;
  if (view === "portfolios") portfoliosOpened.value = true;
  manage.value = false;
}
function tabIndexAt(clientX: number) {
  const element = tablist.value;
  if (!element) return -1;
  let target = -1;
  let closest = Infinity;
  element
    .querySelectorAll<HTMLElement>("[data-account-id]")
    .forEach((node, index) => {
      const rect = node.getBoundingClientRect();
      const distance = Math.abs(rect.left + rect.width / 2 - clientX);
      if (distance < closest) {
        closest = distance;
        target = index;
      }
    });
  return target;
}
function endTabDrag(event: PointerEvent) {
  if (!tabDrag || event.pointerId !== tabDrag.pointerId) return;
  const moved = tabDrag.moved;
  window.removeEventListener("pointermove", moveTabDrag);
  window.removeEventListener("pointerup", endTabDrag);
  window.removeEventListener("pointercancel", endTabDrag);
  tabDrag = null;
  draggingId.value = "";
  document.documentElement.classList.remove("lp-tab-grabbing");
  if (moved) {
    saveTabOrder(orderedAccounts.value.map((a) => a.id));
    window.setTimeout(() => {
      suppressTabClick = false;
    }, 0);
  }
}
function moveTabDrag(event: PointerEvent) {
  if (!tabDrag || event.pointerId !== tabDrag.pointerId) return;
  if (!tabDrag.moved) {
    if (Math.abs(event.clientX - tabDrag.startX) < 6) return;
    tabDrag.moved = true;
    suppressTabClick = true;
    draggingId.value = tabDrag.id;
    document.documentElement.classList.add("lp-tab-grabbing");
  }
  const ids = orderedAccounts.value.map((a) => a.id);
  const from = ids.indexOf(tabDrag.id);
  const to = tabIndexAt(event.clientX);
  if (from < 0 || to < 0 || to === from) return;
  const next = ids.slice();
  next.splice(from, 1);
  next.splice(to, 0, tabDrag.id);
  tabOrder.value = next;
}
function startTabDrag(event: PointerEvent, id: string) {
  if (
    navigationLocked.value ||
    event.pointerType !== "mouse" ||
    event.button !== 0
  )
    return;
  tabDrag = {
    id,
    pointerId: event.pointerId,
    startX: event.clientX,
    moved: false,
  };
  window.addEventListener("pointermove", moveTabDrag);
  window.addEventListener("pointerup", endTabDrag);
  window.addEventListener("pointercancel", endTabDrag);
}
function selectAccountTab(id: string) {
  if (suppressTabClick) return;
  archiveOrigin.value = "";
  selectAccount(id);
}
function viewPortfolioAccount(event: { id: string; portfolio: string }) {
  if (navigationLocked.value) return;
  const target = accounts.data?.find((a) => a.id === event.id);
  returnPortfolio.value = event.portfolio;
  archiveOrigin.value = target?.archived ? "portfolios" : "";
  if (appMode) {
    selectAccount(event.id);
    appTab.value = "holdings";
    if (!releaseDrillBack) {
      releaseDrillBack = pushBackHandler(() => {
        releaseDrillBack = null;
        const wasArchived = viewingArchived.value;
        returnPortfolio.value = "";
        archiveOrigin.value = "";
        if (wasArchived) selected.value = activeAccounts.value[0]?.id ?? "";
        portfoliosOpened.value = true;
        appTab.value = "portfolios";
      });
    }
    return;
  }
  selectAccount(event.id);
  selectWorkspace("accounts");
}
async function locatePortfolioRecord(event: {
  id: string;
  date: string;
  accountId: string;
  portfolio: string;
}) {
  viewPortfolioAccount({ id: event.accountId, portfolio: event.portfolio });
  await locate(event);
}
function accountKey(event: KeyboardEvent) {
  if (
    navigationLocked.value ||
    modal.value ||
    !["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)
  )
    return;
  const tabs = Array.from(
    (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>(
      '[role="tab"]:not(:disabled)',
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
function openRecord(mode: "create" | "edit" | "detail", id = "") {
  if (navigationLocked.value || !account.value) return;
  error.value = "";
  recordId.value = id;
  modal.value = mode;
}
function openAccount() {
  if (locked.value) return;
  error.value = "";
  if (!instruments.data && !instruments.loading) loadInstruments();
  modal.value = "account";
}
function manageAccount(tab = "info") {
  if (navigationLocked.value) return;
  workspaceView.value = "accounts";
  managementTab.value = tab;
  manage.value = true;
  if (!instruments.data && !instruments.loading) loadInstruments();
}
async function imported(result: ImportReport) {
  managementTab.value = "info";
  manage.value = false;
  importReport.value = result;
  notice.value = importResultText(result);
  workspace.invalidateWrites();
  refreshKey.value++;
  importedAccount.value = result.accountID;
  await loadAccounts(result.accountID);
}
function created(id: string) {
  managementTab.value = "info";
  manage.value = false;
  workspace.invalidateWrites();
  void loadAccounts(id);
}
async function accountUpdated() {
  workspace.invalidateWrites();
  refreshKey.value++;
  await loadAccounts("");
}
async function onProfileArchivedChanged(event: {
  id: string;
  archived: boolean;
}) {
  workspace.invalidateWrites();
  refreshKey.value++;
  if (event.archived && selected.value === event.id) {
    archiveOrigin.value = "";
    returnPortfolio.value = "";
    await loadAccounts("");
  } else {
    await loadAccounts(event.archived ? "" : event.id);
  }
}
function openArchivedFromProfile(id: string) {
  if (navigationLocked.value) return;
  clearDrillBack();
  archiveOrigin.value = "profile";
  selectAccount(id);
  appTab.value = "holdings";
  scrollPageTop();
  releaseDrillBack = pushBackHandler(() => {
    releaseDrillBack = null;
    archiveOrigin.value = "";
    selected.value = activeAccounts.value[0]?.id ?? "";
    appTab.value = "profile";
  });
}
function exitArchivedView() {
  if (navigationLocked.value) return;
  const origin = archiveOrigin.value;
  clearDrillBack();
  archiveOrigin.value = "";
  selected.value = activeAccounts.value[0]?.id ?? "";
  if (appMode) {
    if (origin === "portfolios") {
      portfoliosOpened.value = true;
      selectAppTab("portfolios");
    } else {
      selectAppTab("profile");
    }
  }
}
async function restoreCurrentArchived() {
  const current = account.value;
  if (!current || !current.archived || restoringArchived.value) return;
  restoringArchived.value = true;
  error.value = "";
  try {
    await setAccountArchived(current, false);
    clearDrillBack();
    archiveOrigin.value = "";
    workspace.invalidateWrites();
    refreshKey.value++;
    await loadAccounts(current.id);
    notice.value = `已恢复「${current.name}」到活跃账户。`;
  } catch (e) {
    error.value = failure(e);
  } finally {
    restoringArchived.value = false;
  }
}
async function viewManagedAccount(id: string) {
  manage.value = false;
  await nextTick();
  if (navigationLocked.value) return;
  workspaceView.value = "accounts";
  archiveOrigin.value = accounts.data?.find((a) => a.id === id)?.archived
    ? "profile"
    : "";
  selectAccount(id);
}
function deleted() {
  managementTab.value = "info";
  importedAccount.value = "";
  workspace.invalidateWrites();
  refreshKey.value++;
  void loadAccounts(selected.value);
}
function clearTabBack() {
  if (releaseTabBack) {
    releaseTabBack();
    releaseTabBack = null;
  }
}
function clearDrillBack() {
  returnPortfolio.value = "";
  if (releaseDrillBack) {
    releaseDrillBack();
    releaseDrillBack = null;
  }
}
function backToPortfolio() {
  if (navigationLocked.value) return;
  const wasArchived = viewingArchived.value;
  clearDrillBack();
  archiveOrigin.value = "";
  if (wasArchived) selected.value = activeAccounts.value[0]?.id ?? "";
  portfoliosOpened.value = true;
  selectAppTab("portfolios");
}
function selectAppAccount(id: string) {
  if (navigationLocked.value) return;
  if (returnPortfolio.value || archiveOrigin.value) {
    clearDrillBack();
    archiveOrigin.value = "";
    if (appTab.value === "holdings") clearTabBack();
  }
  selectAccount(id);
  void nextTick(() => {
    mobileAccountStrip.value
      ?.querySelector<HTMLElement>(`[data-account-id="${CSS.escape(id)}"]`)
      ?.scrollIntoView?.({
        behavior: "smooth",
        block: "nearest",
        inline: "center",
      });
    if (appMode && appTab.value === "records") {
      records.value?.open();
    }
  });
}
function scrollPageTop() {
  if (window.scrollY > 0) {
    window.scrollTo({ top: 0, behavior: "instant" });
  }
}
function stepAppAccount(delta: -1 | 1) {
  const list = activeAccounts.value;
  if (appTab.value === "profile") {
    if (delta === -1) {
      const last = list[list.length - 1];
      if (last) selectAppAccount(last.id);
      selectAppTab("records");
      scrollPageTop();
    }
    return;
  }
  const idx = activeAccountIndex.value;
  const target = idx >= 0 ? list[idx + delta] : undefined;
  if (target) {
    selectAppAccount(target.id);
    return;
  }
  const nextTab = APP_TABS[activeTabIndex.value + delta];
  if (!nextTab) return;
  if (nextTab === "portfolios") {
    selectAppTab("portfolios");
    scrollPageTop();
    void nextTick(() => portfoliosRef.value?.enterFromRight());
    return;
  }
  if (nextTab === "profile") {
    selectAppTab("profile");
    scrollPageTop();
    return;
  }
  const edgeAccount = delta === 1 ? list[0] : list[list.length - 1];
  if (edgeAccount) selectAppAccount(edgeAccount.id);
  selectAppTab(nextTab);
  scrollPageTop();
}
function enterHoldingsFromPortfolios() {
  const first = activeAccounts.value[0];
  if (first) selectAppAccount(first.id);
  selectAppTab("holdings");
  scrollPageTop();
  accountSwipe.playSlide("left");
}
const accountSwipe = useAccountSwipe({
  canSwipe: () =>
    appMode &&
    appTab.value !== "portfolios" &&
    !viewingArchived.value &&
    !navigationLocked.value &&
    workspace.dialogs.value === 0,
  hasPrev: () =>
    appTab.value === "profile"
      ? true
      : activeAccountIndex.value > 0 || activeTabIndex.value > 0,
  hasNext: () =>
    appTab.value === "profile"
      ? false
      : (activeAccountIndex.value >= 0 &&
          activeAccountIndex.value < activeAccounts.value.length - 1) ||
        activeTabIndex.value < APP_TABS.length - 1,
  onStep: stepAppAccount,
});
function handleAppRefresh() {
  if (navigationLocked.value) return;
  // Another device may have imported, archived or renamed an account.
  void loadAccounts(selected.value);
  if (appTab.value === "holdings" && holdingsRef.value) {
    holdingsRef.value.refreshPrices();
  } else {
    refresh();
  }
}
const pullToRefresh = usePullToRefresh({
  canPull: () =>
    appMode &&
    appTab.value !== "profile" &&
    !navigationLocked.value &&
    !accountSwipe.swiping.value &&
    workspace.dialogs.value === 0,
  onRefresh: handleAppRefresh,
});
function selectAppTab(tab: AppTab) {
  if (navigationLocked.value) return;
  if (tab === "portfolios") {
    portfoliosOpened.value = true;
    clearDrillBack();
    if (viewingArchived.value) {
      archiveOrigin.value = "";
      selected.value = activeAccounts.value[0]?.id ?? "";
    }
  } else if (tab === "returns") {
    returnsOpened.value = true;
  } else if (tab === "records") {
    recordsOpened.value = true;
  } else if (tab === "profile") {
    clearDrillBack();
    if (viewingArchived.value) {
      archiveOrigin.value = "";
      selected.value = activeAccounts.value[0]?.id ?? "";
    }
  } else if (tab === "holdings" && !viewingArchived.value) {
    clearDrillBack();
  }
  appTab.value = tab;
  if (tab === "records") {
    void nextTick(() => records.value?.open());
  }
  if (appMode) {
    if (tab === "holdings" && !viewingArchived.value) {
      clearTabBack();
    } else if (tab !== "holdings" && !releaseTabBack) {
      releaseTabBack = pushBackHandler(() => {
        releaseTabBack = null;
        const wasArchived = viewingArchived.value;
        clearDrillBack();
        archiveOrigin.value = "";
        if (wasArchived) selected.value = activeAccounts.value[0]?.id ?? "";
        appTab.value = "holdings";
      });
    }
  }
}
function jumpToAccountFromProfile(id: string) {
  selectAppAccount(id);
  selectAppTab("holdings");
}
async function locate(event: { id: string; date: string; accountId: string }) {
  if (locked.value) return;
  if (appMode) {
    recordsOpened.value = true;
    appTab.value = "records";
  }
  await nextTick();
  void records.value?.locate(event);
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (locked.value) {
    event.preventDefault();
    event.returnValue = "";
  }
}
function guardLink(event: MouseEvent) {
  if (
    navigationLocked.value &&
    event.target instanceof Element &&
    event.target.closest("a[href]")
  )
    event.preventDefault();
}
function resumeLedger() {
  if (
    !appMode ||
    document.visibilityState !== "visible" ||
    navigationLocked.value ||
    document.querySelector("dialog[open]")
  )
    return;
  refresh();
  void loadAccounts(selected.value);
}
function restoreLedger(event: PageTransitionEvent) {
  if (event.persisted) resumeLedger();
}
onMounted(() => {
  if (appMode) {
    document.addEventListener("visibilitychange", resumeLedger);
    window.addEventListener("pageshow", restoreLedger);
  }
  void loadAccounts();
  if (!appMode) loadInstruments();
  window.addEventListener("beforeunload", beforeUnload);
  document.addEventListener("click", guardLink, true);
  document.addEventListener("auxclick", guardLink, true);
});
onBeforeUnmount(() => {
  document.removeEventListener("visibilitychange", resumeLedger);
  window.removeEventListener("pageshow", restoreLedger);
  accountSwipe.cleanup();
  pullToRefresh.cleanup();
  releaseDrillBack = null;
  releaseTabBack = null;
  workspace.accountCache.clear();
  workspace.benchmarkCache.clear();
  clearTimeout(noticeTimer);
  window.removeEventListener("beforeunload", beforeUnload);
  document.removeEventListener("click", guardLink, true);
  document.removeEventListener("auxclick", guardLink, true);
  window.removeEventListener("pointermove", moveTabDrag);
  window.removeEventListener("pointerup", endTabDrag);
  window.removeEventListener("pointercancel", endTabDrag);
  document.documentElement.classList.remove("lp-tab-grabbing");
});
</script>

<template>
  <div
    class="ledger-page"
    :class="{ 'm-app-shell': appMode }"
    @touchstart.passive="pullToRefresh.onTouchStart"
    @touchmove.passive="pullToRefresh.onTouchMove"
    @touchend="pullToRefresh.onTouchEnd"
    @touchcancel="pullToRefresh.onTouchCancel"
  >
    <template v-if="appMode">
      <div class="m-ambient-bg" aria-hidden="true" />
      <div
        v-if="pullToRefresh.pullY.value > 0 || pullToRefresh.refreshing.value"
        class="m-ptr-indicator"
        :style="{
          transform: `translate(-50%, ${Math.max(8, pullToRefresh.pullY.value - 24)}px)`,
          opacity: pullToRefresh.refreshing.value
            ? 1
            : Math.min(1, pullToRefresh.pullY.value / 44),
        }"
        role="status"
        aria-live="polite"
      >
        <span
          class="m-ptr-spinner"
          :class="{ 'is-spinning': pullToRefresh.refreshing.value }"
          aria-hidden="true"
        />
        <span>{{
          pullToRefresh.refreshing.value
            ? "正在刷新…"
            : pullToRefresh.pullY.value >= pullToRefresh.threshold
              ? "松手刷新"
              : "下拉刷新"
        }}</span>
      </div>
      <header
        v-if="
          appTab !== 'profile' &&
          appTab !== 'portfolios' &&
          viewingArchived &&
          account
        "
        class="m-topbar m-topbar-archived"
        data-test="app-archived-topbar"
      >
        <button
          type="button"
          class="m-archived-back-btn"
          :disabled="navigationLocked"
          @click="exitArchivedView"
        >
          ‹ {{ archiveOrigin === "portfolios" ? "返回组合" : "返回" }}
        </button>
        <div class="m-archived-title-group">
          <strong class="m-archived-title">{{ account.name }}</strong>
          <span class="m-archived-badge">已归档</span>
        </div>
        <button
          v-if="archiveOrigin !== 'portfolios'"
          type="button"
          class="m-archived-restore-btn"
          :disabled="navigationLocked || restoringArchived"
          @click="restoreCurrentArchived"
        >
          {{ restoringArchived ? "恢复中…" : "恢复" }}
        </button>
        <span v-else aria-hidden="true" />
      </header>
      <header
        v-else-if="appTab !== 'profile' && appTab !== 'portfolios'"
        class="m-topbar"
      >
        <div
          v-if="activeAccounts.length"
          ref="mobileAccountStrip"
          class="m-account-strip m-account-strip-full"
          role="tablist"
          aria-label="切换账户"
          data-test="app-account-strip"
        >
          <button
            v-for="a in activeAccounts"
            :key="a.id"
            type="button"
            role="tab"
            class="m-account-chip"
            :data-account-id="a.id"
            :aria-selected="selected === a.id"
            :disabled="navigationLocked"
            @click="selectAppAccount(a.id)"
          >
            <span class="m-account-chip-name">{{ a.name }}</span>
          </button>
        </div>
        <span v-else class="m-brand-fallback">投资账本</span>
      </header>
      <header
        v-else-if="appTab === 'profile'"
        class="m-topbar m-topbar-profile"
      >
        <h1 class="m-profile-title">我的</h1>
      </header>
    </template>
    <template v-else>
      <div class="lp-banner">
        <strong>个人投资账本</strong><span>当前登录账户的投资记录</span>
      </div>
      <ModuleHeader current="ledger" :locked="navigationLocked" />
    </template>
    <main class="workspace-frame lp-main" :class="{ 'm-main': appMode }">
      <div v-if="!appMode" class="lp-account-heading">
        <h1>投资账本</h1>
        <div class="lp-actions">
          <button
            class="lp-text-button"
            :disabled="navigationLocked"
            @click="manageAccount()"
          >
            管理账户
          </button>
        </div>
      </div>
      <div
        v-if="!appMode"
        class="lp-segment lp-workspace-switch"
        aria-label="账本导航"
      >
        <button
          :aria-pressed="workspaceView === 'accounts'"
          :disabled="navigationLocked"
          @click="selectWorkspace('accounts')"
        >
          单账户
        </button>
        <button
          :aria-pressed="workspaceView === 'portfolios'"
          :disabled="navigationLocked"
          @click="selectWorkspace('portfolios')"
        >
          账户组合
        </button>
      </div>
      <p v-if="!appMode && returnPortfolio && workspaceView === 'accounts'">
        <button
          class="lp-text-button"
          :disabled="navigationLocked"
          @click="selectWorkspace('portfolios')"
        >
          返回「{{ returnPortfolio }}」组合
        </button>
      </p>
      <div
        v-if="!appMode && workspaceView === 'accounts' && activeAccounts.length"
        ref="tablist"
        class="lp-account-tabs lp-reorderable"
        role="tablist"
        aria-label="选择账户"
        @keydown="accountKey"
      >
        <button
          v-for="a in activeAccounts"
          :id="`account-tab-${a.id}`"
          :key="a.id"
          role="tab"
          :data-account-id="a.id"
          :aria-selected="selected === a.id"
          :aria-controls="`account-panel-${a.id}`"
          :tabindex="selected === a.id ? 0 : -1"
          :disabled="navigationLocked"
          :title="a.name"
          draggable="false"
          :class="{ 'lp-tab-dragging': draggingId === a.id }"
          @pointerdown="startTabDrag($event, a.id)"
          @click="selectAccountTab(a.id)"
        >
          {{ a.name }}
        </button>
      </div>
      <div
        v-if="
          !appMode && workspaceView === 'accounts' && viewingArchived && account
        "
        class="lp-reference lp-archived-banner"
        role="status"
      >
        <span
          >当前正在查看已归档账户「<strong>{{ account.name }}</strong
          >」（已从单账户页签隐藏，仍正常计入组合收益）。</span
        >
        <div class="lp-actions">
          <button
            type="button"
            class="lp-text-button"
            :disabled="navigationLocked || restoringArchived"
            @click="restoreCurrentArchived"
          >
            {{ restoringArchived ? "恢复中…" : "恢复到首页" }}
          </button>
          <button
            v-if="activeAccounts.length"
            type="button"
            class="lp-text-button"
            :disabled="navigationLocked"
            @click="exitArchivedView"
          >
            返回活跃账户
          </button>
        </div>
      </div>
      <p v-if="notice" class="lp-notice" role="status">{{ notice }}</p>
      <p
        v-if="error && workspace.dialogs.value === 0"
        class="lp-error"
        role="alert"
      >
        {{ errorText(error) }}
      </p>
      <div
        v-if="
          pending &&
          workspace.dialogs.value === 0 &&
          (!busy || pending.uncertain)
        "
        class="lp-reference"
        role="status"
      >
        <strong>{{ busy ? `正在确认${label}` : `${label}结果待确认` }}</strong>
        <p>原始内容和账户已锁定，请保留此页，不要刷新或重复录入。</p>
        <button :disabled="busy" @click="retry">按原请求重试确认</button>
      </div>
      <p
        v-if="accounts.loading && !accounts.data"
        class="lp-empty"
        role="status"
      >
        正在读取账户…
      </p>
      <div v-else-if="accounts.error && !accounts.data" class="lp-empty">
        <p class="lp-error" role="alert">{{ errorText(accounts.error) }}</p>
        <button :disabled="locked" @click="loadAccounts()">重新读取账户</button>
      </div>
      <div
        v-else-if="
          workspaceView === 'accounts' &&
          (account || (appMode && accounts.data?.length))
        "
        :id="account ? `account-panel-${account.id}` : 'account-panel-archived'"
        role="tabpanel"
        :aria-labelledby="account ? `account-tab-${account.id}` : undefined"
        :class="{
          'lp-app-body': appMode,
          'm-swipe-stage': appMode,
          'is-swiping': appMode && accountSwipe.swiping.value,
          'is-slide-left':
            appMode && accountSwipe.slideDirection.value === 'left',
          'is-slide-right':
            appMode && accountSwipe.slideDirection.value === 'right',
        }"
        :style="
          appMode && accountSwipe.dragX.value !== 0
            ? { transform: `translate3d(${accountSwipe.dragX.value}px, 0, 0)` }
            : undefined
        "
        @touchstart.passive="accountSwipe.onTouchStart"
        @touchmove="accountSwipe.onTouchMove"
        @touchend="accountSwipe.onTouchEnd"
        @touchcancel="accountSwipe.onTouchCancel"
      >
        <div
          v-if="
            appMode &&
            returnPortfolio &&
            !viewingArchived &&
            appTab !== 'portfolios' &&
            appTab !== 'profile'
          "
          class="m-return-bar"
        >
          <button
            type="button"
            class="m-return-pill"
            :disabled="navigationLocked"
            @click="backToPortfolio"
          >
            ‹ 返回「{{ returnPortfolio }}」
          </button>
        </div>
        <div
          v-if="
            appMode &&
            !viewingArchived &&
            activeAccounts.length > 1 &&
            appTab !== 'profile' &&
            appTab !== 'portfolios'
          "
          class="m-swipe-dots"
          aria-label="左右滑动切换账户"
          data-test="app-account-dots"
        >
          <button
            v-for="a in activeAccounts"
            :key="a.id"
            type="button"
            class="m-swipe-dot"
            :class="{ 'is-active': selected === a.id }"
            :aria-label="`切换到${a.name}`"
            :aria-current="selected === a.id ? 'true' : undefined"
            @click="selectAppAccount(a.id)"
          />
        </div>
        <div v-if="!appMode && account" class="lp-account-toolbar">
          <h2>
            {{ account.name
            }}<span v-if="account.archived" class="lp-archived-badge"
              >已归档</span
            >
          </h2>
          <button
            class="lp-primary"
            data-ledger-focus
            :disabled="navigationLocked"
            @click="openRecord('create')"
          >
            ＋ 记一笔
          </button>
        </div>
        <template v-if="appMode">
          <div v-show="appTab === 'portfolios'" class="m-tab-pane">
            <LedgerPortfolios
              v-if="portfoliosOpened && accounts.data"
              ref="portfoliosRef"
              :accounts="accounts.data"
              :refresh-key="refreshKey"
              @account="viewPortfolioAccount"
              @locate="locatePortfolioRecord"
              @edge-next="enterHoldingsFromPortfolios"
            />
          </div>
          <div v-show="appTab === 'holdings'" class="m-tab-pane">
            <LedgerHoldings
              v-if="account"
              ref="holdingsRef"
              :key="account.id"
              :account="account"
              :accounts="accounts.data ?? []"
              :instruments="instruments.data ?? []"
              :instruments-error="instruments.error"
              :instruments-loading="instruments.loading"
              :refresh-key="refreshKey"
              @locked="workspace.externalLock.value = $event"
              @create="openAccount"
              @instruments="loadInstruments"
              @ready="onHoldingsReady"
              @changed="onDataChanged"
            />
            <div v-else class="m-empty-card m-all-archived-card">
              <strong class="m-empty-title">全部账户已归档</strong>
              <p>
                已归档账户的数据仍会正常计入所属组合收益，你可以在「我的」中随时查看或恢复。
              </p>
              <button
                type="button"
                class="m-btn-solid"
                @click="selectAppTab('profile')"
              >
                前往「我的」查看归档
              </button>
            </div>
          </div>
          <div v-show="appTab === 'returns'" class="m-tab-pane">
            <LedgerOverview
              v-if="returnsOpened && account"
              :key="account.id"
              :account="account"
              :refresh-key="refreshKey"
              @locate="locate"
              @ready="readyAccount = $event"
              @loading="readyAccount = ''"
            />
            <div v-else-if="!account" class="m-empty-card m-all-archived-card">
              <strong class="m-empty-title">全部账户已归档</strong>
              <p>前往「我的」查看已归档账户的历史收益或恢复至首页。</p>
              <button
                type="button"
                class="m-btn-solid"
                @click="selectAppTab('profile')"
              >
                查看已归档账户
              </button>
            </div>
          </div>
          <div v-show="appTab === 'records'" class="m-tab-pane">
            <AccountRecords
              v-if="recordsOpened && account"
              :key="account.id"
              ref="records"
              :account="account"
              :refresh-key="refreshKey"
              @create="openRecord('create')"
              @edit="openRecord('edit', $event)"
              @detail="openRecord('detail', $event)"
            />
            <div v-else-if="!account" class="m-empty-card m-all-archived-card">
              <strong class="m-empty-title">全部账户已归档</strong>
              <p>前往「我的」查看已归档账户的资金记录或恢复至首页。</p>
              <button
                type="button"
                class="m-btn-solid"
                @click="selectAppTab('profile')"
              >
                查看已归档账户
              </button>
            </div>
          </div>
          <div v-show="appTab === 'profile'" class="m-tab-pane">
            <MobileProfileView
              :accounts="orderedAccounts"
              :selected-id="selected"
              @select-account="jumpToAccountFromProfile"
              @open-archived="openArchivedFromProfile"
              @archived-changed="onProfileArchivedChanged"
            />
          </div>
        </template>
        <template v-else-if="account">
          <LedgerOverview
            :key="account.id"
            :account="account"
            :refresh-key="refreshKey"
            @locate="locate"
            @ready="readyAccount = $event"
            @loading="readyAccount = ''"
          />
          <LedgerHoldings
            ref="holdingsRef"
            :key="account.id"
            :account="account"
            :accounts="accounts.data ?? []"
            :instruments="instruments.data ?? []"
            :instruments-error="instruments.error"
            :instruments-loading="instruments.loading"
            :refresh-key="refreshKey"
            @locked="workspace.externalLock.value = $event"
            @create="openAccount"
            @instruments="loadInstruments"
            @changed="onDataChanged"
          />
          <AccountRecords
            :key="account.id"
            ref="records"
            :account="account"
            :refresh-key="refreshKey"
            @create="openRecord('create')"
            @edit="openRecord('edit', $event)"
            @detail="openRecord('detail', $event)"
          />
        </template>
      </div>
      <section
        v-else-if="workspaceView === 'accounts' && archivedAccounts.length"
        class="lp-income lp-empty"
      >
        <h2>全部账户已归档</h2>
        <p>
          共有
          {{ archivedAccounts.length }}
          个已归档账户，其数据仍会正常计入所属组合收益。
        </p>
        <div class="lp-actions lp-empty-actions">
          <button class="lp-primary" @click="manageAccount()">
            管理已归档账户
          </button>
          <button @click="selectWorkspace('portfolios')">查看账户组合</button>
        </div>
      </section>
      <section
        v-else-if="workspaceView === 'accounts'"
        class="lp-income lp-empty"
      >
        <h2>从第一份账户开始</h2>
        <p>记录转入、转出和总资产，留下一条清楚的投资轨迹。</p>
        <div class="lp-actions lp-empty-actions">
          <button class="lp-primary" @click="openAccount">新建账户</button
          ><button @click="manageAccount('import')">导入 Excel 账本</button>
        </div>
      </section>
      <LedgerPortfolios
        v-if="!appMode && portfoliosOpened && accounts.data"
        v-show="workspaceView === 'portfolios'"
        :accounts="accounts.data"
        :refresh-key="refreshKey"
        @account="viewPortfolioAccount"
        @locate="locatePortfolioRecord"
      />
      <template v-for="a in accounts.data" :key="a.id"
        ><div
          v-if="workspaceView === 'accounts' && a.id !== selected"
          :id="`account-panel-${a.id}`"
          role="tabpanel"
          :aria-labelledby="`account-tab-${a.id}`"
          hidden
      /></template>
      <footer v-if="!appMode" class="lp-page-footer">
        <span>观价 · 投资账本</span>
        <div class="lp-actions">
          <span>金额按账户币种记录</span
          ><button
            class="lp-text-button"
            :disabled="navigationLocked"
            @click="refresh"
          >
            刷新当前数据
          </button>
        </div>
      </footer>
    </main>
    <nav
      v-if="appMode && accounts.data?.length"
      class="m-tabbar"
      aria-label="主导航"
      data-test="app-tabbar"
    >
      <button
        type="button"
        class="m-tab-btn"
        :class="{ 'is-active': appTab === 'portfolios' }"
        :aria-current="appTab === 'portfolios' ? 'page' : undefined"
        :disabled="navigationLocked"
        @click="selectAppTab('portfolios')"
      >
        <svg
          viewBox="0 0 24 24"
          width="20"
          height="20"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M12 3L3 7.5 12 12l9-4.5L12 3z"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linejoin="round"
          />
          <path
            d="M3 12.2l9 4.5 9-4.5M3 16.5l9 4.5 9-4.5"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
        <span>组合</span>
      </button>
      <button
        type="button"
        class="m-tab-btn"
        :class="{ 'is-active': appTab === 'holdings' }"
        :aria-current="appTab === 'holdings' ? 'page' : undefined"
        :disabled="navigationLocked"
        @click="selectAppTab('holdings')"
      >
        <svg
          viewBox="0 0 24 24"
          width="21"
          height="21"
          fill="none"
          aria-hidden="true"
        >
          <rect
            x="3"
            y="4"
            width="18"
            height="16"
            rx="3"
            stroke="currentColor"
            stroke-width="1.8"
          />
          <path
            d="M3 10h18M9 15h6"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
          />
        </svg>
        <span>持仓</span>
      </button>
      <button
        type="button"
        class="m-tab-btn"
        :class="{ 'is-active': appTab === 'returns' }"
        :aria-current="appTab === 'returns' ? 'page' : undefined"
        :disabled="navigationLocked"
        @click="selectAppTab('returns')"
      >
        <svg
          viewBox="0 0 24 24"
          width="21"
          height="21"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M4 17l5-5 4 3 7-8"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
          <path
            d="M16 7h4v4"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
        <span>收益</span>
      </button>
      <button
        type="button"
        class="m-tab-btn"
        :class="{ 'is-active': appTab === 'records' }"
        :aria-current="appTab === 'records' ? 'page' : undefined"
        :disabled="navigationLocked"
        @click="selectAppTab('records')"
      >
        <svg
          viewBox="0 0 24 24"
          width="20"
          height="20"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M8 6h12M8 12h12M8 18h8M4 6h.01M4 12h.01M4 18h.01"
            stroke="currentColor"
            stroke-width="1.9"
            stroke-linecap="round"
          />
        </svg>
        <span>记录</span>
      </button>
      <button
        type="button"
        class="m-tab-btn"
        :class="{ 'is-active': appTab === 'profile' }"
        :aria-current="appTab === 'profile' ? 'page' : undefined"
        :disabled="navigationLocked"
        @click="selectAppTab('profile')"
      >
        <svg
          viewBox="0 0 24 24"
          width="20"
          height="20"
          fill="none"
          aria-hidden="true"
        >
          <circle
            cx="12"
            cy="8.5"
            r="3.5"
            stroke="currentColor"
            stroke-width="1.8"
          />
          <path
            d="M5 19.5c1.2-3.2 3.8-4.8 7-4.8s5.8 1.6 7 4.8"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
          />
        </svg>
        <span>我的</span>
      </button>
    </nav>
    <LedgerRecordDialog
      v-if="
        account &&
        (modal === 'create' || modal === 'edit' || modal === 'detail')
      "
      :account="account"
      :record-id="recordId || undefined"
      :initial-mode="modal"
      @close="modal = ''"
    />
    <LedgerAccountDialog
      v-if="modal === 'account'"
      :instruments="instruments.data ?? []"
      @close="modal = ''"
      @created="created"
    />
    <ImportDiffDialog
      v-if="importReport"
      :report="importReport"
      @close="importReport = undefined"
    />
    <LedgerDialog
      v-if="manage"
      title="管理账户"
      class="lp-account-manager-dialog"
      @close="manage = false"
    >
      <div class="lp-dialog-body">
        <LedgerManagement
          :accounts="orderedAccounts"
          :instruments="instruments.data ?? []"
          :instruments-error="instruments.error"
          :instruments-loading="instruments.loading"
          :initial-tab="managementTab"
          :refresh-key="refreshKey"
          @locked="workspace.externalLock.value = $event"
          @create="openAccount"
          @imported="imported"
          @instruments="loadInstruments"
          @changed="onDataChanged"
          @deleted="deleted"
          @updated="accountUpdated"
          @view-account="viewManagedAccount"
        />
      </div>
    </LedgerDialog>
  </div>
</template>
