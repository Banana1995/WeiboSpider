<script setup lang="ts">
import LedgerDate from "./LedgerDate.vue";
import { computed, nextTick, reactive, ref, watch } from "vue";
import {
  errorText,
  LedgerError,
  query,
  request,
  requestConditional,
  type Account,
} from "./ledger";
import type { EffectiveSummary } from "./accountRecords";
import {
  returnPercent,
  returnReasons,
  returnSourceNotes,
  returnWarnings,
  type ReturnMetric,
} from "./ledgerReturns";
import {
  money,
  signedWholeMoney,
  singleValuationEvidence,
  todayShanghai,
  validDay,
  wholeMoney,
  type AnalysisBasis,
} from "./ledgerView";
import { useLedgerRead } from "./useLedgerRead";
import { useLedgerCachedRead } from "./useLedgerCachedRead";
import {
  accountBasisRequest,
  accountSummaryRequest,
  defaultBenchmarks,
  peekBenchmark,
  readBenchmark,
} from "./ledgerCachedRequests";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import LedgerReturnChart from "./LedgerReturnChart.vue";
import LedgerAnnualReturns from "./LedgerAnnualReturns.vue";
import LedgerPortfolioContributions from "./LedgerPortfolioContributions.vue";
import LedgerDialog from "./LedgerDialog.vue";
import {
  validatePortfolioBasis,
  type Portfolio,
  type PortfolioBasis,
} from "./ledgerPortfolios";
import { portfolioMemberColor } from "./portfolioContributionChart";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";
import {
  formatMobileCompactMoney,
  formatMobileUnitHint,
  signedMetricPercent,
} from "./mobileFormat";
import {
  accountEncoding,
  benchmarkDash,
  benchmarkDefinitions,
  benchmarkEncodings,
  benchmarkLookbackFrom,
  type Benchmark,
  type BenchmarkCode,
} from "./ledgerBenchmark";

export interface OverviewHeroMetrics {
  view: "personal" | "manager";
  latestAssets: string | null | undefined;
  profit: ReturnMetric | undefined;
  rate: ReturnMetric | undefined;
  annual: ReturnMetric | undefined;
  effectiveFrom: string;
  effectiveTo: string;
  loading: boolean;
}

const props = defineProps<{
  account: Pick<Account, "id" | "name" | "currency"> & {
    opening_date?: string;
  };
  portfolio?: Portfolio;
  refreshKey: number;
  embedded?: boolean;
  externalView?: "personal" | "manager";
}>();
const emit = defineEmits<{
  locate: [event: { id: string; date: string; accountId: string }];
  account: [id: string];
  ready: [id: string];
  loading: [id: string];
  "update:view": [view: "personal" | "manager"];
  metrics: [metrics: OverviewHeroMetrics];
}>();

type BenchmarkRead = {
  data?: Benchmark;
  error: string;
  loading: boolean;
  clear: () => void;
  load: (read: (signal: AbortSignal) => Promise<Benchmark>) => Promise<void>;
};
const { locked, accountCache, benchmarkCache, cacheEpoch } =
  useLedgerWorkspace();
const summary = reactive(useLedgerCachedRead<EffectiveSummary>(accountCache));
const basis = reactive(useLedgerCachedRead<AnalysisBasis>(accountCache));
const portfolioData = computed(() =>
  props.portfolio ? (basis.data as PortfolioBasis | undefined) : undefined,
);
const section = ref<"overall" | "members">("overall");
const titleID = computed(() =>
  props.portfolio ? `portfolio-income-${props.account.id}` : "income-title",
);
const annualOpened = ref(false);
const basisDetails = ref<HTMLDetailsElement>();
const fxSheetOpen = ref(false);
const basisSheetOpen = ref(false);
const portfolioBarSegments = computed(() =>
  (portfolioData.value?.members ?? [])
    .map((m, index) => {
      const share =
        m.asset_share.percentage !== null
          ? Number(m.asset_share.percentage)
          : m.asset_share.value !== null
            ? Number(m.asset_share.value) * 100
            : 0;
      return {
        id: m.account_id,
        name: m.name,
        share: Number.isFinite(share) && share > 0 ? share : 0,
        color: portfolioMemberColor(index),
      };
    })
    .filter((seg) => seg.share > 0),
);
const entryPage = ref(0);
const entryRows = computed(
  () =>
    portfolioData.value?.entries.slice(
      entryPage.value * 20,
      (entryPage.value + 1) * 20,
    ) ?? [],
);
const benchmarkReads = Object.fromEntries(
  benchmarkDefinitions.map((definition) => [
    definition.code,
    reactive(useLedgerRead<Benchmark>()),
  ]),
) as unknown as Record<BenchmarkCode, BenchmarkRead>;
const selectedBenchmarks = ref<BenchmarkCode[]>([...defaultBenchmarks]);
const showFlowIn = ref(false);
const showFlowOut = ref(false);
const benchmarkRanges = new Map<BenchmarkCode, string>();
const range = ref("all");
const today = ref(todayShanghai());
const customFrom = ref("");
const customTo = ref(today.value);
const view = ref<"personal" | "manager">(props.externalView ?? "personal");
watch(
  () => props.externalView,
  (next) => {
    if (next && next !== view.value) view.value = next;
  },
);
watch(view, (next) => {
  if (props.externalView !== undefined && next !== props.externalView) {
    emit("update:view", next);
  }
});
const chartMode = ref<"rate" | "profit" | "assets">("rate");
const bounds = computed(() => {
  const year = today.value.slice(0, 4);
  const start = new Date(`${today.value}T00:00:00Z`);
  const year1 = new Date(start);
  year1.setUTCFullYear(year1.getUTCFullYear() - 1);
  return range.value === "year"
    ? { from: `${year}-01-01`, to: today.value }
    : range.value === "year1"
      ? { from: year1.toISOString().slice(0, 10), to: today.value }
      : range.value === "custom"
        ? { from: customFrom.value, to: customTo.value }
        : { from: "", to: today.value };
});
const rangeError = computed(() => {
  const { from, to } = bounds.value;
  return (!from && range.value === "custom") ||
    (from && !validDay(from)) ||
    !validDay(to) ||
    from > to ||
    to > today.value
    ? "请选择有效的收益起止日期，结束日期不能晚于北京时间今天。"
    : "";
});
const result = computed(() => basis.data?.returns);
const singleValuation = computed(() =>
  !props.portfolio && range.value === "all" && basis.data
    ? singleValuationEvidence(basis.data)
    : null,
);
const rate = computed(() =>
  view.value === "personal" ? result.value?.modified_dietz : result.value?.twr,
);
const annual = computed(() =>
  view.value === "personal" ? result.value?.xirr : result.value?.twr_annualized,
);
const metricKey = computed(() =>
  chartMode.value === "profit"
    ? "profit"
    : view.value === "personal"
      ? "modified_dietz"
      : "twr",
);
const metricText = (m?: ReturnMetric, amount = false) =>
  !m || m.value === null
    ? "—"
    : amount
      ? money(m.value)
      : returnPercent(m.value, m.percentage);
