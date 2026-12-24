<script setup lang="ts">
import {
  computed,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import LedgerDisclosure from "./LedgerDisclosure.vue";
import StockTradeDialog from "./StockTradeDialog.vue";
import StockSyncStatus from "./StockSyncStatus.vue";
import StockFxReference from "./StockFxReference.vue";
import StockClosedDetail from "./StockClosedDetail.vue";
import StockChannelSummaryList from "./StockChannelSummaryList.vue";
import StockDividendChannels from "./StockDividendChannels.vue";
import {
  errorText,
  LedgerError,
  request,
  requestConditional,
  type Account,
} from "./ledger";
import { holdingMoney, holdingNumber } from "./holdings";
import { signedWholeMoney, wholeMoney } from "./ledgerView";
import { cashByCurrency } from "./cashBalances";
import { groupClosed } from "./closedPositions";
import {
  applyStockBookQuotes,
  stockLabels,
  stockTone,
  validateStockBook,
  type StockBook,
  type StockBookQuotes,
  type StockEntry,
  type StockItem,
} from "./stockBook";
import {
  dropPersisted,
  peekPersisted,
  putPersisted,
} from "./ledgerPersistCache";
import { stockBookRequest } from "./ledgerCachedRequests";
import { useLedgerRead } from "./useLedgerRead";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";
import {
  formatPositionWeight,
  marketBadgeClass,
  signedRateText,
} from "./mobileFormat";
import "./stockBook.css";

export interface MobileStockHeroState {
  loading: boolean;
  manual: boolean;
  error: string;
  priceNotice: string;
  fromRecords: boolean;
  displayAssets: string | null | undefined;
  positionsValue: string | null | undefined;
  totalAssets: string | null | undefined;
  accountProfit: string | null | undefined;
  complete: boolean | undefined;
  recordSummary: StockBook["record_summary"];
  heroCashDisplay: { primary: string; showBreakdown: boolean };
  cashTotals: { currency: string; amount: string }[];
  hasHoldingsOrClosed: boolean;
}

const props = defineProps<{
  account: Account;
  refreshKey: number;
  hideHero?: boolean;
}>();
const emit = defineEmits<{
  changed: [];
  ready: [id: string];
  heroState: [state: MobileStockHeroState];
}>();
const { locked, accountCache, invalidateWrites } = useLedgerWorkspace();
const read = reactive(useLedgerRead<StockBook>());
const expanded = ref(appMode);
const cashTotals = computed(() =>
  cashByCurrency(read.data?.cash_balances ?? []),
);
const selected = ref("");
const selectedClosed = ref("");
type StockFilter = "open" | "all" | "closed";
const filter = ref<StockFilter>("open");
const filterOptions: { key: StockFilter; label: string }[] = [
  { key: "all", label: "全部" },
  { key: "open", label: "当前持仓" },
  { key: "closed", label: "已清仓" },
];
const filterCount = (key: StockFilter) =>
  key === "open"
    ? (read.data?.items.filter((row) => /[1-9]/.test(row.quantity)).length ?? 0)
    : key === "closed"
      ? closedGroups.value.length
      : null;
const limit = ref(30);
const showVoided = ref(false);
const detail = computed(() =>
  read.data?.items.find((row) => row.instrument.id === selected.value),
);
type SortKey = "value" | "weight" | "profit" | "total_profit";
const sortOptions: { key: SortKey; label: string }[] = [
  { key: "value", label: "市值" },
  { key: "weight", label: "持仓比例" },
  { key: "profit", label: "持仓盈亏" },
  { key: "total_profit", label: "累计盈亏" },
];
// Positions open sorted by their share of the account, largest first.
const sortKey = ref<SortKey | "">("weight");
const sortDir = ref<1 | -1>(-1);
type ClosedSortKey = "quantity" | "holding_days" | "profit";
const closedSortOptions: { key: ClosedSortKey; label: string }[] = [
  { key: "quantity", label: "清仓数量" },
  { key: "holding_days", label: "持有区间" },
  { key: "profit", label: "已实现盈亏" },
];
const closedSortKey = ref<ClosedSortKey | "">("");
const closedSortDir = ref<1 | -1>(-1);
const accountCurrencyName = computed(
  () => ({ CNY: "人民币", HKD: "港币", USD: "美元" })[props.account.currency],
);
const rows = computed(() => {
  // A fully sold round is shown in the closed list below, not as a 0-share
  // holding. Zero rows without a closed round stay visible so unfinished
  // history is not silently hidden.
  const closed = new Set(
    (read.data?.closed ?? []).map((row) => row.instrument.id),
  );
  const list =
    read.data?.items.filter(
      (row) =>
        /[1-9]/.test(row.quantity) ||
        (filter.value === "all" && !closed.has(row.instrument.id)),
    ) ?? [];
  const key = sortKey.value;
  if (!key) return list;
  const amount = (row: StockItem) =>
    magnitude(
      key === "value"
        ? row.account_market_value
        : key === "weight"
          ? row.weight
          : key === "profit"
            ? row.metrics.profit
            : row.metrics.total_profit,
    );
  return [...list].sort((a, b) => {
    const left = amount(a);
    const right = amount(b);
    if (left === null && right === null) return 0;
    if (left === null) return 1;
    if (right === null) return -1;
    if (left === right) return 0;
    return (left < right ? -1 : 1) * sortDir.value;
  });
});
const closedGroups = computed(() => groupClosed(read.data?.closed ?? []));
const sortedClosedGroups = computed(() => {
  const list = closedGroups.value;
  const key = closedSortKey.value;
  if (!key) return list;
  const value = (row: (typeof list)[number]) =>
    key === "quantity"
      ? magnitude(row.quantity)
      : key === "holding_days"
        ? BigInt(row.holdingDays)
        : magnitude(row.profit);
  return [...list].sort((a, b) => {
    const left = value(a);
    const right = value(b);
    if (left === null && right === null) return 0;
    if (left === null) return 1;
    if (right === null) return -1;
    if (left === right) return 0;
    return (left < right ? -1 : 1) * closedSortDir.value;
  });
});
const closedDetail = computed(() =>
  closedGroups.value.find(
    (group) => group.instrument.id === selectedClosed.value,
  ),
);
const showPositions = computed(() => filter.value !== "closed");
const showClosed = computed(() => filter.value !== "open");
const referenceRates = computed(() => {
  const seen = new Set<string>();
  return rows.value.flatMap((row) => {
    const fx = row.fx;
    if (
      !fx ||
      row.instrument.currency === props.account.currency ||
      fx.base !== row.instrument.currency ||
      fx.quote !== props.account.currency
    )
      return [];
    const key = [fx.base, fx.quote, fx.rate, fx.date, fx.source].join("|");
    if (seen.has(key)) return [];
    seen.add(key);
    return [{ key, fx }];
  });
});
// Scale every numeric column to the same six decimals so BigInt ordering is exact.
function magnitude(value: string | null): bigint | null {
  if (value == null) return null;
  const negative = value.startsWith("-");
  const [whole, fraction = ""] = value.replace("-", "").split(".");
  const scaled = BigInt(whole! + fraction.padEnd(6, "0"));
  return negative ? -scaled : scaled;
}
function sort(key: SortKey) {
  if (sortKey.value === key) sortDir.value = sortDir.value === -1 ? 1 : -1;
  else {
    sortKey.value = key;
    sortDir.value = -1;
  }
}
const sortMark = (key: SortKey) =>
  sortKey.value === key ? (sortDir.value === -1 ? " ↓" : " ↑") : "";
function sortClosed(key: ClosedSortKey) {
  if (closedSortKey.value === key)
    closedSortDir.value = closedSortDir.value === -1 ? 1 : -1;
  else {
    closedSortKey.value = key;
    closedSortDir.value = -1;
  }
}
const closedSortMark = (key: ClosedSortKey) =>
  closedSortKey.value === key ? (closedSortDir.value === -1 ? " ↓" : " ↑") : "";
type TradeEntry = StockEntry & {
  kind: "buy" | "sell" | "dividend" | "tax";
};
const entries = computed<TradeEntry[]>(() =>
  [...(read.data?.entries ?? [])]
    .filter(
      (e): e is TradeEntry =>
        e.instrument_id === selected.value &&
        e.kind !== "closed" &&
        (showVoided.value || !e.voided),
    )
    .sort(
      (a, b) =>
        b.date.localeCompare(a.date) ||
        (BigInt(a.sequence) > BigInt(b.sequence) ? -1 : 1),
    ),
);
type Mode =
  | "buy"
  | "sell"
  | "dividend"
  | "tax"
  | "cash"
  | "void"
  | "opening"
  | "clear_opening";
const editor = ref<{
  mode: Mode;
  item?: StockItem;
  entry?: StockEntry;
  book: StockBook;
}>();
let refreshTimer: ReturnType<typeof setTimeout> | undefined;
let secondTimer: ReturnType<typeof setTimeout> | undefined;
const cacheReadInterval = 20 * 60_000;
let cacheTimer: ReturnType<typeof setInterval> | undefined;
let lastRead = 0;
const manual = ref(false);
const priceNotice = ref("");
const quotesEtagKey = (account: Pick<Account, "id" | "currency">) =>
  `stock-quotes-etag|${account.id}|${account.currency}`;
function load() {
  return loadBook(false);
}
async function loadBook(refresh: boolean) {
  manual.value = refresh;
  priceNotice.value = "";
  lastRead = Date.now();
  const account = props.account;
  const req = stockBookRequest(account);
  const cached = accountCache.peek<StockBook>(req.key);
  if (cached && !read.data) {
    read.data = cached;
  }
  await read.load(async (signal) => {
    if (refresh) {
      const fresh = validateStockBook(
        await request<StockBook>(
          `/accounts/${encodeURIComponent(account.id)}/stock-book/refresh-prices`,
          {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: "{}",
            signal,
          },
        ),
        account,
      );
      accountCache.seed(req.key, fresh);
      dropPersisted(quotesEtagKey(account));
      return fresh;
    }
    if (cached) {
      try {
        const qKey = quotesEtagKey(account);
        const storedEtag = peekPersisted<string>(qKey)?.value || "";
        const res = await requestConditional<StockBookQuotes>(
          `/accounts/${encodeURIComponent(account.id)}/stock-book/quotes`,
          { signal, etag: storedEtag },
        );
        if (res.notModified) {
          return cached;
        }
        const merged = applyStockBookQuotes(cached, res.data, account);
        if (merged) {
          accountCache.seed(req.key, merged);
          if (res.etag) putPersisted(qKey, res.etag);
          return merged;
        }
        dropPersisted(qKey);
      } catch (e) {
        if (signal.aborted) throw e;
        if (!(
          e instanceof LedgerError &&
          (e.status === 404 || e.code === "invalid_response")
        )) {
          throw e;
        }
      }
    }
    const fresh = await accountCache.fetchConditional(
      req.key,
      req.readConditional!,
      signal,
      true,
    );
    dropPersisted(quotesEtagKey(account));
    return fresh;
  });
  if (refresh && manual.value && !read.loading) {
    manual.value = false;
    if (!read.error)
      priceNotice.value = read.data?.refresh_misses
        ? `${read.data.refresh_misses} 只持仓未取得报价，保留已有价格`
        : "已按行情源最新报价刷新";
  }
  if (
    !read.loading &&
    !read.error &&
    read.data &&
    props.account.id === account.id
  ) {
    emit("ready", account.id);
  }
}
// Open pages reread the stock book. The server handles scheduled price
// updates and fetches any missing marks on first use.
function readIfIdle() {
  if (
    document.visibilityState !== "hidden" &&
    !read.loading &&
    !locked.value &&
    !editor.value
  )
    load();
}
function onVisibilityChange() {
  if (Date.now() - lastRead >= cacheReadInterval) readIfIdle();
}
onMounted(() => {
  cacheTimer = setInterval(readIfIdle, cacheReadInterval);
  document.addEventListener("visibilitychange", onVisibilityChange);
});
watch(() => [props.account.id, props.refreshKey], load, { immediate: true });
watch(selected, () => {
  limit.value = 30;
  showVoided.value = false;
});
function open(mode: Mode, item?: StockItem, entry?: StockEntry) {
  if (!read.data || locked.value || read.loading || read.error) return;
  editor.value = { mode, item, entry, book: read.data };
}
function saved() {
  invalidateWrites();
  load();
  emit("changed");
  clearTimeout(refreshTimer);
  clearTimeout(secondTimer);
  refreshTimer = setTimeout(load, 3500);
  secondTimer = setTimeout(load, 12000);
}
function view(id: string) {
  selected.value = id;
}
const signed = (s: string | null) =>
  s == null
    ? "—"
    : `${stockTone(s) === "stock-gain" ? "+" : ""}${holdingMoney(s)}`;
const percent = (s: string | null) => (s == null ? "—" : `${s}%`);
function dividendDescription(e: StockEntry) {
  if (!e.event || !/[1-9]/.test(e.event.per_share) || !/[1-9]/.test(e.quantity))
    return "现金分红";
  // The entry captures entitled shares; the cash amount may be rounded or corrected.
  const { per_share, currency } = e.event;
  const unit = { CNY: "元", HKD: "港元", USD: "美元" }[currency];
  const rate = holdingNumber(per_share);
  return `${appMode ? maskMoney(rate) : rate} ${unit}/股 × ${holdingNumber(e.quantity)} 股`;
}
onBeforeUnmount(() => {
  clearInterval(cacheTimer);
  document.removeEventListener("visibilitychange", onVisibilityChange);
  clearTimeout(refreshTimer);
  clearTimeout(secondTimer);
});
function subtractCents(a: string, b: string): string | null {
  const toCents = (s: string) => {
    const neg = s.startsWith("-");
    const [w = "0", f = ""] = (neg ? s.slice(1) : s).split(".");
    const c = BigInt(w || "0") * 100n + BigInt(f.padEnd(2, "0").slice(0, 2));
    return neg ? -c : c;
  };
  try {
    const diff = toCents(a) - toCents(b);
    const neg = diff < 0n;
    const abs = neg ? -diff : diff;
    return `${neg ? "-" : ""}${abs / 100n}.${(abs % 100n).toString().padStart(2, "0")}`;
  } catch {
    return null;
  }
}
const fromRecords = computed(() => read.data?.version === "0");
const recordSummary = computed(() =>
  fromRecords.value ? read.data?.record_summary : undefined,
);
const displayAssets = computed(() =>
  fromRecords.value
    ? recordSummary.value?.latest_assets
    : read.data?.total_assets,
);
const heroCashDisplay = computed(() => {
  const book = read.data;
  if (!book) return { primary: "—", showBreakdown: false };
  const totals = cashTotals.value;
  if (!totals.length) {
    return { primary: wholeMoney(book.cash), showBreakdown: false };
  }
  if (totals.length === 1 && totals[0]!.currency === props.account.currency) {
    return { primary: wholeMoney(totals[0]!.amount), showBreakdown: false };
  }
  if (book.total_assets !== null && book.positions_value !== null) {
    const converted = subtractCents(book.total_assets, book.positions_value);
    if (converted !== null) {
      return { primary: wholeMoney(converted), showBreakdown: true };
    }
  }
  if (totals.length === 1) {
    return {
      primary: `${wholeMoney(totals[0]!.amount)} ${totals[0]!.currency}`,
      showBreakdown: false,
    };
  }
  return { primary: "分币种", showBreakdown: true };
});
const primaryProfit = (row: StockItem) =>
  sortKey.value === "total_profit"
    ? row.metrics.total_profit
    : row.metrics.profit;
const primaryRate = (row: StockItem) =>
  sortKey.value === "total_profit"
    ? row.metrics.total_rate
    : row.metrics.profit_rate;
const mobileFilterLabels: Record<StockFilter, string> = {
  all: "全部",
  open: "持仓",
  closed: "清仓",
};
const mobileSortLabels: Record<SortKey, string> = {
  value: "市值",
  weight: "仓位",
  profit: "盈亏",
  total_profit: "累计",
};
const sortSheetOpen = ref(false);
const activeSortShortLabel = computed(() =>
  sortKey.value ? mobileSortLabels[sortKey.value] : "排序",
);
function chooseMobileSort(key: SortKey) {
  if (sortKey.value === key) {
    sortDir.value = sortDir.value === -1 ? 1 : -1;
  } else {
    sortKey.value = key;
    sortDir.value = -1;
  }
  sortSheetOpen.value = false;
}
function openAction(mode: "buy" | "cash") {
  open(mode);
}
function refreshPrices() {
  if (
    locked.value ||
    read.loading ||
    !read.data?.items.some((row) => /[1-9]/.test(row.quantity))
  ) {
    void load();
    return;
  }
  void loadBook(true);
}
watch(
  () => ({
    loading: read.loading,
    manual: manual.value,
    error: read.error,
    priceNotice: priceNotice.value,
    fromRecords: fromRecords.value,
    displayAssets: displayAssets.value,
    positionsValue: read.data?.positions_value,
    totalAssets: read.data?.total_assets,
    accountProfit: read.data?.account_profit,
    complete: read.data?.complete,
    recordSummary: recordSummary.value,
    heroCashDisplay: heroCashDisplay.value,
    cashTotals: cashTotals.value,
    hasHoldingsOrClosed: Boolean(
      read.data && (read.data.items.length || closedGroups.value.length),
    ),
  }),
  (state) => {
    if (appMode && props.hideHero) emit("heroState", state);
  },
  { immediate: true, deep: true },
);
defineExpose({ load, openAction, refreshPrices });
</script>

<template>
  <section
    v-if="appMode"
    class="stock-book m-holdings-screen"
    aria-label="股票持仓"
    data-test="stock-book"
  >
    <section v-if="!hideHero" class="m-hero-card" aria-label="账户资产概览">
      <div class="m-hero-top">
        <span class="m-hero-label"
          >{{ fromRecords ? "账本总资产" : "账户总资金" }}
          <em class="m-hero-ccy">{{ account.currency }}</em></span
        >
        <span
          v-if="read.loading"
          class="m-hero-status"
          role="status"
          aria-label="正在读取持仓"
          >{{
            manual ? "刷新报价中…" : read.data ? "更新行情…" : "读取中…"
          }}</span
        >
        <span v-else-if="priceNotice" class="m-hero-status" role="status">{{
          priceNotice
        }}</span>
        <span v-else-if="read.error" class="m-hero-status is-warn" role="status"
          >读取失败</span
        >
      </div>
      <div class="m-hero-figure">
        <strong>{{
          maskMoney(
            fromRecords && displayAssets != null
              ? holdingNumber(displayAssets, 2)
              : wholeMoney(displayAssets),
          )
        }}</strong>
      </div>
      <p v-if="fromRecords" class="m-hero-note" data-test="asset-observation">
        {{
          recordSummary?.latest_asset_date
            ? `最近记录 · ${recordSummary.latest_asset_date}`
            : "暂无总资产记录"
        }}
      </p>
      <p v-else-if="read.data && !read.data.complete" class="m-hero-note">
        {{
          read.data.positions_value === null
            ? "部分报价或汇率暂缺"
            : "部分估值暂缺，总资金及仓位暂不可算"
        }}
      </p>
      <div class="m-hero-stats">
        <div class="m-hero-stat">
          <span class="m-hero-stat-label">{{
            fromRecords ? "累计转入" : "持仓市值"
          }}</span>
          <strong class="m-hero-stat-val">{{
            maskMoney(
              wholeMoney(
                fromRecords
                  ? recordSummary?.total_in
                  : read.data?.positions_value,
              ),
            )
          }}</strong>
        </div>
        <div class="m-hero-stat">
          <span class="m-hero-stat-label">{{
            fromRecords ? "累计转出" : "现金余额"
          }}</span>
          <strong class="m-hero-stat-val">{{
            fromRecords
              ? maskMoney(wholeMoney(recordSummary?.total_out))
              : heroCashDisplay.primary === "分币种"
                ? "分币种"
                : maskMoney(heroCashDisplay.primary)
          }}</strong>
        </div>
        <div class="m-hero-stat" data-test="hero-account-profit">
          <span class="m-hero-stat-label">累计收益</span>
          <strong
            class="m-hero-stat-val"
            :class="
              stockTone(read.data?.account_profit ?? null) === 'stock-gain'
                ? 'm-hero-up'
                : stockTone(read.data?.account_profit ?? null) === 'stock-loss'
                  ? 'm-hero-down'
                  : ''
            "
            >{{
              read.data?.account_profit != null
                ? maskMoney(signedWholeMoney(read.data.account_profit))
                : "—"
            }}</strong
          >
        </div>
      </div>
      <div
        v-if="heroCashDisplay.showBreakdown && cashTotals.length"
        class="m-hero-cash-bar"
        aria-label="原币现金明细"
      >
        <span class="m-hero-cash-tag">原币现金</span>
        <span class="m-hero-cash-items">
          <span
            v-for="t in cashTotals"
            :key="t.currency"
            class="m-hero-cash-item"
          >
            {{ maskMoney(wholeMoney(t.amount)) }} <em>{{ t.currency }}</em>
          </span>
        </span>
      </div>
    </section>

    <p v-if="read.error && !selected" class="lp-error" role="alert">
      {{ errorText(read.error) }}
    </p>
    <p
      v-if="!read.data && read.loading && !hideHero"
      class="m-loading-state"
      role="status"
    >
      正在读取持仓…
    </p>

    <div
      v-if="
        read.data &&
        (!hideHero ||
          !fromRecords ||
          read.data.items.length ||
          closedGroups.length)
      "
      class="m-holdings-body"
      :class="{ 'm-holdings-body-embedded': hideHero }"
    >
      <StockChannelSummaryList
        v-if="read.data.channel_summaries?.length"
        :key="read.data.account_id"
        :book="read.data"
      />

      <section
        v-if="read.data.items.length || closedGroups.length"
        class="m-holdings-panel"
        aria-label="证券持仓明细"
      >
        <div class="m-holdings-panel-head">
          <div class="m-holdings-title-group">
            <h3 class="m-card-heading">证券持仓</h3>
            <div
              class="m-segment m-holdings-filter"
              role="group"
              aria-label="持仓筛选"
            >
              <button
                v-for="option in [
                  filterOptions[1]!,
                  filterOptions[2]!,
                  filterOptions[0]!,
                ]"
                :key="option.key"
                type="button"
                class="m-segment-btn"
                :aria-pressed="filter === option.key"
                @click="filter = option.key"
              >
                {{ mobileFilterLabels[option.key]
                }}<span
                  v-if="filterCount(option.key) !== null"
                  class="m-seg-cnt"
                  >{{ filterCount(option.key) }}</span
                >
              </button>
            </div>
          </div>
          <button
            v-if="showPositions && rows.length"
            type="button"
            class="m-sort-trigger m-holdings-sort-btn"
            aria-haspopup="dialog"
            :aria-label="`持仓排序：按${activeSortShortLabel}${sortDir === -1 ? '从高到低' : '从低到高'}`"
            @click="sortSheetOpen = true"
          >
            <span>{{ activeSortShortLabel }}</span>
            <span class="m-sort-arrow" aria-hidden="true">{{
              sortDir === -1 ? "↓" : "↑"
            }}</span>
          </button>
        </div>

        <div v-if="showPositions && rows.length" class="m-positions-table">
          <div class="m-list-head m-holdings-grid" aria-hidden="true">
            <span>名称 / 仓位</span>
            <span class="is-right">现价 / 成本</span>
            <span class="is-right">{{
              sortKey === "total_profit" ? "市值 / 累计盈亏" : "市值 / 持仓盈亏"
            }}</span>
          </div>
          <button
            v-for="row in rows"
            :key="row.instrument.id"
            type="button"
            class="m-holding-row m-holdings-grid"
            :disabled="locked"
            :aria-label="`查看${row.instrument.name}持仓详情`"
            @click="view(row.instrument.id)"
          >
            <span class="m-h-col-identity">
              <span class="m-holding-title-line">
                <strong class="m-holding-name">{{
                  row.instrument.name
                }}</strong>
                <span v-if="!/[1-9]/.test(row.quantity)" class="m-closed-pill"
                  >已清仓</span
                >
              </span>
              <span class="m-holding-code-line">
                <span
                  class="m-market-badge"
                  :class="marketBadgeClass(row.instrument.market)"
                  >{{ row.instrument.market }}</span
                >
                <span class="m-stock-code">{{ row.instrument.code }}</span>
                <span class="m-dot" aria-hidden="true">·</span>
                <span class="m-stock-qty"
                  >{{ holdingNumber(row.quantity) }}股</span
                >
              </span>
              <span class="m-holding-weight-line">
                <span
                  v-if="row.weight !== null"
                  class="m-weight-track"
                  aria-hidden="true"
                >
                  <i
                    class="m-weight-fill"
                    :style="{
                      width: formatPositionWeight(row.weight).barWidth,
                    }"
                  />
                </span>
                <span class="m-weight-text"
                  >仓位 {{ formatPositionWeight(row.weight).text }}</span
                >
              </span>
            </span>

            <span class="m-h-col-price">
              <strong class="m-price-live">{{
                row.price !== null ? holdingNumber(row.price) : "—"
              }}</strong>
              <span class="m-price-cost">{{
                row.opening ? "成本待补" : holdingMoney(row.metrics.cost)
              }}</span>
            </span>

            <span class="m-h-col-pnl">
              <span class="m-holding-val-wrap">
                <strong class="m-holding-val">{{
                  maskMoney(wholeMoney(row.market_value))
                }}</strong>
                <small
                  v-if="row.instrument.currency !== account.currency"
                  class="m-val-ccy"
                  >{{ row.instrument.currency }}</small
                >
              </span>
              <span
                class="m-holding-pnl-amt"
                :class="stockTone(primaryProfit(row))"
              >
                {{ maskMoney(signedWholeMoney(primaryProfit(row))) }}
              </span>
              <em
                class="m-holding-rate-pill"
                :class="stockTone(primaryProfit(row))"
              >
                {{ signedRateText(primaryRate(row)) }}
              </em>
            </span>

            <span
              v-if="row.instrument.currency !== account.currency"
              class="m-holding-fx-bar"
              :class="{ 'is-missing': row.account_market_value === null }"
            >
              <span>{{ row.instrument.currency }} 计价</span>
              <template v-if="row.account_market_value !== null">
                <span
                  >折合 ≈ {{ maskMoney(wholeMoney(row.account_market_value)) }}
                  {{ account.currency }}</span
                >
              </template>
              <template v-else>
                <span>{{ accountCurrencyName }}估值暂缺</span>
              </template>
            </span>
          </button>
        </div>

        <p v-else-if="showPositions && !rows.length" class="m-empty-inline">
          {{
            filter === "open"
              ? "当前没有未清仓股票，可切换至「清仓」查看历史交割。"
              : "暂无当前持仓记录。"
          }}
        </p>

        <div
          v-if="showClosed"
          class="m-closed-table"
          :class="{ 'has-top-divider': showPositions && rows.length }"
          aria-label="已清仓记录"
        >
          <div class="m-list-head m-closed-grid">
            <span>已清仓（{{ closedGroups.length }} 只）</span>
            <span class="is-right">股数 / 周期</span>
            <span class="is-right">已实现盈亏</span>
          </div>
          <p v-if="!closedGroups.length" class="m-empty-inline">
            还没有录入历史已清仓记录。
          </p>
          <button
            v-for="row in sortedClosedGroups"
            :key="row.instrument.id"
            type="button"
            class="m-holding-row m-closed-grid"
            :disabled="locked"
            :aria-label="`查看${row.instrument.name}已清仓详情`"
            @click="selectedClosed = row.instrument.id"
          >
            <span class="m-h-col-identity">
              <span class="m-holding-title-line">
                <strong class="m-holding-name">{{
                  row.instrument.name
                }}</strong>
                <span v-if="row.newStock" class="m-new-chip">新股</span>
              </span>
              <span class="m-holding-code-line">
                <span
                  class="m-market-badge"
                  :class="marketBadgeClass(row.instrument.market)"
                  >{{ row.instrument.market }}</span
                >
                <span class="m-stock-code">{{ row.instrument.code }}</span>
              </span>
              <span class="m-closed-dates"
                >{{ row.openedOn.slice(2) }} ~ {{ row.closedOn.slice(2) }}</span
              >
            </span>

            <span class="m-h-col-price">
              <strong class="m-price-live"
                >{{ holdingNumber(row.quantity) }}股</strong
              >
              <span class="m-price-cost">{{
                row.rounds.length > 1
                  ? `${row.rounds.length} 轮累计`
                  : `持有 ${row.holdingDays} 天`
              }}</span>
            </span>

            <span class="m-h-col-pnl">
              <strong class="m-holding-val" :class="stockTone(row.profit)">{{
                maskMoney(signedWholeMoney(row.profit))
              }}</strong>
              <em class="m-holding-rate-pill" :class="stockTone(row.profit)">{{
                signedRateText(row.profitRate)
              }}</em>
            </span>
          </button>
        </div>
      </section>

      <div
        v-else-if="!hideHero && fromRecords && recordSummary?.latest_asset_date"
        class="m-empty-card"
      >
        按最近一次总资产记录展示。可在「收益」查看走势，在「记录」核对明细。
      </div>
      <div v-else-if="!(hideHero && fromRecords)" class="m-empty-card">
        <p>当前账户暂无股票持仓。</p>
      </div>

      <div v-if="referenceRates.length" class="m-fx-footnote">
        <StockFxReference
          v-for="reference in referenceRates"
          :key="reference.key"
          :fx="reference.fx"
        />
      </div>
    </div>
    <LedgerDialog
      v-if="sortSheetOpen"
      title="持仓排序"
      caption="再次轻点当前项可切换升降序"
      :show-write-status="false"
      @close="sortSheetOpen = false"
    >
      <div class="lp-dialog-body m-picker-list">
        <button
          v-for="option in sortOptions"
          :key="option.key"
          type="button"
          class="m-picker-option"
          :class="{ 'is-selected': sortKey === option.key }"
          @click="chooseMobileSort(option.key)"
        >
          <span>按{{ option.label }}</span>
          <span v-if="sortKey === option.key" class="m-picker-state">
            {{ sortDir === -1 ? "从高到低 ↓" : "从低到高 ↑" }}
          </span>
        </button>
      </div>
    </LedgerDialog>
  </section>
  <section
    v-else
    class="stock-book"
    :class="{ 'stock-book-open': expanded }"
    aria-label="股票持仓"
    data-test="stock-book"
  >
    <header class="stock-heading">
      <h2 class="stock-title">
        <button
          type="button"
          class="stock-toggle"
          data-test="stock-toggle"
          :aria-expanded="expanded"
          aria-controls="stock-book-body"
          @click="expanded = !expanded"
        >
          <LedgerDisclosure :open="expanded" />
          我的持仓
        </button>
      </h2>
      <span class="stock-totals">
        <span class="stock-total">
          <small>{{ fromRecords ? "账本总资产" : "总资金" }}</small>
          <strong>{{ holdingNumber(displayAssets, 2) }}</strong>
          <small v-if="displayAssets != null">{{ account.currency }}</small>
        </span>
        <span class="stock-total">
          <small>{{
            read.data?.complete === false && read.data.positions_value !== null
              ? "已知持仓市值"
              : "持仓市值"
          }}</small>
          <strong>{{ holdingNumber(read.data?.positions_value, 2) }}</strong>
          <small v-if="read.data?.positions_value != null">{{
            account.currency
          }}</small>
        </span>
        <button
          type="button"
          class="stock-cash"
          :disabled="locked || read.loading || !!read.error || !read.data"
          :aria-label="
            cashTotals.length
              ? '修改分渠道现金余额'
              : `修改现金余额，当前 ${holdingNumber(read.data?.cash ?? '0', 2)} ${account.currency}`
          "
          title="修改现金余额"
          @click="open('cash')"
        >
          <small>现金余额</small>
          <span v-if="cashTotals.length" class="stock-cash-totals"
            ><span v-for="t in cashTotals" :key="t.currency"
              ><strong>{{ holdingMoney(t.amount) }}</strong>
              <small>{{ t.currency }}</small></span
            ></span
          >
          <template v-else
            ><strong>{{ holdingNumber(read.data?.cash, 2) }}</strong
            ><small>{{ account.currency }}</small></template
          >
          <span aria-hidden="true">✎</span>
        </button>
        <small
          v-if="read.data && !read.data.complete"
          class="stock-total-note"
          >{{
            read.data.positions_value === null
              ? "持仓已载入，报价或汇率暂缺"
              : "部分估值暂缺，总资金及仓位暂不可算"
          }}</small
        >
      </span>
      <span
        v-if="read.loading"
        class="stock-heading-status lp-spinner lp-record-spinner"
        role="status"
        aria-label="正在读取持仓"
      />
      <span v-else-if="read.error" class="stock-heading-status" role="status">{{
        read.data ? "刷新失败，显示上次数据" : "持仓读取失败"
      }}</span>
      <div class="stock-actions">
        <small v-if="priceNotice" role="status">{{ priceNotice }}</small>
        <button
          type="button"
          :disabled="
            locked ||
            read.loading ||
            !read.data?.items.some((row) => /[1-9]/.test(row.quantity))
          "
          @click="loadBook(true)"
        >
          {{ manual ? "正在刷新…" : "刷新价格" }}
        </button>
        <button
          type="button"
          class="lp-primary"
          :disabled="locked || read.loading || !!read.error || !read.data"
          @click="open('buy')"
        >
          ＋ 添加持仓
        </button>
      </div>
    </header>
    <div v-show="expanded" id="stock-book-body" class="stock-book-body">
      <p v-if="read.error && !selected" class="lp-error" role="alert">
        {{ errorText(read.error) }}
      </p>
      <p v-if="!read.data && read.loading" role="status">正在读取持仓…</p>
      <div v-if="read.data" class="stock-list-content">
        <StockChannelSummaryList
          v-if="read.data.channel_summaries?.length"
          :key="read.data.account_id"
          :book="read.data"
        />
        <div
          v-if="read.data.items.length || closedGroups.length"
          class="stock-list-toolbar"
        >
          <div class="stock-filter" role="group" aria-label="持仓筛选">
            <button
              v-for="option in filterOptions"
              :key="option.key"
              type="button"
              :aria-pressed="filter === option.key"
              @click="filter = option.key"
            >
              {{ option.label
              }}<small
                v-if="filterCount(option.key) !== null"
                class="stock-filter-count"
                >{{ filterCount(option.key) }}</small
              >
            </button>
          </div>
          <div
            v-if="showPositions && rows.length"
            class="stock-sort-mobile"
            role="group"
            aria-label="持仓排序"
          >
            <span>排序</span>
            <button
              v-for="option in sortOptions"
              :key="option.key"
              type="button"
              :aria-pressed="sortKey === option.key"
              @click="sort(option.key)"
            >
              {{ option.label }}{{ sortMark(option.key) }}
            </button>
          </div>
          <div v-if="referenceRates.length" class="stock-reference-rates">
            <StockFxReference
              v-for="reference in referenceRates"
              :key="reference.key"
              :fx="reference.fx"
            />
          </div>
        </div>
        <div v-if="showPositions && rows.length" class="stock-list">
          <div class="stock-list-labels">
            <span>股票</span>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="sortKey === 'value'"
              @click="sort('value')"
            >
              市值 / 数量{{ sortMark("value") }}
            </button>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="sortKey === 'weight'"
              @click="sort('weight')"
            >
              持仓比例{{ sortMark("weight") }}
            </button>
            <span>现价 / 成本</span>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="sortKey === 'profit'"
              @click="sort('profit')"
            >
              持仓盈亏 / 盈亏率{{ sortMark("profit") }}
            </button>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="sortKey === 'total_profit'"
              @click="sort('total_profit')"
            >
              累计盈亏 / 累计收益率{{ sortMark("total_profit") }}
            </button>
            <span />
          </div>
          <button
            v-for="row in rows"
            :key="row.instrument.id"
            class="stock-row stock-grid-line stock-grid-row"
            :disabled="locked"
            @click="view(row.instrument.id)"
            :aria-label="`查看${row.instrument.name}持仓详情`"
          >
            <span class="stock-identity"
              ><strong>{{ row.instrument.name }}</strong
              ><small
                ><span class="stock-market">{{ row.instrument.market }}</span>
                {{ row.instrument.code }}
                <span v-if="!/[1-9]/.test(row.quantity)">已清仓</span></small
              ></span
            >
            <span class="stock-market-value"
              ><strong
                >{{ holdingMoney(row.market_value) }}
                <small class="stock-value-currency">{{
                  row.instrument.currency
                }}</small></strong
              ><small
                v-if="row.instrument.currency !== account.currency"
                class="stock-value-converted"
                :class="{
                  'stock-value-unavailable': row.account_market_value === null,
                }"
                ><template v-if="row.account_market_value !== null"
                  >≈ {{ holdingMoney(row.account_market_value) }}
                  {{ account.currency }}</template
                ><template v-else
                  >{{ accountCurrencyName }}估值暂缺</template
                ></small
              ><small>{{ holdingNumber(row.quantity) }} 股</small></span
            >
            <span
              ><strong>{{
                row.weight === null ? "—" : `${row.weight}%`
              }}</strong
              ><small>仓位</small></span
            >
            <span
              ><strong>{{ holdingNumber(row.price) }}</strong
              ><small>{{ holdingMoney(row.metrics.cost) }}</small></span
            >
            <span :class="stockTone(row.metrics.profit)"
              ><strong>{{ signed(row.metrics.profit) }}</strong
              ><small :class="stockTone(row.metrics.profit_rate)">{{
                percent(row.metrics.profit_rate)
              }}</small></span
            >
            <span
              class="stock-lifetime-value"
              :class="stockTone(row.metrics.total_profit)"
              ><small class="stock-column-label">累计盈亏</small
              ><strong>{{ signed(row.metrics.total_profit) }}</strong
              ><small :class="stockTone(row.metrics.total_rate)">{{
                percent(row.metrics.total_rate)
              }}</small></span
            ><span class="stock-chevron" aria-hidden="true">›</span>
          </button>
        </div>
        <p v-if="showPositions && !rows.length" class="lp-empty">
          {{
            read.data.items.length
              ? filter === "open"
                ? "当前没有未清仓的股票，可切换查看全部或已清仓。"
                : "还没有持仓记录。"
              : "添加第一只股票，记录买入日期、数量和价格。"
          }}
        </p>
        <section
          v-if="showClosed"
          class="stock-closed-list"
          aria-label="已清仓记录"
        >
          <h3 v-if="filter === 'all'" class="stock-section-head">
            已清仓<small>{{ closedGroups.length }} 只</small>
          </h3>
          <div
            v-if="closedGroups.length"
            class="stock-sort-mobile"
            role="group"
            aria-label="已清仓排序"
          >
            <span>排序</span>
            <button
              v-for="option in closedSortOptions"
              :key="option.key"
              type="button"
              :aria-pressed="closedSortKey === option.key"
              @click="sortClosed(option.key)"
            >
              {{ option.label }}{{ closedSortMark(option.key) }}
            </button>
          </div>
          <p v-if="!closedGroups.length" class="lp-empty">
            还没有录入历史已清仓记录。
          </p>
          <div v-else class="stock-list-labels">
            <span>股票</span>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="closedSortKey === 'quantity'"
              @click="sortClosed('quantity')"
            >
              清仓数量{{ closedSortMark("quantity") }}
            </button>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="closedSortKey === 'holding_days'"
              @click="sortClosed('holding_days')"
            >
              持有区间{{ closedSortMark("holding_days") }}
            </button>
            <span>渠道</span>
            <button
              type="button"
              class="stock-sort"
              :aria-pressed="closedSortKey === 'profit'"
              @click="sortClosed('profit')"
            >
              已实现盈亏 / 收益率{{ closedSortMark("profit") }}
            </button>
            <span />
          </div>
          <button
            v-for="row in sortedClosedGroups"
            :key="row.instrument.id"
            type="button"
            class="stock-grid-line stock-grid-row stock-closed-row"
            :aria-label="`查看${row.instrument.name}已清仓记录`"
            @click="selectedClosed = row.instrument.id"
          >
            <span class="stock-identity"
              ><strong>{{ row.instrument.name }}</strong
              ><small
                ><span class="stock-market">{{ row.instrument.market }}</span>
                {{ row.instrument.code }}
                <span v-if="row.newStock" class="stock-new-badge"
                  >新股</span
                ></small
              ></span
            >
            <span
              ><small class="stock-column-label">清仓数量</small
              ><strong>{{ holdingNumber(row.quantity) }} 股</strong></span
            >
            <span
              ><small class="stock-column-label">持有区间</small
              ><strong>{{
                row.rounds.length > 1 ? "多轮累计" : `${row.holdingDays} 天`
              }}</strong
              ><small
                >{{ row.openedOn }} ~ {{ row.closedOn
                }}<template v-if="row.rounds.length > 1">
                  · {{ row.rounds.length }} 轮</template
                ></small
              ></span
            >
            <span
              ><small class="stock-column-label">渠道</small
              ><strong>{{ row.channelLabel }}</strong></span
            >
            <span :class="stockTone(row.profit)"
              ><small class="stock-column-label">已实现盈亏</small
              ><strong>{{ signed(row.profit) }}</strong
              ><small :class="stockTone(row.profit)">{{
                percent(row.profitRate)
              }}</small></span
            >
            <span class="stock-chevron" aria-hidden="true">›</span>
          </button>
        </section>
      </div>
      <StockSyncStatus v-if="read.data" :book="read.data" />
    </div>
  </section>
  <template v-if="read.data">
    <LedgerDialog
      v-if="selected && appMode"
      class="stock-detail-dialog m-stock-sheet"
      :title="detail?.instrument.name ?? '持仓详情'"
      :caption="
        detail
          ? `${detail.instrument.market} ${detail.instrument.code} · ${account.name}`
          : account.name
      "
      :show-write-status="false"
      @close="selected = ''"
    >
      <div class="lp-dialog-body m-sheet-body">
        <p v-if="read.error" class="lp-error" role="alert">
          {{ errorText(read.error) }}
        </p>
        <template v-if="detail">
          <section class="m-stock-head-card" aria-label="持仓核心数据">
            <div class="m-stock-head-row">
              <div>
                <span class="m-kv-label"
                  >持仓市值 ({{ detail.instrument.currency }})</span
                >
                <strong class="m-stock-big-val">{{
                  maskMoney(wholeMoney(detail.market_value))
                }}</strong>
                <span
                  v-if="detail.instrument.currency !== account.currency"
                  class="m-holding-fx"
                  :class="{
                    'is-missing': detail.account_market_value === null,
                  }"
                >
                  <template v-if="detail.account_market_value !== null"
                    >≈
                    {{ maskMoney(wholeMoney(detail.account_market_value)) }}
                    {{ account.currency }}</template
                  >
                  <template v-else>{{ accountCurrencyName }}估值暂缺</template>
                </span>
              </div>
              <div class="m-stock-quote-box">
                <span class="m-kv-label">最新价</span>
                <strong>{{ holdingNumber(detail.price) }}</strong>
                <span v-if="detail.weight !== null" class="m-weight-chip"
                  >仓位 {{ formatPositionWeight(detail.weight).text }}</span
                >
              </div>
            </div>
            <div class="m-stock-pnl-pair">
              <div class="m-stock-pnl-item">
                <span class="m-kv-label">持仓盈亏</span>
                <strong :class="stockTone(detail.metrics.profit)">{{
                  maskMoney(signedWholeMoney(detail.metrics.profit))
                }}</strong>
                <em
                  class="m-holding-rate-pill"
                  :class="stockTone(detail.metrics.profit_rate)"
                  >{{ signedRateText(detail.metrics.profit_rate) }}</em
                >
              </div>
              <div class="m-stock-pnl-item">
                <span class="m-kv-label">个股累计盈亏</span>
                <strong :class="stockTone(detail.metrics.total_profit)">{{
                  maskMoney(signedWholeMoney(detail.metrics.total_profit))
                }}</strong>
                <em
                  class="m-holding-rate-pill"
                  :class="stockTone(detail.metrics.total_rate)"
                  >{{ signedRateText(detail.metrics.total_rate) }}</em
                >
              </div>
            </div>
          </section>

          <section class="m-kv-grid" aria-label="成本与数量">
            <div class="m-kv-cell">
              <span>持仓数量</span>
              <strong>{{ holdingNumber(detail.quantity) }} 股</strong>
            </div>
            <div class="m-kv-cell">
              <span>持仓成本</span>
              <strong>{{ holdingMoney(detail.metrics.cost) }}</strong>
            </div>
            <div class="m-kv-cell">
              <span>摊薄成本</span>
              <strong>{{ holdingMoney(detail.metrics.diluted_cost) }}</strong>
            </div>
            <div class="m-kv-cell">
              <span>累计分红</span>
              <strong>{{
                maskMoney(holdingNumber(detail.metrics.dividends, 2))
              }}</strong>
            </div>
            <div class="m-kv-cell">
              <span>累计手续费</span>
              <strong>{{
                maskMoney(holdingNumber(detail.metrics.fees, 2))
              }}</strong>
            </div>
            <div v-if="/[1-9]/.test(detail.metrics.tax)" class="m-kv-cell">
              <span>已扣红利税</span>
              <strong>{{
                maskMoney(holdingNumber(detail.metrics.tax, 2))
              }}</strong>
            </div>
          </section>

          <div v-if="detail.channels.length" class="m-channel-pills">
            <span class="m-kv-label">持仓渠道</span>
            <div class="m-channel-pill-row">
              <span
                v-for="row in detail.channels"
                :key="row.channel"
                class="m-channel-pill"
              >
                {{ row.channel || "未分渠道" }}
                <b>{{ holdingNumber(row.quantity) }} 股</b>
              </span>
            </div>
          </div>

          <p
            v-if="detail.instrument.currency !== account.currency && detail.fx"
            class="m-fx-note"
          >
            参考汇率 1 {{ detail.fx.base }} =
            {{ holdingNumber(detail.fx.rate, 4) }} {{ detail.fx.quote }}（{{
              detail.fx.date
            }}）
          </p>

          <section class="m-trade-section" aria-label="交易与分红记录">
            <h3 class="m-sheet-subtitle">交易与分红</h3>
            <p v-if="!entries.length" class="m-empty-inline">尚无交易记录。</p>
            <div v-else class="m-trade-list">
              <div
                v-for="e in entries.slice(0, limit)"
                :key="e.id"
                class="m-trade-item"
                :class="{ 'is-voided': e.voided }"
              >
                <div class="m-trade-left">
                  <span class="m-trade-top">
                    <span class="m-trade-badge" :class="`is-${e.kind}`">{{
                      e.subscription ? "申购" : stockLabels[e.kind]
                    }}</span>
                    <span class="m-trade-date">{{ e.date }}</span>
                    <span v-if="e.channel" class="m-record-channel">{{
                      e.channel
                    }}</span>
                  </span>
                  <span class="m-trade-desc">
                    <template v-if="e.kind !== 'dividend' && e.kind !== 'tax'">
                      {{ holdingNumber(e.quantity) }}
                      {{ e.subscription ? "份" : "股" }} ×
                      {{ holdingNumber(e.price) }}
                      <template v-if="/[1-9]/.test(e.fee)">
                        · 费 {{ holdingNumber(e.fee, 2) }}</template
                      >
                    </template>
                    <template v-else-if="e.kind === 'tax'">
                      股息红利税扣款
                    </template>
                    <template v-else>{{ dividendDescription(e) }}</template>
                  </span>
                </div>
                <div class="m-trade-right">
                  <strong>
                    {{ e.kind === "tax" ? "−" : ""
                    }}{{ maskMoney(holdingNumber(e.amount, 2)) }}
                  </strong>
                  <span>{{ detail.instrument.currency }}</span>
                </div>
                <StockDividendChannels
                  v-if="e.event && !e.voided && !e.override"
                  :event="e.event"
                  :parts="read.data?.dividend_channels?.[e.id]"
                />
              </div>
              <button
                v-if="entries.length > limit"
                type="button"
                class="m-load-more"
                @click="limit += 30"
              >
                查看更多（剩余 {{ entries.length - limit }} 条）
              </button>
            </div>
          </section>
        </template>
        <p v-else class="m-empty-inline">该持仓已移除。</p>
      </div>
    </LedgerDialog>
    <LedgerDialog
      v-else-if="selected"
      class="stock-detail-dialog"
      :title="detail?.instrument.name ?? '持仓详情'"
      :caption="
        detail
          ? `${account.name} · ${detail.instrument.code}.${detail.instrument.market}`
          : account.name
      "
      :show-write-status="false"
      @close="selected = ''"
    >
      <template #title-extra>
        <template v-if="detail">
          <span class="stock-quote" role="group" aria-label="最新价">
            <span class="stock-quote-label">最新价</span>
            <strong>{{ holdingNumber(detail.price) }}</strong>
            <span>{{ detail.instrument.currency }}</span>
          </span>
          <small v-if="!detail.quote" class="stock-quote-status">{{
            detail.quantity === "0.000000" ? "已清仓" : "行情暂不可用"
          }}</small>
        </template>
      </template>
      <div class="lp-dialog-body">
        <p v-if="read.error" class="lp-error" role="alert">
          {{ errorText(read.error) }}
        </p>
        <template v-if="detail">
          <section class="stock-overview" aria-label="持仓概览">
            <div class="stock-metrics">
              <div class="stock-market-value">
                <span class="stock-metric-label">持仓市值</span>
                <strong
                  >{{ holdingMoney(detail.market_value) }}
                  <small class="stock-value-currency">{{
                    detail.instrument.currency
                  }}</small></strong
                >
                <small
                  v-if="detail.instrument.currency !== account.currency"
                  class="stock-value-converted"
                  :class="{
                    'stock-value-unavailable':
                      detail.account_market_value === null,
                  }"
                  ><template v-if="detail.account_market_value !== null"
                    >≈ {{ holdingMoney(detail.account_market_value) }}
                    {{ account.currency }}</template
                  ><template v-else
                    >{{ accountCurrencyName }}估值暂缺</template
                  ></small
                >
                <span v-if="detail.weight !== null" class="stock-metric-note"
                  >仓位 {{ detail.weight }}%</span
                >
              </div>
              <div>
                <span class="stock-metric-label"
                  >持仓盈亏
                  <small>{{ detail.instrument.currency }}</small></span
                >
                <strong :class="stockTone(detail.metrics.profit)">{{
                  signed(detail.metrics.profit)
                }}</strong>
                <span class="stock-metric-note"
                  >持仓盈亏率
                  <b :class="stockTone(detail.metrics.profit_rate)">{{
                    percent(detail.metrics.profit_rate)
                  }}</b></span
                >
              </div>
              <div class="stock-lifetime">
                <span class="stock-metric-label"
                  >个股累计盈亏
                  <small>{{ detail.instrument.currency }}</small></span
                >
                <strong :class="stockTone(detail.metrics.total_profit)">{{
                  signed(detail.metrics.total_profit)
                }}</strong>
                <span class="stock-metric-note"
                  >累计收益率
                  <b :class="stockTone(detail.metrics.total_rate)">{{
                    percent(detail.metrics.total_rate)
                  }}</b></span
                >
              </div>
            </div>
            <p
              v-if="
                detail.instrument.currency !== account.currency && detail.fx
              "
              class="stock-detail-fx"
            >
              参考汇率 1 {{ detail.fx.base }} =
              {{ holdingNumber(detail.fx.rate, 4) }} {{ detail.fx.quote }}
              <span>汇率日期 {{ detail.fx.date }}</span>
              <span
                >来源：{{
                  detail.fx.source.startsWith("Tencent/spot/")
                    ? "腾讯即期汇率"
                    : detail.fx.source
                }}</span
              >
            </p>
            <div class="stock-position-facts">
              <div>
                <span>持仓数量</span>
                <strong>{{ holdingNumber(detail.quantity) }}</strong>
                <small>股</small>
              </div>
              <div>
                <span>持仓成本</span>
                <strong>{{ holdingMoney(detail.metrics.cost) }}</strong>
                <small>{{ detail.instrument.currency }}/股</small>
              </div>
              <div>
                <span>摊薄成本</span>
                <strong>{{ holdingMoney(detail.metrics.diluted_cost) }}</strong>
                <small>{{ detail.instrument.currency }}/股</small>
              </div>
            </div>
            <div v-if="detail.channels.length" class="stock-channels">
              <span class="stock-channels-label">持仓渠道</span>
              <ul class="stock-channel-list">
                <li
                  v-for="row in detail.channels"
                  :key="row.channel"
                  class="stock-channel-chip"
                >
                  <span>{{ row.channel || "未标注渠道" }}</span>
                  <strong>{{ holdingNumber(row.quantity) }} 股</strong>
                </li>
              </ul>
            </div>
            <div class="stock-dividend-summary">
              <span class="stock-dividend-earned"
                >累计分红 {{ holdingNumber(detail.metrics.dividends, 2) }}
                {{ detail.instrument.currency }}</span
              ><span v-if="/[1-9]/.test(detail.metrics.tax)"
                >已扣红利税 {{ holdingNumber(detail.metrics.tax, 2) }}
                {{ detail.instrument.currency }}</span
              ><span v-if="/[1-9]/.test(detail.metrics.pending_dividend)"
                >其中待到账 / 待补汇率
                {{ holdingNumber(detail.metrics.pending_dividend, 2) }}
                {{ detail.instrument.currency }}</span
              ><span
                >累计手续费 {{ holdingNumber(detail.metrics.fees, 2) }}
                {{ detail.instrument.currency }}</span
              >
            </div>
          </section>
          <p v-if="detail.opening" class="lp-reference stock-opening">
            这条旧持仓只有股数，补上买入日期和价格后即可计算成本。<button
              :disabled="locked || read.loading || !!read.error"
              @click="open('opening', detail)"
            >
              补录初始买入</button
            ><button
              class="lp-text-button"
              :disabled="locked || read.loading || !!read.error"
              @click="open('clear_opening', detail)"
            >
              移除旧持仓
            </button>
          </p>
          <div class="stock-trades-heading">
            <h3>买卖与分红记录</h3>
            <div class="stock-actions">
              <button
                :disabled="locked || read.loading || !!read.error"
                @click="open('buy', detail)"
              >
                ＋ 加仓</button
              ><button
                :disabled="
                  locked ||
                  read.loading ||
                  !!read.error ||
                  !/[1-9]/.test(detail.quantity)
                "
                @click="open('sell', detail)"
              >
                － 减仓</button
              ><button
                :disabled="locked || read.loading || !!read.error"
                @click="open('dividend', detail)"
              >
                记录分红
              </button>
            </div>
          </div>
          <p v-if="!entries.length" class="lp-empty">尚无交易记录。</p>
          <div v-else class="stock-trades">
            <article
              v-for="e in entries.slice(0, limit)"
              :key="e.id"
              class="stock-trade-row"
              :class="[`stock-trade-${e.kind}`, { 'stock-voided': e.voided }]"
            >
              <div class="stock-trade-type">
                <strong class="stock-trade-badge">{{
                  e.subscription ? "申购" : stockLabels[e.kind]
                }}</strong>
                <small>{{ e.date }}</small
                ><small v-if="e.channel" class="stock-channel">{{
                  e.channel
                }}</small
                ><small v-if="e.voided">已删除</small>
              </div>
              <div class="stock-trade-values">
                <template v-if="e.kind !== 'dividend' && e.kind !== 'tax'"
                  ><strong
                    >{{ holdingNumber(e.quantity) }}
                    {{ e.subscription ? "份" : "股" }} ×
                    {{ holdingNumber(e.price) }}</strong
                  ><small>手续费 {{ holdingNumber(e.fee, 2) }}</small></template
                ><template v-else
                  ><strong>{{
                    e.kind === "tax" ? "股息红利税扣款" : dividendDescription(e)
                  }}</strong></template
                ><small v-if="e.note && !e.event">{{ e.note }}</small
                ><small
                  v-if="
                    detail.instrument.currency !== account.currency &&
                    /[1-9]/.test(e.fx)
                  "
                  >结算汇率 {{ holdingNumber(e.fx)
                  }}<template v-if="e.settlement_fx">
                    · {{ e.settlement_fx.date }}</template
                  ></small
                >
              </div>
              <div class="stock-trade-total">
                <strong class="stock-trade-amount"
                  >{{ e.kind === "tax" ? "−" : ""
                  }}{{ holdingNumber(e.amount, 2) }}
                  <small>{{ detail.instrument.currency }}</small></strong
                >
                <small v-if="e.kind === 'buy'">{{
                  e.subscription ? "申购实扣" : "买入支出"
                }}</small>
                <small v-else-if="e.kind === 'sell'">卖出净回款</small>
                <div v-if="!e.voided" class="stock-row-actions">
                  <button
                    v-if="!e.subscription"
                    class="lp-text-button"
                    :disabled="locked || read.loading || !!read.error"
                    @click="open(e.kind, detail, e)"
                    :aria-label="`修改${e.date}${stockLabels[e.kind]}记录`"
                  >
                    修改</button
                  ><button
                    class="lp-text-button"
                    :disabled="locked || read.loading || !!read.error"
                    @click="open('void', detail, e)"
                    :aria-label="`删除${e.date}${stockLabels[e.kind]}记录`"
                  >
                    删除
                  </button>
                </div>
              </div>
              <StockDividendChannels
                v-if="e.event && !e.voided && !e.override"
                :event="e.event"
                :parts="read.data?.dividend_channels?.[e.id]"
              />
            </article>
            <button
              v-if="entries.length > limit"
              class="stock-load-more"
              @click="limit += 30"
            >
              查看更多记录（{{ entries.length - limit }}）
            </button>
          </div>
          <label class="stock-show-voided"
            ><input type="checkbox" v-model="showVoided" />显示已删除记录</label
          >
          <details class="stock-method">
            <summary>成本与收益如何计算</summary>
            <p>
              本轮指最近一次清仓后的持有周期。持仓成本 = 本轮累计买入支出 ÷
              本轮累计买入股数；摊薄成本 =（本轮买入支出 − 卖出净回款 −
              应得分红）÷ 当前股数。
            </p>
            <p>
              持仓盈亏 =（现价 − 持仓成本）×
              当前股数；持仓盈亏率以当前持仓的成本金额为分母。累计盈亏 = 市值 +
              历史卖出净回款 + 历史应得分红 −
              历史买入支出；累计收益率以全部买入支出为分母。金额包含已录入手续费。
            </p>
            <p>
              自动现金分红按取得资格时的股数计算，除息日记录应得金额，派息日增加现金。默认使用公告金额，可手工更正。以上均为单股原币口径。
            </p>
          </details>
        </template>
        <p v-else class="lp-empty">
          该持仓已移除。<button @click="selected = ''">返回列表</button>
        </p>
        <StockSyncStatus :book="read.data" />
      </div>
    </LedgerDialog>
    <StockClosedDetail
      v-if="closedDetail"
      :group="closedDetail"
      :account-currency="account.currency"
      @close="selectedClosed = ''"
    />
  </template>
  <StockTradeDialog
    v-if="editor"
    :account="account"
    :book="editor.book"
    :mode="editor.mode"
    :item="editor.item"
    :entry="editor.entry"
    @close="editor = undefined"
    @saved="saved"
  />
</template>
