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
import MobileAccountView from "./MobileAccountView.vue";
import MobileAccountSwitcher from "./MobileAccountSwitcher.vue";
import {
  all,
  errorText,
  failure,
  LedgerError,
  query,
  requestConditional,
  setAccountArchived,
  type Account,
  type AccountListSummary,
  type AccountsPage,
  type Instrument,
  type Page,
} from "./ledger";
import { validPortfolio, type Portfolio } from "./ledgerPortfolios";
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
import { privacyHidden, togglePrivacy } from "./appPrivacy";
import { siteUser } from "./siteAccount";
import { pushBackHandler } from "./appHistory";
import { usePullToRefresh } from "./usePullToRefresh";
import {
  loadMobileContext,
  loadPinnedAccounts,
  loadSwitcherMode,
  prioritizePrefetchAccounts,
  saveMobileContext,
  savePinnedAccounts,
  saveSwitcherMode,
  togglePinnedAccount,
  type MobileAppScope,
  type SwitcherGroupMode,
} from "./mobileAccountPrefs";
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
const savedMobileContext = appMode ? loadMobileContext() : null;
const appScope = ref<MobileAppScope>(savedMobileContext?.scope ?? "account");
const portfoliosOpened = ref(appMode && appScope.value === "portfolios");
const returnPortfolio = ref("");
const archiveOrigin = ref<"" | "profile" | "portfolios" | "switcher">("");
const restoringArchived = ref(false);
const accountSummaries = ref<Record<string, AccountListSummary>>({});
const mobilePortfolios = ref<Portfolio[]>([]);
const selectedPortfolioId = ref(savedMobileContext?.portfolioId ?? "");
const currentMobilePortfolio = computed(
  () =>
    mobilePortfolios.value.find((p) => p.id === selectedPortfolioId.value) ??
    mobilePortfolios.value[0],
);
const pinnedAccounts = ref<string[]>(appMode ? loadPinnedAccounts() : []);
const switcherMode = ref<SwitcherGroupMode>(
  appMode ? loadSwitcherMode() : "group",
);
const switcherOpen = ref(false);
const recordsSheetOpen = ref(false);
const profileSheetOpen = ref(false);
const account = computed(() =>
  accounts.data?.find((a) => a.id === selected.value),
);
const viewingArchived = computed(() => Boolean(account.value?.archived));
const manage = ref(false);
const managementTab = ref("info");
const refreshKey = ref(0);
const records = ref<InstanceType<typeof AccountRecords>>();
const mobileRecords = ref<InstanceType<typeof AccountRecords>>();
const holdingsRef = ref<InstanceType<typeof LedgerHoldings>>();
const mobileAccountRef = ref<InstanceType<typeof MobileAccountView>>();
const portfoliosRef = ref<InstanceType<typeof LedgerPortfolios>>();
let releaseScopeBack: (() => void) | null = null;
let releaseDrillBack: (() => void) | null = null;
const avatarInitial = computed(() =>
  (siteUser.value?.username ?? "U").slice(0, 1).toUpperCase(),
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
    accounts: appMode
      ? prioritizePrefetchAccounts(activeAccounts.value, pinnedAccounts.value)
      : activeAccounts.value,
    selected: viewingArchived.value ? "" : selected.value,
    ready: readyAccount.value,
    paused:
      navigationLocked.value ||
      manage.value ||
      viewingArchived.value ||
      workspaceView.value !== "accounts" ||
      (appMode && appScope.value === "portfolios"),
    epoch: workspace.cacheEpoch.value,
    holdingsOnly: false,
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
let mobilePortfolioRequest = 0;
const ACCOUNTS_CACHE_KEY = "list:accounts";
const ACCOUNTS_SUMMARY_CACHE_KEY = "list:accounts-summary-v1";
const PORTFOLIOS_CACHE_KEY = "list:portfolios";
type PersistedAccountsSummary = {
  items: Account[];
  summaries: Record<string, AccountListSummary>;
};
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
function validAccountSummaries(
  raw: unknown,
): raw is Record<string, AccountListSummary> {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return false;
  for (const value of Object.values(raw as Record<string, unknown>)) {
    if (!value || typeof value !== "object") return false;
    const s = value as Record<string, unknown>;
    if (
      typeof s.row_count !== "number" ||
      typeof s.total_in !== "string" ||
      typeof s.total_out !== "string" ||
      typeof s.has_stock_book !== "boolean"
    ) {
      return false;
    }
  }
  return true;
}
function resolveSelection(
  list: Account[],
  target: string,
  allowArchived: boolean,
): string {
  const hit = list.find((a) => a.id === target);
  if (hit && (allowArchived || !hit.archived)) return hit.id;
  if (appMode && pinnedAccounts.value.length) {
    for (const pinnedId of pinnedAccounts.value) {
      const p = list.find((a) => a.id === pinnedId && !a.archived);
      if (p) return p.id;
    }
  }
  return activeAccounts.value[0]?.id ?? "";
}
async function loadMobilePortfolios() {
  if (!appMode) return;
  const gen = ++mobilePortfolioRequest;
  await hydrateLedgerPersist();
  if (gen !== mobilePortfolioRequest) return;
  const cached = peekPersisted<Portfolio[]>(PORTFOLIOS_CACHE_KEY);
  if (
    cached?.value &&
    Array.isArray(cached.value) &&
    cached.value.every((p) => validPortfolio(p))
  ) {
    mobilePortfolios.value = cached.value;
    if (
      !selectedPortfolioId.value ||
      !cached.value.some((p) => p.id === selectedPortfolioId.value)
    ) {
      selectedPortfolioId.value = cached.value[0]?.id ?? "";
    }
  }
  try {
    const first = await requestConditional<Page<Portfolio>>(
      `/portfolios${query({ limit: "100" })}`,
      { etag: cached?.etag || "" },
    );
    if (gen !== mobilePortfolioRequest) return;
    if (first.notModified) return;
    const page = first.data;
    if (!page || !Array.isArray(page.items)) return;
    const items = [...page.items];
    let cursor = page.next_cursor ?? "";
    const seen = new Set<string>([""]);
    while (cursor && !seen.has(cursor) && seen.size < 100) {
      seen.add(cursor);
      const next = await requestConditional<Page<Portfolio>>(
        `/portfolios${query({ limit: "100", cursor })}`,
      );
      if (gen !== mobilePortfolioRequest || next.notModified) return;
      items.push(...next.data.items);
      cursor = next.data.next_cursor ?? "";
    }
    if (items.every((p) => validPortfolio(p))) {
      mobilePortfolios.value = items;
      if (!items.some((p) => p.id === selectedPortfolioId.value)) {
        selectedPortfolioId.value = items[0]?.id ?? "";
      }
      putPersisted(
        PORTFOLIOS_CACHE_KEY,
        items,
        !page.next_cursor ? first.etag : "",
      );
    }
  } catch {
    // Non-blocking in background; Portfolios view surfaces its own errors.
  }
}
async function loadAccounts(preferred = selected.value) {
  const generation = ++accountRequest;
  const initialPreferred =
    preferred === "" && appMode && !accounts.data
      ? (savedMobileContext?.accountId ?? "")
      : preferred;
  const explicitPreferred = preferred !== "";
  if (explicitPreferred) selected.value = preferred;
  await hydrateLedgerPersist();
  if (generation !== accountRequest) return;
  const cachedSummary = appMode
    ? peekPersisted<PersistedAccountsSummary>(ACCOUNTS_SUMMARY_CACHE_KEY)
    : undefined;
  const cachedLegacy = peekPersisted<Account[]>(ACCOUNTS_CACHE_KEY);
  if (
    appMode &&
    cachedSummary?.value &&
    validAccountsList(cachedSummary.value.items) &&
    validAccountSummaries(cachedSummary.value.summaries)
  ) {
    accounts.data = cachedSummary.value.items;
    accountSummaries.value = cachedSummary.value.summaries;
    const target = explicitPreferred
      ? preferred
      : selected.value || initialPreferred;
    selected.value = resolveSelection(
      cachedSummary.value.items,
      target,
      Boolean(archiveOrigin.value) || explicitPreferred,
    );
  } else if (cachedLegacy?.value && validAccountsList(cachedLegacy.value)) {
    accounts.data = cachedLegacy.value;
    const target = explicitPreferred
      ? preferred
      : selected.value || initialPreferred;
    selected.value = resolveSelection(
      cachedLegacy.value,
      target,
      Boolean(archiveOrigin.value) || explicitPreferred,
    );
  } else {
    accounts.clear();
  }
  const selectionBeforeFetch = selected.value;
  await accounts.load(async (signal) => {
    const queryParams: Record<string, string> = appMode
      ? { limit: "100", include_summary: "1" }
      : { limit: "100" };
    const etag = appMode ? cachedSummary?.etag || "" : cachedLegacy?.etag || "";
    const first = await requestConditional<AccountsPage>(
      `/accounts${query(queryParams)}`,
      { signal, etag },
    );
    if (first.notModified) {
      if (appMode && cachedSummary?.value) {
        accountSummaries.value = cachedSummary.value.summaries;
        return cachedSummary.value.items;
      }
      if (!appMode && cachedLegacy?.value) {
        return cachedLegacy.value;
      }
      throw new LedgerError("invalid_response");
    }
    const page = first.data;
    if (
      !page ||
      !Array.isArray(page.items) ||
      page.items.length > 100 ||
      (page.next_cursor !== undefined && typeof page.next_cursor !== "string")
    )
      throw new LedgerError("invalid_response");
    const items = [...page.items];
    const summaries: Record<string, AccountListSummary> =
      appMode && validAccountSummaries(page.summaries)
        ? { ...page.summaries }
        : {};
    let cursor = page.next_cursor ?? "";
    const cursors = new Set<string>([""]);
    while (cursor) {
      if (signal.aborted) throw new LedgerError("request_canceled");
      if (cursors.has(cursor) || cursors.size >= 100)
        throw new Error(
          "记录较多或分页发生变化，无法完整读取。请重新加载，不展示部分合计。",
        );
      cursors.add(cursor);
      const next = await requestConditional<AccountsPage>(
        `/accounts${query({ ...queryParams, cursor })}`,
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
      if (appMode && validAccountSummaries(nextPage.summaries)) {
        Object.assign(summaries, nextPage.summaries);
      }
      cursor = nextPage.next_cursor ?? "";
    }
    if (!validAccountsList(items)) throw new LedgerError("invalid_response");
    if (appMode) {
      accountSummaries.value = summaries;
      putPersisted(
        ACCOUNTS_SUMMARY_CACHE_KEY,
        { items, summaries },
        !page.next_cursor ? first.etag : "",
      );
    }
    putPersisted(
      ACCOUNTS_CACHE_KEY,
      items,
      !appMode && !page.next_cursor ? first.etag : "",
    );
    return items;
  });
  if (generation === accountRequest && accounts.data) {
    const userChanged =
      selected.value !== "" && selected.value !== selectionBeforeFetch;
    const target = userChanged
      ? selected.value
      : explicitPreferred
        ? preferred
        : selected.value || initialPreferred;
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
  if (appScope.value === "account") readyAccount.value = id;
}
function persistMobileContext() {
  if (!appMode || viewingArchived.value) return;
  saveMobileContext({
    scope: appScope.value,
    accountId: selected.value || undefined,
    portfolioId: selectedPortfolioId.value || undefined,
  });
}
watch([appScope, selected, selectedPortfolioId], persistMobileContext);
function onDataChanged() {
  workspace.invalidateWrites();
  refreshKey.value++;
}
function refresh() {
  if (navigationLocked.value) return;
  refreshKey.value++;
  if (manage.value) void loadAccounts(selected.value);
}
function selectAccount(id: string, allowWhileDialogOpen = false) {
  if (allowWhileDialogOpen ? locked.value : navigationLocked.value) return;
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
    appScope.value = "account";
    scrollPageTop();
    if (!releaseDrillBack) {
      releaseDrillBack = pushBackHandler(() => {
        releaseDrillBack = null;
        const wasArchived = viewingArchived.value;
        returnPortfolio.value = "";
        archiveOrigin.value = "";
        if (wasArchived) selected.value = activeAccounts.value[0]?.id ?? "";
        portfoliosOpened.value = true;
        appScope.value = "portfolios";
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
  const blocked =
    appMode && recordsSheetOpen.value ? locked.value : navigationLocked.value;
  if (blocked || !account.value) return;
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
  if (locked.value) return;
  profileSheetOpen.value = false;
  switcherOpen.value = false;
  clearDrillBack();
  archiveOrigin.value = "profile";
  selectAccount(id, true);
  appScope.value = "account";
  scrollPageTop();
  releaseDrillBack = pushBackHandler(() => {
    releaseDrillBack = null;
    archiveOrigin.value = "";
    selected.value = activeAccounts.value[0]?.id ?? "";
    profileSheetOpen.value = true;
  });
}
function openArchivedFromSwitcher(id: string) {
  if (locked.value) return;
  switcherOpen.value = false;
  clearDrillBack();
  archiveOrigin.value = "switcher";
  selectAccount(id, true);
  appScope.value = "account";
  scrollPageTop();
  releaseDrillBack = pushBackHandler(() => {
    releaseDrillBack = null;
    archiveOrigin.value = "";
    selected.value = activeAccounts.value[0]?.id ?? "";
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
      selectAppScope("portfolios");
    } else if (origin === "profile") {
      profileSheetOpen.value = true;
    } else {
      appScope.value = "account";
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
function clearScopeBack() {
  if (releaseScopeBack) {
    releaseScopeBack();
    releaseScopeBack = null;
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
  selectAppScope("portfolios");
}
function selectAppAccount(id: string) {
  if (locked.value) return;
  switcherOpen.value = false;
  profileSheetOpen.value = false;
  if (returnPortfolio.value || archiveOrigin.value) {
    clearDrillBack();
    archiveOrigin.value = "";
  }
  clearScopeBack();
  selectAccount(id, true);
  appScope.value = "account";
  scrollPageTop();
}
function selectAppPortfolio(id: string) {
  if (locked.value) return;
  switcherOpen.value = false;
  selectedPortfolioId.value = id;
  selectAppScope("portfolios", true);
  void nextTick(() => portfoliosRef.value?.selectMobilePortfolio(id));
}
function togglePinAccount(id: string) {
  const next = togglePinnedAccount(pinnedAccounts.value, id);
  pinnedAccounts.value = next;
  savePinnedAccounts(next);
}
function changeSwitcherMode(mode: SwitcherGroupMode) {
  switcherMode.value = mode;
  saveSwitcherMode(mode);
}
function openSwitcher() {
  if (navigationLocked.value) return;
  switcherOpen.value = true;
  if (!mobilePortfolios.value.length) void loadMobilePortfolios();
}
function openRecordsSheet() {
  if (navigationLocked.value || !account.value) return;
  recordsSheetOpen.value = true;
}
function openProfileSheet() {
  if (navigationLocked.value) return;
  profileSheetOpen.value = true;
}
function onPortfoliosLoaded(items: Portfolio[]) {
  mobilePortfolios.value = items;
  if (items.length && !items.some((p) => p.id === selectedPortfolioId.value)) {
    selectedPortfolioId.value = items[0]!.id;
  }
}
function onSelectedPortfolioChange(portfolio: Portfolio | undefined) {
  if (portfolio) selectedPortfolioId.value = portfolio.id;
}
function scrollPageTop() {
  if (window.scrollY > 0) {
    window.scrollTo({ top: 0, behavior: "instant" });
  }
}
function handleAppRefresh() {
  if (navigationLocked.value) return;
  void loadAccounts(selected.value);
  void loadMobilePortfolios();
  if (appScope.value === "account" && mobileAccountRef.value) {
    mobileAccountRef.value.refreshPrices();
  } else {
    refresh();
  }
}
const pullToRefresh = usePullToRefresh({
  canPull: () =>
    appMode && !navigationLocked.value && workspace.dialogs.value === 0,
  onRefresh: handleAppRefresh,
});
function selectAppScope(scope: MobileAppScope, allowWhileDialogOpen = false) {
  if (allowWhileDialogOpen ? locked.value : navigationLocked.value) return;
  if (scope === "portfolios") {
    portfoliosOpened.value = true;
    clearDrillBack();
    if (viewingArchived.value) {
      archiveOrigin.value = "";
      selected.value = activeAccounts.value[0]?.id ?? "";
    }
  } else if (!viewingArchived.value) {
    clearDrillBack();
  }
  appScope.value = scope;
  scrollPageTop();
  if (appMode) {
    if (scope === "account" && !viewingArchived.value) {
      clearScopeBack();
    } else if (scope === "portfolios" && !releaseScopeBack) {
      releaseScopeBack = pushBackHandler(() => {
        releaseScopeBack = null;
        clearDrillBack();
        archiveOrigin.value = "";
        appScope.value = "account";
      });
    }
  }
}
function jumpToAccountFromProfile(id: string) {
  selectAppAccount(id);
}
async function locate(event: { id: string; date: string; accountId: string }) {
  if (locked.value) return;
  if (appMode) {
    recordsSheetOpen.value = true;
    await nextTick();
    void mobileRecords.value?.locate(event);
    return;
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
    void loadMobilePortfolios();
  }
  void loadAccounts();
  if (!appMode) loadInstruments();
  window.addEventListener("beforeunload", beforeUnload);
  document.addEventListener("click", guardLink, true);
  document.addEventListener("auxclick", guardLink, true);
});
onBeforeUnmount(() => {
  accountRequest++;
  document.removeEventListener("visibilitychange", resumeLedger);
  window.removeEventListener("pageshow", restoreLedger);
  pullToRefresh.cleanup();
  releaseDrillBack = null;
  releaseScopeBack = null;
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
        v-if="appScope === 'account' && viewingArchived && account"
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
        <div class="m-archived-right-actions">
          <button
            type="button"
            class="m-topbar-records-btn"
            :disabled="navigationLocked"
            data-test="app-open-records"
            @click="openRecordsSheet"
          >
            记录
          </button>
          <button
            v-if="archiveOrigin !== 'portfolios'"
            type="button"
            class="m-archived-restore-btn"
            :disabled="navigationLocked || restoringArchived"
            @click="restoreCurrentArchived"
          >
            {{ restoringArchived ? "恢复中…" : "恢复" }}
          </button>
        </div>
      </header>
      <header v-else class="m-topbar m-topbar-unified" data-test="app-topbar">
        <button
          type="button"
          class="m-topbar-anchor"
          :disabled="navigationLocked || !accounts.data?.length"
          aria-haspopup="dialog"
          data-test="app-account-anchor"
          @click="openSwitcher"
        >
          <span class="m-topbar-anchor-name">{{
            appScope === "portfolios"
              ? (currentMobilePortfolio?.name ?? "账户组合")
              : (account?.name ?? "投资账本")
          }}</span>
          <span
            v-if="appScope === 'portfolios' && currentMobilePortfolio"
            class="m-topbar-anchor-badge"
          >
            组合
          </span>
          <span
            v-else-if="appScope === 'account' && account"
            class="m-topbar-anchor-badge"
          >
            {{ account.currency }}
          </span>
          <span
            v-if="accounts.data?.length"
            class="m-topbar-anchor-caret"
            aria-hidden="true"
            >▾</span
          >
        </button>

        <div class="m-topbar-actions">
          <button
            v-if="appScope === 'account' && account"
            type="button"
            class="m-topbar-records-btn"
            :disabled="navigationLocked"
            aria-label="查看资金与资产记录"
            data-test="app-open-records"
            @click="openRecordsSheet"
          >
            <svg
              viewBox="0 0 20 20"
              width="14"
              height="14"
              fill="none"
              aria-hidden="true"
            >
              <path
                d="M6.5 5h9M6.5 10h9M6.5 15h6M3.5 5h.01M3.5 10h.01M3.5 15h.01"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
              />
            </svg>
            <span>记录</span>
          </button>
          <button
            type="button"
            class="m-icon-btn"
            :aria-pressed="privacyHidden"
            :aria-label="privacyHidden ? '显示金额' : '隐藏金额'"
            data-test="app-privacy-toggle"
            @click="togglePrivacy"
          >
            <svg
              v-if="privacyHidden"
              viewBox="0 0 24 24"
              width="18"
              height="18"
              fill="none"
              aria-hidden="true"
            >
              <path
                d="M3 3l18 18M10.6 10.6a2 2 0 002.8 2.8M9.9 5.1A10.5 10.5 0 0112 5c5 0 9 3.5 10 7a11.3 11.3 0 01-3.1 4.5M6.2 6.2A11.3 11.3 0 002 12c1 3.5 5 7 10 7 1.7 0 3.3-.4 4.7-1.1"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
            <svg
              v-else
              viewBox="0 0 24 24"
              width="18"
              height="18"
              fill="none"
              aria-hidden="true"
            >
              <path
                d="M2 12s3.8-7 10-7 10 7 10 7-3.8 7-10 7-10-7-10-7z"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linejoin="round"
              />
              <circle
                cx="12"
                cy="12"
                r="2.8"
                stroke="currentColor"
                stroke-width="1.8"
              />
            </svg>
          </button>
          <button
            type="button"
            class="m-avatar-btn"
            :disabled="navigationLocked"
            aria-label="我的与设置"
            aria-haspopup="dialog"
            data-test="app-profile-trigger"
            @click="openProfileSheet"
          >
            {{ avatarInitial }}
          </button>
        </div>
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
        }"
      >
        <div
          v-if="
            appMode &&
            returnPortfolio &&
            !viewingArchived &&
            appScope === 'account'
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
          <div v-show="appScope === 'portfolios'" class="m-tab-pane">
            <LedgerPortfolios
              v-if="portfoliosOpened && accounts.data"
              ref="portfoliosRef"
              :accounts="accounts.data"
              :refresh-key="refreshKey"
              :selected-id="selectedPortfolioId"
              @loaded="onPortfoliosLoaded"
              @selected-change="onSelectedPortfolioChange"
              @account="viewPortfolioAccount"
              @locate="locatePortfolioRecord"
            />
          </div>
          <div v-show="appScope === 'account'" class="m-tab-pane">
            <MobileAccountView
              v-if="account"
              ref="mobileAccountRef"
              :key="account.id"
              :account="account"
              :list-summary="accountSummaries[account.id]"
              :refresh-key="refreshKey"
              @changed="onDataChanged"
              @instruments="loadInstruments"
              @ready="onHoldingsReady"
              @locate="locate"
              @open-records="openRecordsSheet"
            />
            <div v-else class="m-empty-card m-all-archived-card">
              <strong class="m-empty-title">全部账户已归档</strong>
              <p>
                已归档账户的数据仍会正常计入所属组合收益，你可以在右上角头像或切账户抽屉中随时查看或恢复。
              </p>
              <button
                type="button"
                class="m-btn-solid"
                @click="openProfileSheet"
              >
                查看已归档账户
              </button>
            </div>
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
      class="m-dock-wrap"
      aria-label="主导航与账户切换"
      data-test="app-tabbar"
    >
      <div class="m-dock-scope" role="tablist" aria-label="主视角">
        <button
          type="button"
          role="tab"
          class="m-dock-scope-btn"
          :class="{ 'is-active': appScope === 'portfolios' }"
          :aria-selected="appScope === 'portfolios'"
          :disabled="navigationLocked"
          data-test="dock-scope-portfolios"
          @click="selectAppScope('portfolios')"
        >
          <svg
            viewBox="0 0 24 24"
            width="18"
            height="18"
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
          role="tab"
          class="m-dock-scope-btn"
          :class="{ 'is-active': appScope === 'account' }"
          :aria-selected="appScope === 'account'"
          :disabled="navigationLocked"
          data-test="dock-scope-account"
          @click="selectAppScope('account')"
        >
          <svg
            viewBox="0 0 24 24"
            width="18"
            height="18"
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
          <span>账户</span>
        </button>
      </div>
      <button
        type="button"
        class="m-dock-switcher"
        :disabled="navigationLocked"
        aria-haspopup="dialog"
        data-test="app-switcher-btn"
        @click="openSwitcher"
      >
        <svg
          viewBox="0 0 24 24"
          width="17"
          height="17"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M7 8h11m0 0l-3-3m3 3l-3 3M17 16H6m0 0l3-3m-3 3l3 3"
            stroke="currentColor"
            stroke-width="1.9"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
        <span>切账户</span>
        <span class="m-dock-count">{{ activeAccounts.length }}</span>
      </button>
    </nav>
    <MobileAccountSwitcher
      v-if="appMode && switcherOpen && accounts.data"
      :accounts="orderedAccounts"
      :summaries="accountSummaries"
      :portfolios="mobilePortfolios"
      :active-scope="appScope"
      :selected-account-id="selected"
      :selected-portfolio-id="selectedPortfolioId"
      :pinned-ids="pinnedAccounts"
      :group-mode="switcherMode"
      @close="switcherOpen = false"
      @select-account="selectAppAccount"
      @select-archived="openArchivedFromSwitcher"
      @select-portfolio="selectAppPortfolio"
      @toggle-pin="togglePinAccount"
      @change-mode="changeSwitcherMode"
    />
    <LedgerDialog
      v-if="appMode && recordsSheetOpen && account"
      title="资金与资产记录"
      :caption="account.name"
      :show-write-status="false"
      @close="recordsSheetOpen = false"
    >
      <div class="lp-dialog-body m-sheet-body" data-test="app-records-sheet">
        <AccountRecords
          :key="`mobile-records-${account.id}`"
          ref="mobileRecords"
          :account="account"
          :refresh-key="refreshKey"
          in-sheet
          @create="openRecord('create')"
          @edit="openRecord('edit', $event)"
          @detail="openRecord('detail', $event)"
        />
      </div>
    </LedgerDialog>
    <LedgerDialog
      v-if="appMode && profileSheetOpen"
      title="我的与设置"
      :caption="siteUser?.username ?? '个人投资账本'"
      :show-write-status="false"
      @close="profileSheetOpen = false"
    >
      <div class="lp-dialog-body m-sheet-body" data-test="app-profile-sheet">
        <MobileProfileView
          in-sheet
          :accounts="orderedAccounts"
          :selected-id="selected"
          @select-account="jumpToAccountFromProfile"
          @open-archived="openArchivedFromProfile"
          @archived-changed="onProfileArchivedChanged"
        />
      </div>
    </LedgerDialog>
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