const mobileMetricTone = (m?: ReturnMetric) =>
  !m || m.value === null
    ? ""
    : m.value.startsWith("-")
      ? "stock-loss"
      : /[1-9]/.test(m.value)
        ? "stock-gain"
        : "";
const mobileHeroTone = (m?: ReturnMetric) =>
  !m || m.value === null
    ? ""
    : m.value.startsWith("-")
      ? "m-hero-down"
      : /[1-9]/.test(m.value)
        ? "m-hero-up"
        : "";
const portfolioAssetsHint = computed(() =>
  formatMobileUnitHint(result.value?.closing?.assets, false),
);
const statusText = (m?: ReturnMetric) =>
  !m
    ? "等待数据"
    : m.status === "reference"
      ? "仅供参考"
      : m.status === "unavailable"
        ? `不可计算：${returnReasons[m.reason] ?? "暂不可计算"}`
        : "可计算";
const effectiveRange = computed(() =>
  result.value?.effective_from &&
  result.value?.effective_to &&
  result.value.effective_from <= result.value.effective_to
    ? `${result.value.effective_from} 至 ${result.value.effective_to}`
    : "尚无可计算区间",
);
const selectedDefinitions = computed(() =>
  benchmarkDefinitions.filter((definition) =>
    selectedBenchmarks.value.includes(definition.code),
  ),
);
const activeBenchmarks = computed(() =>
  selectedDefinitions.value
    .map((definition) => benchmarkReads[definition.code].data)
    .filter((benchmark): benchmark is Benchmark => !!benchmark),
);
const benchmarkErrors = computed(() =>
  selectedDefinitions.value
    .filter((definition) => benchmarkReads[definition.code].error)
    .map((definition) => ({
      code: definition.code,
      name: definition.name,
      error: benchmarkReads[definition.code].error,
    })),
);
const warningLabels: Record<string, string> = {
  twr_estimated_assets: returnWarnings.twr_estimated_assets!,
  sampled_valuation_not_daily_close:
    "自动估值是保存时的参考报价，不保证为当天收盘价。",
  short_period_extrapolation: "不足一年的年化会放大短期波动，不代表未来收益。",
};
const warnings = computed(() => [
  ...new Set([
    ...[result.value?.profit, rate.value, annual.value]
      .filter((m) => m?.status === "unavailable")
      .map((m) => returnReasons[m!.reason] ?? "当前指标暂不可计算"),
    ...(result.value?.warnings ?? [])
      .filter(
        (w) =>
          w !== "twr_estimated_assets" &&
          w !== "portfolio_carried_assets" &&
          w !== "carried_assets_unchanged",
      )
      .map((w) => warningLabels[w] ?? "当前结果仅供参考"),
  ]),
]);
const mobileWarnings = computed(() => [
  ...new Set([
    ...[result.value?.profit, rate.value, annual.value]
      .filter((m) => m?.status === "unavailable")
      .map((m) => returnReasons[m!.reason] ?? "当前指标暂不可计算"),
    ...(result.value?.warnings ?? [])
      .filter(
        (w) =>
          w !== "twr_estimated_assets" &&
          w !== "portfolio_carried_assets" &&
          w !== "carried_assets_unchanged" &&
          w !== "sampled_valuation_not_daily_close",
      )
      .map((w) => warningLabels[w] ?? "当前结果仅供参考"),
  ]),
]);
const samples = computed(() => {
  if (chartMode.value === "assets") {
    const points = new Map(
      (basis.data?.points ?? [])
        .filter((p) => p.selected)
        .map((p) => [p.date, p]),
    );
    if (result.value?.opening)
      points.set(result.value.effective_from, {
        ...result.value.opening,
        date: result.value.effective_from,
      });
    return [...points.values()]
      .sort((a, b) => a.date.localeCompare(b.date))
      .map((p) => ({
        date: p.date,
        value: p.assets === null ? null : Number(p.assets),
        text: appMode
          ? maskMoney(formatMobileCompactMoney(p.assets, false))
          : money(p.assets),
        note: "",
      }));
  }
  const notes = result.value
    ? returnSourceNotes(
        result.value,
        basis.data?.points ?? [],
        metricKey.value,
        props.account.currency,
      )
    : new Map<string, string>();
  return (result.value?.curve ?? []).map((p) => {
    const metric = p[metricKey.value];
    const text = appMode
      ? chartMode.value === "profit"
        ? metric.value === null
          ? "—"
          : maskMoney(formatMobileCompactMoney(metric.value, true))
        : signedMetricPercent(metric)
      : metricText(metric, chartMode.value === "profit");
    return {
      date: p.date,
      value: metric.value === null ? null : Number(metric.value),
      text,
      note: notes.get(p.record_id) ?? "",
    };
  });
});
const plottedSamples = computed(() =>
  samples.value.filter((p) => p.value !== null),
);
const flows = computed(() => {
  if (portfolioData.value)
    return portfolioData.value.entries
      .filter(
        (e) =>
          /[1-9]/.test(e.amount) &&
          (!appMode || chartMode.value === "profit" || e.kind !== "opening"),
      )
      .map((e) => {
        const rawAbs = e.amount.replace(/^-/, "");
        return {
          id: e.id,
          date: e.date,
          amount: appMode
            ? maskMoney(formatMobileCompactMoney(rawAbs, false))
            : money(rawAbs),
          direction: e.amount.startsWith("-")
            ? ("out" as const)
            : ("in" as const),
          label: e.kind === "opening" ? "期初资产带入" : undefined,
        };
      });
  const rows: {
    id: string;
    date: string;
    amount: string;
    direction: "in" | "out";
  }[] = [];
  const from = result.value?.effective_from ?? "";
  const to = result.value?.effective_to ?? "";
  for (const p of basis.data?.points ?? []) {
    if (
      p.flow === null ||
      !/[1-9]/.test(p.flow) ||
      (!p.record && !p.record_id) ||
      p.date < from ||
      p.date > to
    )
      continue;
    const rawAbs = p.flow.replace(/^-/, "");
    rows.push({
      id: p.record?.id ?? p.record_id,
      date: p.date,
      amount: appMode
        ? maskMoney(formatMobileCompactMoney(rawAbs, false))
        : money(rawAbs),
      direction: p.flow.startsWith("-") ? "out" : "in",
    });
  }
  return rows;
});
const hasInFlows = computed(() =>
  flows.value.some((f) => f.direction === "in"),
);
const hasOutFlows = computed(() =>
  flows.value.some((f) => f.direction === "out"),
);
const visibleMobileFlows = computed(() =>
  flows.value.filter(
    (f) =>
      (f.direction === "in" && showFlowIn.value) ||
      (f.direction === "out" && showFlowOut.value),
  ),
);
async function locateFromBasisSheet(entry: { id: string; date: string }) {
  basisSheetOpen.value = false;
  await nextTick();
  locate(entry);
}
function locate(event: { id: string; date: string }) {
  if (props.portfolio) {
    const entry = portfolioData.value?.entries.find((e) => e.id === event.id);
    if (!entry) return;
    if (entry.record_id) {
      emit("locate", {
        id: entry.record_id,
        date: entry.date,
        accountId: entry.account_id,
      });
    } else {
      entryPage.value = Math.floor(
        portfolioData.value!.entries.indexOf(entry) / 20,
      );
      if (basisDetails.value) basisDetails.value.open = true;
      void nextTick(() =>
        document
          .getElementById(`portfolio-entry-${entry.id}`)
          ?.scrollIntoView?.({ block: "center" }),
      );
    }
    return;
  }
  emit("locate", { ...event, accountId: props.account.id });
}
const memberNames = computed(
  () =>
    new Map(
      portfolioData.value?.members.map((m) => [m.account_id, m.name]) ?? [],
    ),
);
const joinMarkers = computed(() =>
  portfolioData.value?.members
    .filter(
      (m) =>
        m.first_date &&
        m.first_date >= (result.value?.effective_from ?? "") &&
        m.first_date <= (result.value?.effective_to ?? ""),
    )
    .map((m) => ({
      date: m.first_date,
      text: `${m.name} 开始计入，初始资产 ${money(m.initial_assets)} ${props.account.currency}`,
    })),
);
function isBenchmarkSelected(code: BenchmarkCode) {
  return selectedBenchmarks.value.includes(code);
}
function toggleBenchmark(code: BenchmarkCode) {
  selectedBenchmarks.value = isBenchmarkSelected(code)
    ? selectedBenchmarks.value.filter((selected) => selected !== code)
    : [...selectedBenchmarks.value, code];
}
function loadBenchmark(code: BenchmarkCode, force = false) {
  const read = benchmarkReads[code];
  const r = result.value;
  if (!isBenchmarkSelected(code) || !r?.effective_from || !r.effective_to)
    return;
  const from = benchmarkLookbackFrom(r.effective_from);
  const to = r.effective_to;
  const key = `${from}|${to}`;
  if (
    benchmarkRanges.get(code) === key &&
    (read.data || read.loading || read.error)
  )
    return;
  read.clear();
  benchmarkRanges.set(code, key);
  if (!force) read.data = peekBenchmark(benchmarkCache, code, from, to);
  if (!read.data)
    void read.load((signal) =>
      readBenchmark(benchmarkCache, code, from, to, signal, force),
    );
}
function retryBenchmark(code: BenchmarkCode) {
  benchmarkRanges.delete(code);
  loadBenchmark(code, true);
}
function loadBenchmarks() {
  for (const definition of benchmarkDefinitions) loadBenchmark(definition.code);
}
function loadAnalysis() {
  basis.clear();
  entryPage.value = 0;
  if (rangeError.value || locked.value) return;
  const a = props.account,
    { from, to } = bounds.value;
  emit("loading", a.id);
  if (props.portfolio) {
    const portfolio = props.portfolio;
    const path = `/portfolios/${encodeURIComponent(a.id)}/analysis-basis${query({ from, to })}`;
    void basis.load({
      key: `portfolio|${portfolio.id}|${portfolio.version}|${portfolio.currency}|${from}|${to}`,
      read: async (signal) =>
        validatePortfolioBasis(
          await request<PortfolioBasis>(path, { signal }),
          portfolio,
          from,
          to,
        ),
      readConditional: async (signal, etag) => {
        const res = await requestConditional<PortfolioBasis>(path, {
          signal,
          etag,
        });
        if (res.notModified) return res;
        return {
          notModified: false,
          data: validatePortfolioBasis(res.data, portfolio, from, to),
          etag: res.etag,
        };
      },
    });
    return;
  }
  void basis.load(accountBasisRequest(a, from, to)).then(() => {
    if (
      props.account.id === a.id &&
      bounds.value.from === from &&
      bounds.value.to === to &&
      basis.data &&
      !basis.loading &&
      !basis.error
    )
      emit("ready", a.id);
  });
}
function loadSummary() {
  summary.clear();
  if (props.portfolio || locked.value) return;
  void summary.load(accountSummaryRequest(props.account));
}
watch(
  () => props.account.id,
  () => {
    range.value = "all";
    today.value = todayShanghai();
    customFrom.value = "";
    customTo.value = today.value;
    selectedBenchmarks.value = [...defaultBenchmarks];
    showFlowIn.value = false;
    showFlowOut.value = false;
    benchmarkRanges.clear();
    for (const definition of benchmarkDefinitions)
      benchmarkReads[definition.code].clear();
    loadSummary();
    loadAnalysis();
  },
  { immediate: true },
);
watch(bounds, loadAnalysis);
watch(
  () => props.portfolio?.version,
  () => {
    if (props.portfolio) loadAnalysis();
  },
);
watch(
  [
    () => props.account.id,
    () => selectedBenchmarks.value.join(","),
    () => result.value?.effective_from,
    () => result.value?.effective_to,
  ],
  loadBenchmarks,
  { immediate: true },
);
watch(benchmarkErrors, (errors, _, onCleanup) => {
  if (!errors.length) return;
  // Only an unavailable curve polls locally while the independent worker
  // warms the DB; ordinary chart reads never contact market sources.
  const timer = setInterval(() => {
    for (const item of errors) retryBenchmark(item.code);
  }, 15000);
  onCleanup(() => clearInterval(timer));
});
watch(
  () => ({
    view: view.value,
    latestAssets: summary.data?.latest_assets,
    profit: result.value?.profit,
    rate: rate.value,
    annual: annual.value,
    effectiveFrom: result.value?.effective_from ?? "",
    effectiveTo: result.value?.effective_to ?? "",
    loading: basis.loading,
  }),
  (payload) => {
    if (props.embedded && !props.portfolio) emit("metrics", payload);
  },
  { immediate: true, deep: true },
);
watch([() => props.refreshKey, cacheEpoch], () => {
  today.value = todayShanghai();
  benchmarkRanges.clear();
  for (const definition of benchmarkDefinitions)
    benchmarkReads[definition.code].clear();
  loadSummary();
  loadAnalysis();
  loadBenchmarks();
});
</script>

<template>
  <template v-if="appMode && !portfolio">
    <section
      class="lp-income m-returns-card"
      :class="{ 'm-returns-embedded': embedded }"
      :aria-labelledby="titleID"
    >
      <div class="m-returns-card-head">
        <div class="m-chart-title-wrap">
          <h2 :id="titleID" class="m-card-heading">收益走势</h2>
          <span class="m-returns-range">{{
            singleValuation
              ? `估值日 ${singleValuation.date}`
              : result?.effective_from && result?.effective_to
                ? `${result.effective_from} ~ ${result.effective_to}`
                : "暂无可计算区间"
          }}</span>
        </div>
        <div class="m-mode-pills" role="group" aria-label="收益视角">
          <button
            type="button"
            class="m-mode-pill"
            :aria-pressed="view === 'personal'"
            @click="view = 'personal'"
          >
            个人
          </button>
          <button
            type="button"
            class="m-mode-pill"
            :aria-pressed="view === 'manager'"
            @click="view = 'manager'"
          >
            经理
          </button>
        </div>
      </div>

      <div
        v-if="!embedded && summary.data?.latest_assets != null"
        class="m-returns-sub"
      >
        <div class="lp-assets">
          <span>账本总资产 ({{ account.currency }})</span>
          <strong>{{
            maskMoney(wholeMoney(summary.data?.latest_assets))
          }}</strong>
        </div>
        <div>
          <span>区间收益 ({{ account.currency }})</span>
          <strong :class="mobileMetricTone(result?.profit)">{{
            result?.profit.value
              ? maskMoney(formatMobileCompactMoney(result.profit.value, true))
              : "—"
          }}</strong>
        </div>
      </div>

      <div
        v-if="!rangeError && result && result.days > 0"
        class="m-interval-kpis"
        aria-label="区间收益指标"
      >
        <div class="m-interval-kpi">
          <span>{{ view === "personal" ? "资金加权" : "时间加权" }}</span>
          <strong :class="mobileMetricTone(rate)">{{
            signedMetricPercent(rate)
          }}</strong>
        </div>
        <div class="m-interval-kpi" data-test="annual-return">
          <span>{{ view === "personal" ? "XIRR 年化" : "TWR 年化" }}</span>
          <strong :class="mobileMetricTone(annual)">{{
            signedMetricPercent(annual)
          }}</strong>
        </div>
        <div class="m-interval-kpi">
          <span>区间净收益</span>
          <strong :class="mobileMetricTone(result.profit)">{{
            result.profit.value
              ? maskMoney(formatMobileCompactMoney(result.profit.value, true))
              : "—"
          }}</strong>
        </div>
      </div>

      <p v-if="summary.error" class="lp-error" role="alert">
        {{ errorText(summary.error) }}
        <button :disabled="locked || summary.loading" @click="loadSummary">
          重试
        </button>
      </p>

      <div class="m-chart-controls">
        <div class="m-range-tabs" aria-label="收益区间">
          <button
            v-for="item in [
              ['all', '成立以来'],
              ['year1', '近1年'],
              ['year', '今年'],
              ['custom', '自定义'],
            ]"
            :key="item[0]"
            type="button"
            class="m-range-tab"
            :disabled="locked"
            :aria-pressed="range === item[0]"
            @click="range = item[0]!"
          >
            {{ item[1] }}
          </button>
        </div>
        <div class="m-mode-row">
          <span class="m-chart-subhint">{{
            chartMode === "profit"
              ? `单位：${account.currency} · 点选下方图例显示资金点`
              : "点选下方图例可叠加对比曲线与资金点"
          }}</span>
          <div class="m-mode-pills" aria-label="曲线指标">
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="chartMode === 'rate'"
              @click="chartMode = 'rate'"
            >
              收益率
            </button>
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="chartMode === 'profit'"
              @click="chartMode = 'profit'"
            >
              累计收益
            </button>
          </div>
        </div>
      </div>

      <div v-if="range === 'custom'" class="m-custom-dates">
        <label
          ><span>开始</span
          ><LedgerDate v-model="customFrom" :max="today" :disabled="locked"
        /></label>
        <label
          ><span>结束</span
          ><LedgerDate v-model="customTo" :max="today" :disabled="locked"
        /></label>
      </div>

      <p v-if="rangeError || basis.error" class="lp-error" role="alert">
        {{ errorText(rangeError || basis.error) }}
        <button
          v-if="basis.error && !rangeError"
          :disabled="locked || basis.loading"
          @click="loadAnalysis"
        >
          重试
        </button>
      </p>

      <div
        v-if="basis.loading && !basis.data && !rangeError"
        class="m-loading-state"
        role="status"
      >
        正在读取收益记录…
      </div>
      <div
        v-else-if="
          !rangeError && result && result.days > 0 && plottedSamples.length
        "
        class="lp-chart m-chart-wrap"
      >
        <LedgerReturnChart
          :mode="chartMode"
          :from="result.effective_from"
          :samples="samples"
          :flows="visibleMobileFlows"
          :benchmarks="activeBenchmarks"
          series-name="账户"
          :markers="joinMarkers"
          mobile
          @locate="locate"
        />
        <div class="m-legend-rail" aria-label="图例" data-no-account-swipe>
          <template v-if="chartMode === 'profit'">
            <button
              v-if="hasInFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowIn"
              :disabled="locked"
              data-test="legend-toggle-in"
              @click="showFlowIn = !showFlowIn"
            >
              <i class="m-flow-dot is-in" />转入
            </button>
            <button
              v-if="hasOutFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowOut"
              :disabled="locked"
              data-test="legend-toggle-out"
              @click="showFlowOut = !showFlowOut"
            >
              <i class="m-flow-dot is-out" />转出
            </button>
          </template>
          <template v-else>
            <span class="m-legend-chip is-account">
              <i :style="{ background: accountEncoding.color }" />账户
            </span>
            <button
              v-if="hasInFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowIn"
              :disabled="locked"
              data-test="legend-toggle-in"
              @click="showFlowIn = !showFlowIn"
            >
              <i class="m-flow-dot is-in" />转入
            </button>
            <button
              v-if="hasOutFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowOut"
              :disabled="locked"
              data-test="legend-toggle-out"
              @click="showFlowOut = !showFlowOut"
            >
              <i class="m-flow-dot is-out" />转出
            </button>
            <button
              v-for="definition in benchmarkDefinitions"
              :key="definition.code"
              type="button"
              class="m-legend-chip"
              :aria-pressed="isBenchmarkSelected(definition.code)"
              :disabled="locked"
              @click="toggleBenchmark(definition.code)"
            >
              <i
                :style="{
                  background: benchmarkEncodings[definition.code].color,
                }"
              />{{ definition.name }}
            </button>
          </template>
        </div>
      </div>
      <div v-else-if="!rangeError && !basis.error" class="m-chart-empty">
        <strong>{{
          singleValuation
            ? "只有一个估值日，暂无法绘制曲线"
            : "当前区间暂无足够估值数据"
        }}</strong>
        <p v-if="singleValuation">
          截至 {{ singleValuation.date }} 累计净投入
          {{ maskMoney(wholeMoney(singleValuation.net)) }}
          {{ account.currency }}，记录两次以上不同日期的总资产后即可生成走势。
        </p>
        <p v-else>调整时间区间或补充不同日期的总资产记录后可查看走势。</p>
      </div>
      <p v-if="mobileWarnings.length" class="m-returns-warn">
        {{ mobileWarnings.join(" ") }}
      </p>
    </section>
    <LedgerAnnualReturns
      :account="account"
      :refresh-key="refreshKey"
      :view="view"
      @view="view = $event"
    />
  </template>
  <template v-else-if="appMode && portfolio">
    <section class="m-hero-card m-portfolio-hero" :aria-labelledby="titleID">
      <div class="m-hero-top">
        <span class="m-hero-label">
          <span>组合总资产</span>
          <em class="m-hero-ccy">{{ account.currency }}</em>
          <small v-if="portfolioAssetsHint" class="m-hero-unit-hint"
            >约 {{ maskMoney(portfolioAssetsHint) }}</small
          >
        </span>
        <div class="m-portfolio-hero-tools">
          <button
            v-if="portfolioData?.fx.length"
            type="button"
            class="m-fx-pill"
            aria-haspopup="dialog"
            @click="fxSheetOpen = true"
          >
            汇率 ⓘ
          </button>
          <div class="m-mode-pills" role="group" aria-label="收益视角">
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="view === 'personal'"
              @click="view = 'personal'"
            >
              个人
            </button>
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="view === 'manager'"
              @click="view = 'manager'"
            >
              经理
            </button>
          </div>
        </div>
      </div>

      <h2 :id="titleID" class="sr-only">组合表现</h2>

      <div class="m-hero-figure">
        <strong>{{ maskMoney(wholeMoney(result?.closing?.assets)) }}</strong>
      </div>
      <p class="m-portfolio-date-line">
        {{
          basis.loading && !basis.data
            ? "正在汇总成员资产…"
            : result?.effective_from && result?.effective_to
              ? `${result.effective_from} ~ ${result.effective_to} · ${portfolio.account_ids.length} 个成员`
              : `${portfolio.account_ids.length} 个成员账户`
        }}
      </p>

      <div class="m-hero-stats">
        <div class="m-hero-stat">
          <span class="m-hero-stat-label">区间收益</span>
          <strong
            class="m-hero-stat-val"
            :class="mobileHeroTone(result?.profit)"
            >{{
              result?.profit.value
                ? maskMoney(signedWholeMoney(result.profit.value))
                : "—"
            }}</strong
          >
        </div>
        <div class="m-hero-stat">
          <span class="m-hero-stat-label">{{
            view === "personal" ? "资金加权" : "时间加权"
          }}</span>
          <strong class="m-hero-stat-val" :class="mobileHeroTone(rate)">{{
            signedMetricPercent(rate)
          }}</strong>
        </div>
        <div class="m-hero-stat" data-test="annual-return">
          <span class="m-hero-stat-label">年化收益率</span>
          <strong class="m-hero-stat-val" :class="mobileHeroTone(annual)">{{
            signedMetricPercent(annual)
          }}</strong>
        </div>
      </div>

      <div
        v-if="portfolioBarSegments.length > 1"
        class="m-ch-bar m-portfolio-bar"
        aria-hidden="true"
      >
        <span
          v-for="seg in portfolioBarSegments"
          :key="seg.id"
          class="m-ch-bar-seg"
          :style="{ background: seg.color, flexGrow: seg.share }"
        />
      </div>
    </section>

    <section class="lp-income m-returns-card m-portfolio-chart-card">
      <div class="m-chart-controls m-portfolio-controls">
        <div class="m-mode-row">
          <span class="m-card-heading">组合走势</span>
          <div class="m-mode-pills" aria-label="曲线指标">
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="chartMode === 'rate'"
              @click="chartMode = 'rate'"
            >
              收益率
            </button>
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="chartMode === 'profit'"
              @click="chartMode = 'profit'"
            >
              累计收益
            </button>
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="chartMode === 'assets'"
              @click="chartMode = 'assets'"
            >
              资产
            </button>
          </div>
        </div>
        <div class="m-range-tabs" aria-label="收益区间">
          <button
            v-for="item in [
              ['all', '全部记录'],
              ['year1', '近1年'],
              ['year', '今年'],
              ['custom', '自定义'],
            ]"
            :key="item[0]"
            type="button"
            class="m-range-tab"
            :disabled="locked"
            :aria-pressed="range === item[0]"
            @click="range = item[0]!"
          >
            {{ item[1] }}
          </button>
        </div>
      </div>

      <div v-if="range === 'custom'" class="m-custom-dates">
        <label
          ><span>开始</span
          ><LedgerDate v-model="customFrom" :max="today" :disabled="locked"
        /></label>
        <label
          ><span>结束</span
          ><LedgerDate v-model="customTo" :max="today" :disabled="locked"
        /></label>
      </div>

      <p v-if="rangeError || basis.error" class="lp-error" role="alert">
        {{ errorText(rangeError || basis.error) }}
        <button
          v-if="basis.error && !rangeError"
          :disabled="locked || basis.loading"
          @click="loadAnalysis"
        >
          重试
        </button>
      </p>

      <div
        v-if="basis.loading && !basis.data && !rangeError"
        class="m-loading-state"
        role="status"
      >
        正在读取组合收益…
      </div>
      <div
        v-else-if="
          !rangeError &&
          result &&
          (result.days > 0 || chartMode === 'assets') &&
          plottedSamples.length
        "
        class="lp-chart m-chart-wrap"
      >
        <LedgerReturnChart
          :mode="chartMode"
          :from="result.effective_from"
          :samples="samples"
          :flows="visibleMobileFlows"
          :benchmarks="activeBenchmarks"
          series-name="组合"
          :markers="joinMarkers"
          mobile
          @locate="locate"
        />
        <div class="m-legend-rail" aria-label="图例" data-no-account-swipe>
          <template v-if="chartMode === 'profit'">
            <button
              v-if="hasInFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowIn"
              :disabled="locked"
              data-test="legend-toggle-in"
              @click="showFlowIn = !showFlowIn"
            >
              <i class="m-flow-dot is-in" />转入
            </button>
            <button
              v-if="hasOutFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowOut"
              :disabled="locked"
              data-test="legend-toggle-out"
              @click="showFlowOut = !showFlowOut"
            >
              <i class="m-flow-dot is-out" />转出
            </button>
          </template>
          <template v-else-if="chartMode === 'rate'">
            <span class="m-legend-chip is-account">
              <i :style="{ background: accountEncoding.color }" />组合
            </span>
            <button
              v-if="hasInFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowIn"
              :disabled="locked"
              data-test="legend-toggle-in"
              @click="showFlowIn = !showFlowIn"
            >
              <i class="m-flow-dot is-in" />转入
            </button>
            <button
              v-if="hasOutFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowOut"
              :disabled="locked"
              data-test="legend-toggle-out"
              @click="showFlowOut = !showFlowOut"
            >
              <i class="m-flow-dot is-out" />转出
            </button>
            <button
              v-for="definition in benchmarkDefinitions"
              :key="definition.code"
              type="button"
              class="m-legend-chip"
              :aria-pressed="isBenchmarkSelected(definition.code)"
              :disabled="locked"
              @click="toggleBenchmark(definition.code)"
            >
              <i
                :style="{
                  background: benchmarkEncodings[definition.code].color,
                }"
              />{{ definition.name }}
            </button>
          </template>
          <template v-else>
            <button
              v-if="hasInFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowIn"
              :disabled="locked"
              data-test="legend-toggle-in"
              @click="showFlowIn = !showFlowIn"
            >
              <i class="m-flow-dot is-in" />转入
            </button>
            <button
              v-if="hasOutFlows"
              type="button"
              class="m-legend-chip"
              :aria-pressed="showFlowOut"
              :disabled="locked"
              data-test="legend-toggle-out"
              @click="showFlowOut = !showFlowOut"
            >
              <i class="m-flow-dot is-out" />转出
            </button>
            <span class="m-legend-note">成员未更新期间按资产与净转入沿用</span>
          </template>
        </div>
      </div>
      <div v-else-if="!rangeError && !basis.error" class="m-chart-empty">
        <strong>这个区间还画不出组合曲线</strong>
        <p>请调整时间区间或在成员账户中补充总资产记录。</p>
      </div>
      <p v-if="mobileWarnings.length" class="m-returns-warn">
        {{ mobileWarnings.join(" ") }}
      </p>
    </section>

    <LedgerAnnualReturns
      :key="portfolio.version"
      :account="account"
      portfolio
      class="m-portfolio-annual-card"
      :refresh-key="refreshKey"
      :view="view"
      @view="view = $event"
    />

    <LedgerPortfolioContributions
      v-if="!rangeError && portfolioData"
      :basis="portfolioData"
      :view="view"
      @account="emit('account', $event)"
    />

    <button
      v-if="portfolioData"
      type="button"
      class="m-glass-panel m-basis-entry"
      @click="basisSheetOpen = true"
    >
      <span>合并资金记录与计算说明</span>
      <span class="m-basis-entry-right">
        <small>{{ portfolioData.entries.length }} 条</small>
        <span class="m-row-chevron" aria-hidden="true">›</span>
      </span>
    </button>

    <LedgerDialog
      v-if="fxSheetOpen && portfolioData?.fx.length"
      title="汇率折算说明"
      :caption="`统一折算为 ${account.currency}`"
      :show-write-status="false"
      @close="fxSheetOpen = false"
    >
      <div class="lp-dialog-body m-sheet-body" data-test="portfolio-fx">
        <p class="m-sheet-note">
          金额统一折算为
          {{
            account.currency
          }}；历史资产与资金流使用本次最新可用汇率，不计历史汇率波动收益。
        </p>
        <div class="m-fx-list">
          <div v-for="fx in portfolioData.fx" :key="fx.base" class="m-fx-item">
            <strong>1 {{ fx.base }} = {{ fx.rate }} {{ fx.quote }}</strong>
            <small>{{ fx.date }} · {{ fx.source }}</small>
          </div>
        </div>
      </div>
    </LedgerDialog>

    <LedgerDialog
      v-if="basisSheetOpen && portfolioData"
      title="计算依据与资金记录"
      :caption="account.name"
      :show-write-status="false"
      @close="basisSheetOpen = false"
    >
      <div class="lp-dialog-body m-sheet-body">
        <p class="m-sheet-note">
          组合从最早的成员记录开始；成员首次出现时补足期初资产带入并扣除当日净转入。资金加权采用
          Modified Dietz，年化采用 XIRR。
        </p>
        <div v-if="entryRows.length" class="m-trade-list">
          <div v-for="entry in entryRows" :key="entry.id" class="m-trade-item">
            <div class="m-trade-left">
              <span class="m-trade-top">
                <span
                  class="m-trade-badge"
                  :class="
                    entry.kind === 'opening'
                      ? ''
                      : entry.amount.startsWith('-')
                        ? 'is-sell'
                        : 'is-buy'
                  "
                >
                  {{
                    entry.kind === "opening"
                      ? "期初带入"
                      : entry.amount.startsWith("-")
                        ? "转出"
                        : "转入"
                  }}
                </span>
                <span class="m-trade-date">{{ entry.date }}</span>
              </span>
              <span class="m-trade-desc">{{
                memberNames.get(entry.account_id)
              }}</span>
            </div>
            <div class="m-trade-right">
              <strong>{{ maskMoney(money(entry.amount)) }}</strong>
              <button
                v-if="entry.record_id"
                type="button"
                class="m-inline-link"
                @click="
                  locateFromBasisSheet({ id: entry.id, date: entry.date })
                "
              >
                原记录 ›
              </button>
            </div>
          </div>
        </div>
        <p v-else class="m-empty-inline">此区间没有资金记录。</p>
        <div v-if="portfolioData.entries.length > 20" class="m-pager">
          <button
            type="button"
            class="m-pager-btn"
            :disabled="entryPage === 0"
            @click="entryPage--"
          >
            上一页
          </button>
          <span class="m-pager-info">第 {{ entryPage + 1 }} 页</span>
          <button
            type="button"
            class="m-pager-btn"
            :disabled="(entryPage + 1) * 20 >= portfolioData.entries.length"
            @click="entryPage++"
          >
            下一页
          </button>
        </div>
      </div>
    </LedgerDialog>
  </template>
  <template v-else>
    <div
      v-if="portfolio"
      class="lp-segment lp-analysis-tabs"
      aria-label="组合分析内容"
    >
      <button
        :aria-pressed="section === 'overall'"
        @click="section = 'overall'"
      >
        整体表现
      </button>
      <button
        :aria-pressed="section === 'members'"
        @click="section = 'members'"
      >
        账户贡献
      </button>
    </div>
    <section class="lp-income" :aria-labelledby="titleID">
      <div class="lp-section-title">
        <h2 :id="titleID">
          {{
            portfolio
              ? section === "members"
                ? "账户贡献"
                : "组合表现"
              : "收益曲线"
          }}
        </h2>
        <div class="lp-title-tools">
          <div class="lp-segment" aria-label="收益视角">
            <button
              :aria-pressed="view === 'personal'"
              @click="view = 'personal'"
            >
              个人视角
            </button>
            <button
              :aria-pressed="view === 'manager'"
              @click="view = 'manager'"
            >
              基金经理视角
            </button>
          </div>
          <div v-if="portfolioData?.fx.length" class="lp-fx-badge">
            <span class="lp-fx-mark" tabindex="0" aria-label="汇率折算说明"
              >汇率</span
            >
            <div
              class="lp-fx-tip lp-reference"
              role="tooltip"
              data-test="portfolio-fx"
            >
              <p>
                金额统一折算为
                {{
                  account.currency
                }}；历史资产、资金流使用本次最新可用汇率，不计历史汇率波动收益。
              </p>
              <p v-for="fx in portfolioData.fx" :key="fx.base">
                1 {{ fx.base }} = {{ fx.rate }} {{ fx.quote }} · 汇率日期
                {{ fx.date }} · {{ fx.source }}
              </p>
            </div>
          </div>
        </div>
      </div>
      <div v-if="section === 'overall'" class="lp-overview">
        <div class="lp-assets">
          <span
            >{{ portfolio ? "组合期末资产" : "账本总资产" }}
            <small>{{ account.currency }}</small></span
          >
          <strong>{{
            appMode
              ? maskMoney(
                  money(
                    portfolio
                      ? result?.closing?.assets
                      : summary.data?.latest_assets,
                  ),
                )
              : money(
                  portfolio
                    ? result?.closing?.assets
                    : summary.data?.latest_assets,
                )
          }}</strong>
          <small v-if="portfolio">{{
            basis.loading
              ? "正在读取"
              : result?.effective_to
                ? `截至 ${result.effective_to}，汇总所选成员资产`
                : "尚无可计算资产"
          }}</small>
          <small v-else>{{
            summary.loading && !summary.data
              ? "正在读取"
              : !portfolio && account.opening_date
                ? `账本从 ${account.opening_date} 开始记账`
                : summary.error
                  ? "读取失败"
                  : "尚未记录总资产"
          }}</small>
        </div>
        <div>
          <span
            >区间收益 <small>{{ account.currency }}</small></span
          >
          <strong
            :class="{ 'lp-negative': result?.profit.value?.startsWith('-') }"
            >{{
              appMode
                ? maskMoney(metricText(result?.profit, true))
                : metricText(result?.profit, true)
            }}</strong
          ><small>{{
            singleValuation
              ? `唯一估值日 ${singleValuation.date}`
              : effectiveRange
          }}</small>
          <small v-if="result && result.days > 0" data-test="period-days"
            >统计时长 {{ result.period_days }} 天</small
          >
        </div>
        <div>
          <span>{{
            view === "personal" ? "资金加权收益率" : "时间加权收益率"
          }}</span>
          <strong :class="{ 'lp-negative': rate?.value?.startsWith('-') }">{{
            metricText(rate)
          }}</strong>
          <small>{{ view === "personal" ? "Modified Dietz" : "TWR" }}</small>
        </div>
        <div data-test="annual-return">
          <span>{{
            portfolio
              ? "年化收益率"
              : view === "personal"
                ? "XIRR年化收益率"
                : "TWR年化收益率"
          }}</span
          ><strong :class="{ 'lp-negative': annual?.value?.startsWith('-') }">{{
            metricText(annual)
          }}</strong>
          <small>{{
            view === "personal" ? "XIRR · 个人年化" : "TWR · 复合年化"
          }}</small>
          <small
            v-if="annual && annual.status === 'unavailable'"
            class="lp-metric-status"
            >{{ statusText(annual) }}</small
          >
        </div>
      </div>
      <p v-if="summary.error" class="lp-error" role="alert">
        {{ errorText(summary.error) }}
        <button :disabled="locked || summary.loading" @click="loadSummary">
          重试读取资产
        </button>
      </p>
      <div class="lp-chart-toolbar">
        <div class="lp-range" aria-label="收益区间">
          <button
            v-for="item in [
              ['all', portfolio ? '全部记录' : '成立以来'],
              ['year1', '近1年'],
              ['year', '今年'],
              ['custom', '自定义'],
            ]"
            :key="item[0]"
            :disabled="locked"
            :aria-pressed="range === item[0]"
            @click="range = item[0]!"
          >
            {{ item[1] }}
          </button>
        </div>
        <div
          v-if="section === 'overall'"
          class="lp-segment"
          aria-label="曲线指标"
        >
          <button
            :aria-pressed="chartMode === 'rate'"
            @click="chartMode = 'rate'"
          >
            收益率曲线
          </button>
          <button
            :aria-pressed="chartMode === 'profit'"
            @click="chartMode = 'profit'"
          >
            累计收益曲线
          </button>
          <button
            v-if="portfolio"
            :aria-pressed="chartMode === 'assets'"
            @click="chartMode = 'assets'"
          >
            资产曲线
          </button>
        </div>
      </div>
      <div v-if="range === 'custom'" class="lp-date-range">
        <label
          >收益开始日期<LedgerDate
            v-model="customFrom"
            :max="today"
            :disabled="locked" /></label
        ><span>至</span>
        <label
          >收益结束日期<LedgerDate
            v-model="customTo"
            :max="today"
            :disabled="locked"
        /></label>
      </div>
      <p v-if="rangeError || basis.error" class="lp-error" role="alert">
        {{ errorText(rangeError || basis.error) }}
        <button
          v-if="basis.error && !rangeError"
          :disabled="locked || basis.loading"
          @click="loadAnalysis"
        >
          重试读取收益
        </button>
      </p>
      <div
        v-if="basis.loading && !basis.data && !rangeError"
        class="lp-empty lp-chart-empty"
        role="status"
      >
        正在读取收益记录…
      </div>
      <LedgerPortfolioContributions
        v-else-if="!rangeError && portfolioData && section === 'members'"
        :basis="portfolioData"
        :view="view"
        @account="emit('account', $event)"
      />
      <div
        v-else-if="
          !rangeError &&
          result &&
          (result.days > 0 || chartMode === 'assets') &&
          plottedSamples.length
        "
        class="lp-chart"
      >
        <LedgerReturnChart
          :mode="chartMode"
          :from="result.effective_from"
          :samples="samples"
          :flows="flows"
          :benchmarks="activeBenchmarks"
          :series-name="portfolio ? '组合' : '账户'"
          :markers="joinMarkers"
          @locate="locate"
        />
        <div class="lp-chart-footer">
          <div class="lp-legend" aria-label="图例">
            <template v-if="chartMode === 'profit'">
              <span><i class="lp-in" />转入</span
              ><span><i class="lp-out" />转出</span>
            </template>
            <template v-else-if="chartMode === 'rate'">
              <span class="lp-account-legend">
                <svg
                  class="lp-swatch"
                  viewBox="0 0 34 12"
                  aria-hidden="true"
                  focusable="false"
                >
                  <line
                    x1="1"
                    y1="6"
                    x2="33"
                    y2="6"
                    :stroke="accountEncoding.color"
                    stroke-width="1.8"
                  />
                </svg>
                {{ portfolio ? "组合" : "账户" }}
              </span>
              <button
                v-for="definition in benchmarkDefinitions"
                :key="definition.code"
                type="button"
                class="lp-benchmark"
                :aria-pressed="isBenchmarkSelected(definition.code)"
                :disabled="locked"
                :title="`叠加${definition.name}（${definition.source}，${definition.currency}）`"
                @click="toggleBenchmark(definition.code)"
              >
                <svg
                  class="lp-swatch"
                  viewBox="0 0 34 12"
                  aria-hidden="true"
                  focusable="false"
                >
                  <line
                    x1="1"
                    y1="6"
                    x2="33"
                    y2="6"
                    :stroke="benchmarkEncodings[definition.code].color"
                    stroke-width="1.5"
                    :stroke-dasharray="benchmarkDash(definition.code)"
                  />
                </svg>
                {{ definition.name }}
                <small v-if="benchmarkReads[definition.code].loading"
                  >读取中…</small
                >
              </button>
            </template>
            <span v-else>组合总资产，成员未更新期间按资产与净转入沿用</span>
          </div>
        </div>
        <p
          v-for="item in benchmarkErrors"
          :key="item.code"
          class="lp-error"
          role="alert"
        >
          {{ item.name }}：{{ errorText(item.error) }}
          <button
            :disabled="locked || benchmarkReads[item.code].loading"
            @click="retryBenchmark(item.code)"
          >
            重试读取指数
          </button>
        </p>
      </div>
      <div
        v-else-if="!rangeError && !basis.error"
        class="lp-empty lp-chart-empty"
      >
        <template v-if="singleValuation">
          <h3>只有一个估值日，还画不出收益曲线</h3>
          <p>
            截至 {{ singleValuation.date }}，共
            {{ singleValuation.flowCount }} 笔资金流水，累计净投入
            {{ money(singleValuation.net) }} {{ account.currency }}。
          </p>
          <p>
            当日总资产 {{ money(singleValuation.assets) }}
            {{ account.currency }}，与净投入的差额为
            {{ money(singleValuation.difference) }}
            {{ account.currency }}。在期初资产核实前，这个差额不能当作收益。
          </p>
          <p>
            补一条更早的、统计范围相同的总资产记录，就能计算两次估值之间的收益。要看中途涨跌，还需要中间日期的估值。
          </p>
        </template>
        <h3 v-else>这个区间还画不出曲线</h3>
        <p v-if="!singleValuation">
          {{
            result?.profit.reason === "missing_opening"
              ? range === "all"
                ? "先用“记一笔”记录总资产；两个不同日期的资产记录可形成收益区间。"
                : "缺少期初总资产，请补充开始日期之前的总资产，或选择成立以来。"
              : result?.days === 0
                ? "需要两个不同日期的有效总资产记录，才能形成收益区间。"
                : "请调整收益区间或补充总资产记录。缺失金额不会按零计算。"
          }}
        </p>
      </div>
      <p v-if="warnings.length" class="lp-reference">
        {{ warnings.join(" ") }}
      </p>
    </section>
    <LedgerAnnualReturns
      v-if="!portfolio"
      :account="account"
      :refresh-key="refreshKey"
      :view="view"
      @view="view = $event"
    />
    <template v-else-if="section === 'overall'">
      <details
        class="lp-portfolio-details"
        @toggle="annualOpened = ($event.target as HTMLDetailsElement).open"
      >
        <summary>年度收益对比</summary>
        <LedgerAnnualReturns
          v-if="annualOpened"
          :key="portfolio.version"
          :account="account"
          portfolio
          hide-heading
          :refresh-key="refreshKey"
          :view="view"
          @view="view = $event"
        />
      </details>
      <details ref="basisDetails" class="lp-portfolio-details">
        <summary>计算依据与资金记录</summary>
        <div class="lp-portfolio-basis">
          <p>
            组合从最早的成员记录开始；成员首次出现时补足期初资产带入，并扣除当日已记录的净转入。明确总资产包含当日全部出入金；两次更新之间按无投资涨跌处理。
          </p>
          <p>
            资金加权收益率采用 Modified Dietz，年化采用
            XIRR。以下列出所选区间的原始资金流和分析中的期初带入；计算收益时，统计起点当日的资金已包含在期初资产中。
          </p>
          <div
            v-for="entry in entryRows"
            :id="`portfolio-entry-${entry.id}`"
            :key="entry.id"
            class="lp-portfolio-entry"
          >
            <span
              >{{ entry.date }} · {{ memberNames.get(entry.account_id) }}</span
            >
            <span
              >{{
                entry.kind === "opening"
                  ? "期初资产带入"
                  : entry.amount.startsWith("-")
                    ? "转出"
                    : "转入"
              }}
              {{ money(entry.amount) }} {{ account.currency }}</span
            >
            <button
              v-if="entry.record_id"
              class="lp-text-button"
              @click="locate({ id: entry.id, date: entry.date })"
            >
              查看原始记录
            </button>
          </div>
          <p v-if="!entryRows.length" class="lp-muted">此区间没有资金记录。</p>
          <div
            v-if="portfolioData && portfolioData.entries.length > 20"
            class="lp-dialog-footer"
          >
            <button :disabled="entryPage === 0" @click="entryPage--">
              上一页
            </button>
            <span>第 {{ entryPage + 1 }} 页</span>
            <button
              :disabled="(entryPage + 1) * 20 >= portfolioData.entries.length"
              @click="entryPage++"
            >
              下一页
            </button>
          </div>
        </div>
      </details>
    </template>
  </template>
</template>
