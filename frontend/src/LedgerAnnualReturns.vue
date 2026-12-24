<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import {
  errorText,
  LedgerError,
  query,
  request,
  requestConditional,
  type Account,
} from "./ledger";
import { appMode } from "./appMode";
import { signedMetricPercent } from "./mobileFormat";
import { benchmarkDefinitions, type BenchmarkCode } from "./ledgerBenchmark";
import {
  returnPercent,
  returnReasons,
  type ReturnMetric,
} from "./ledgerReturns";
import {
  showAnnualPeriod,
  validateAnnualReturns,
  yearDescription,
  type AnnualReturnRow,
  type AnnualReturns,
} from "./ledgerAnnualReturns";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import {
  useLedgerCachedRead,
  type CachedLedgerRequest,
} from "./useLedgerCachedRead";
import { annualReturnsRequest } from "./ledgerCachedRequests";
import { todayShanghai } from "./ledgerView";
import LedgerDialog from "./LedgerDialog.vue";

const props = defineProps<{
  account: Pick<Account, "id" | "name" | "currency">;
  portfolio?: boolean;
  refreshKey: number;
  view: "personal" | "manager";
  hideHeading?: boolean;
}>();
const emit = defineEmits<{ view: [value: "personal" | "manager"] }>();
const { locked, accountCache, cacheEpoch } = useLedgerWorkspace();
const read = reactive(useLedgerCachedRead<AnnualReturns>(accountCache));
const modalRead = reactive(useLedgerCachedRead<AnnualReturns>(accountCache));
const code = ref<BenchmarkCode>("H00300");
const modalCode = ref<BenchmarkCode>("H00300");
const modalView = ref<"personal" | "manager">(props.view);
const expanded = ref(false);
const switching = ref(false);
const modalSwitching = ref(false);
const recentYears = computed(() => {
  const years = read.data?.years ?? [];
  const recent = years.slice(-5);
  const first = years[0];
  return first && !recent.includes(first) ? [first, ...recent] : recent;
});
const shortRows = computed(() =>
  read.data
    ? [read.data.annualized, ...recentYears.value, read.data.since]
    : [],
);
const modalRows = computed(() =>
  modalRead.data
    ? [modalRead.data.annualized, ...modalRead.data.years, modalRead.data.since]
    : [],
);
const selectedMetric = (row: AnnualReturnRow, mode = props.view) =>
  mode === "personal" ? row.money_weighted : row.time_weighted;
const percent = (value: ReturnMetric) =>
  value.value === null
    ? "—"
    : `${value.value.startsWith("-") ? "" : "+"}${returnPercent(value.value, value.percentage)}`;
const detail = (metric: ReturnMetric) =>
  metric.status === "unavailable"
    ? (returnReasons[metric.reason] ??
      (metric.reason === "benchmark_timeout"
        ? "指数读取超时"
        : metric.reason === "benchmark_unavailable"
          ? "指数暂时不可用"
          : "缺少该区间的指数收盘点位"))
    : "";
const title = (
  row: AnnualReturnRow,
  data: AnnualReturns | undefined = read.data,
) =>
  row === data?.annualized
    ? "年化收益率"
    : row === data?.since
      ? "记账以来"
      : `${row.year}年`;
const period = (row: AnnualReturnRow) =>
  row.year
    ? yearDescription(row)
    : row.from && row.to && row.to > row.from
      ? `${row.from} 至 ${row.to}`
      : "暂无有效区间";
const periodVisible = (
  row: AnnualReturnRow,
  data: AnnualReturns | undefined = read.data,
) => Boolean(data && showAnnualPeriod(row, data.years, data.as_of));

function requestFor(
  selected: BenchmarkCode,
): CachedLedgerRequest<AnnualReturns> {
  const account = props.account;
  return props.portfolio
    ? {
        key: `portfolio-annual|${account.id}|${account.currency}|${selected}|${todayShanghai()}`,
        read: async (signal: AbortSignal) => {
          const data = await request<AnnualReturns>(
            `/portfolios/${encodeURIComponent(account.id)}/annual-returns${query({ benchmark: selected })}`,
            { signal },
          );
          try {
            return validateAnnualReturns(data, account, selected);
          } catch {
            throw new LedgerError("invalid_response");
          }
        },
        readConditional: async (signal: AbortSignal, etag: string) => {
          const res = await requestConditional<AnnualReturns>(
            `/portfolios/${encodeURIComponent(account.id)}/annual-returns${query({ benchmark: selected })}`,
            { signal, etag },
          );
          if (res.notModified) return res;
          try {
            return {
              notModified: false,
              data: validateAnnualReturns(res.data, account, selected),
              etag: res.etag,
            };
          } catch {
            throw new LedgerError("invalid_response");
          }
        },
      }
    : annualReturnsRequest(account, selected);
}
function load(options: { preserve?: boolean } = {}) {
  const preserve = options.preserve === true && Boolean(read.data);
  if (!preserve) read.clear();
  if (locked.value) return;
  switching.value = preserve;
  void read.load(requestFor(code.value), true, preserve).finally(() => {
    if (switching.value) switching.value = false;
  });
}
function loadModal(options: { preserve?: boolean } = {}) {
  const preserve = options.preserve === true && Boolean(modalRead.data);
  if (!preserve) modalRead.clear();
  if (locked.value) return;
  modalSwitching.value = preserve;
  void modalRead
    .load(requestFor(modalCode.value), true, preserve)
    .finally(() => {
      if (modalSwitching.value) modalSwitching.value = false;
    });
}
watch(
  [() => props.account.id, () => props.refreshKey, cacheEpoch, locked],
  () => {
    load();
    if (expanded.value) loadModal();
  },
  {
    immediate: true,
  },
);
watch(code, () => load({ preserve: true }));
watch(modalCode, () => {
  if (expanded.value) loadModal({ preserve: true });
});
watch(expanded, (open) => {
  if (!open) return;
  modalView.value = props.view;
  if (modalCode.value === code.value) {
    loadModal();
    return;
  }
  modalRead.clear();
  modalCode.value = code.value;
});
const benchmarkSheetTarget = ref<"" | "inline" | "modal">("");
const activeBenchmarkName = (selectedCode: BenchmarkCode) =>
  benchmarkDefinitions.find((d) => d.code === selectedCode)?.name ??
  selectedCode;
function chooseBenchmark(selectedCode: BenchmarkCode) {
  if (benchmarkSheetTarget.value === "modal") modalCode.value = selectedCode;
  else code.value = selectedCode;
  benchmarkSheetTarget.value = "";
}
</script>

<template>
  <section
    v-if="appMode"
    class="lp-annual m-annual-card"
    :aria-labelledby="`lp-${portfolio ? 'portfolio' : 'account'}-annual-${account.id}`"
  >
    <div class="m-annual-head">
      <div class="m-annual-title-group">
        <h2
          :id="`lp-${portfolio ? 'portfolio' : 'account'}-annual-${account.id}`"
        >
          年度收益对比
        </h2>
        <span class="m-annual-view-tag">{{
          view === "personal" ? "资金加权" : "时间加权"
        }}</span>
      </div>
      <div class="m-annual-tools">
        <button
          type="button"
          class="m-sort-trigger m-benchmark-trigger"
          aria-haspopup="dialog"
          :disabled="locked"
          @click="benchmarkSheetTarget = 'inline'"
        >
          <span>vs {{ activeBenchmarkName(code) }}</span>
          <span class="m-sort-arrow" aria-hidden="true">▾</span>
        </button>
        <button
          type="button"
          class="m-annual-more"
          :disabled="locked || !read.data"
          @click="expanded = true"
        >
          全部 ›
        </button>
      </div>
    </div>

    <p v-if="read.loading && !read.data" class="m-loading-state" role="status">
      正在计算年度收益…
    </p>
    <p v-else-if="read.error" class="lp-error" role="alert">
      {{ errorText(read.error) }}
      <button :disabled="locked || read.loading" @click="load()">重试</button>
    </p>

    <template v-if="read.data">
      <p v-if="!read.data.years.length" class="m-empty-inline">
        记录两天以上总资产后可查看年度收益对比。
      </p>
      <div v-else class="m-annual-list">
        <div class="m-annual-col-head" aria-hidden="true">
          <span>统计周期</span>
          <span>{{ portfolio ? "组合收益" : "账户收益" }}</span>
          <span>{{ read.data.benchmark_name }}</span>
        </div>
        <div
          v-for="row in shortRows"
          :key="row.year || title(row)"
          class="m-annual-row"
          :class="{ 'is-summary-row': !row.year }"
        >
          <div class="m-annual-period">
            <strong>{{ title(row) }}</strong>
            <small v-if="periodVisible(row)">{{ period(row) }}</small>
          </div>
          <span class="m-annual-cell">
            <strong
              class="m-annual-val"
              :class="
                selectedMetric(row).value === null
                  ? 'is-muted'
                  : selectedMetric(row).value?.startsWith('-')
                    ? 'stock-loss'
                    : /[1-9]/.test(selectedMetric(row).value ?? '')
                      ? 'stock-gain'
                      : ''
              "
              >{{ signedMetricPercent(selectedMetric(row)) }}</strong
            >
          </span>
          <span class="m-annual-cell">
            <strong
              class="m-annual-val is-bench"
              :class="
                row.benchmark.value === null
                  ? 'is-muted'
                  : row.benchmark.value?.startsWith('-')
                    ? 'stock-loss'
                    : /[1-9]/.test(row.benchmark.value ?? '')
                      ? 'stock-gain'
                      : ''
              "
              >{{ signedMetricPercent(row.benchmark) }}</strong
            >
          </span>
        </div>
      </div>
    </template>

    <LedgerDialog
      v-if="expanded"
      title="全部年度对比"
      :caption="account.name"
      :show-write-status="false"
      @close="expanded = false"
    >
      <div class="lp-dialog-body m-sheet-body">
        <div class="m-annual-sheet-bar">
          <div class="m-segment" role="group" aria-label="收益视角">
            <button
              type="button"
              class="m-segment-btn"
              :aria-pressed="modalView === 'personal'"
              @click="modalView = 'personal'"
            >
              个人视角
            </button>
            <button
              type="button"
              class="m-segment-btn"
              :aria-pressed="modalView === 'manager'"
              @click="modalView = 'manager'"
            >
              基金经理
            </button>
          </div>
          <button
            type="button"
            class="m-sort-trigger m-benchmark-trigger"
            aria-haspopup="dialog"
            :disabled="locked"
            @click="benchmarkSheetTarget = 'modal'"
          >
            <span>{{ activeBenchmarkName(modalCode) }}</span>
            <span class="m-sort-arrow" aria-hidden="true">▾</span>
          </button>
        </div>
        <p v-if="modalRead.loading && !modalRead.data" class="m-loading-state">
          正在计算年度收益…
        </p>
        <div
          v-else-if="modalRead.data"
          class="m-annual-list m-annual-sheet-list"
        >
          <div class="m-annual-col-head" aria-hidden="true">
            <span>统计周期</span>
            <span>{{ portfolio ? "组合收益" : "账户收益" }}</span>
            <span>{{ modalRead.data.benchmark_name }}</span>
          </div>
          <div
            v-for="row in modalRows"
            :key="row.year || title(row, modalRead.data)"
            class="m-annual-row"
            :class="{ 'is-summary-row': !row.year }"
          >
            <div class="m-annual-period">
              <strong>{{ title(row, modalRead.data) }}</strong>
              <small v-if="periodVisible(row, modalRead.data)">{{
                period(row)
              }}</small>
            </div>
            <span class="m-annual-cell">
              <strong
                class="m-annual-val"
                :class="
                  selectedMetric(row, modalView).value === null
                    ? 'is-muted'
                    : selectedMetric(row, modalView).value?.startsWith('-')
                      ? 'stock-loss'
                      : /[1-9]/.test(selectedMetric(row, modalView).value ?? '')
                        ? 'stock-gain'
                        : ''
                "
                >{{
                  signedMetricPercent(selectedMetric(row, modalView))
                }}</strong
              >
            </span>
            <span class="m-annual-cell">
              <strong
                class="m-annual-val is-bench"
                :class="
                  row.benchmark.value === null
                    ? 'is-muted'
                    : row.benchmark.value?.startsWith('-')
                      ? 'stock-loss'
                      : /[1-9]/.test(row.benchmark.value ?? '')
                        ? 'stock-gain'
                        : ''
                "
                >{{ signedMetricPercent(row.benchmark) }}</strong
              >
            </span>
          </div>
        </div>
      </div>
    </LedgerDialog>
    <LedgerDialog
      v-if="benchmarkSheetTarget"
      title="选择对比指数"
      :show-write-status="false"
      @close="benchmarkSheetTarget = ''"
    >
      <div class="lp-dialog-body m-picker-list">
        <button
          v-for="definition in benchmarkDefinitions"
          :key="definition.code"
          type="button"
          class="m-picker-option"
          :class="{
            'is-selected':
              (benchmarkSheetTarget === 'modal' ? modalCode : code) ===
              definition.code,
          }"
          @click="chooseBenchmark(definition.code)"
        >
          <span>{{ definition.name }}</span>
          <span
            v-if="
              (benchmarkSheetTarget === 'modal' ? modalCode : code) ===
              definition.code
            "
            class="m-picker-state"
            >已选 ✓</span
          >
        </button>
      </div>
    </LedgerDialog>
  </section>
  <section
    v-else
    class="lp-annual"
    :aria-labelledby="`lp-${portfolio ? 'portfolio' : 'account'}-annual-${account.id}`"
  >
    <div
      class="lp-annual-toolbar"
      :class="{ 'lp-annual-toolbar-embedded': hideHeading }"
    >
      <div class="lp-section-title lp-annual-heading">
        <div>
          <h2
            :id="`lp-${portfolio ? 'portfolio' : 'account'}-annual-${account.id}`"
            :class="{ 'sr-only': hideHeading }"
          >
            年度收益对比
          </h2>
          <small v-if="!hideHeading">按每年的资产与资金记录独立计算</small>
        </div>
        <button
          type="button"
          class="lp-text-button"
          :disabled="locked || !read.data"
          @click="expanded = true"
        >
          查看全部年份 ›
        </button>
      </div>

      <div class="lp-annual-controls">
        <label>
          收益视角
          <select
            :value="view"
            :disabled="locked"
            @change="
              emit(
                'view',
                ($event.target as HTMLSelectElement).value as
                  'personal' | 'manager',
              )
            "
          >
            <option value="personal">资金加权收益率</option>
            <option value="manager">时间加权收益率</option>
          </select>
        </label>
        <label>
          对比指数
          <select v-model="code" :disabled="locked">
            <option
              v-for="definition in benchmarkDefinitions"
              :key="definition.code"
              :value="definition.code"
            >
              {{ definition.name }}
            </option>
          </select>
        </label>
      </div>
    </div>
    <p v-if="read.loading" class="lp-annual-status" role="status">
      <span class="lp-spinner" aria-hidden="true" />
      {{
        switching
          ? "正在切换指数…"
          : read.data
            ? "已显示上次年度结果，正在核对…"
            : "正在计算年度收益…"
      }}
    </p>
    <p v-if="read.error" class="lp-error" role="alert">
      {{ errorText(read.error) }}
      <button :disabled="locked || read.loading" @click="load()">
        重新读取
      </button>
    </p>
    <template v-if="read.data">
      <p v-if="read.data.benchmark_error" class="lp-annual-note" role="status">
        指数{{
          read.data.benchmark_error === "benchmark_timeout"
            ? "读取超时"
            : "暂不可用"
        }}，账户收益仍可查看。
        <button :disabled="locked" @click="load()">重试指数</button>
      </p>
      <div v-if="!read.data.years.length" class="lp-empty">
        记录两天及以上的总资产后，即可查看年度收益。
      </div>
      <div v-else class="lp-annual-scroll">
        <table class="lp-annual-table">
          <thead>
            <tr>
              <th scope="col">时间</th>
              <th scope="col">
                {{ view === "personal" ? "资金加权收益率" : "时间加权收益率" }}
              </th>
              <th scope="col">{{ read.data.benchmark_name }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in shortRows" :key="row.year || title(row)">
              <th scope="row">
                {{ title(row) }}
                <small v-if="periodVisible(row)">{{ period(row) }}</small>
              </th>
              <td
                :class="{
                  'lp-annual-down': selectedMetric(row).value?.startsWith('-'),
                }"
                :title="detail(selectedMetric(row))"
              >
                {{ percent(selectedMetric(row)) }}
                <small v-if="selectedMetric(row).value === null">{{
                  detail(selectedMetric(row))
                }}</small>
              </td>
              <td
                :class="{
                  'lp-annual-down': row.benchmark.value?.startsWith('-'),
                }"
                :title="detail(row.benchmark)"
              >
                {{ percent(row.benchmark) }}
                <small v-if="row.benchmark.value === null">{{
                  detail(row.benchmark)
                }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <LedgerDialog
      v-if="expanded"
      title="年度收益对比"
      :caption="account.name"
      @close="expanded = false"
    >
      <div class="lp-annual-full">
        <div class="lp-annual-controls">
          <label
            >收益视角
            <select v-model="modalView" :disabled="locked">
              <option value="personal">资金加权收益率</option>
              <option value="manager">时间加权收益率</option>
            </select>
          </label>
          <label
            >对比指数
            <select v-model="modalCode" :disabled="locked">
              <option
                v-for="definition in benchmarkDefinitions"
                :key="definition.code"
                :value="definition.code"
              >
                {{ definition.name }}
              </option>
            </select>
          </label>
        </div>
        <p v-if="modalRead.loading" class="lp-annual-status" role="status">
          <span class="lp-spinner" aria-hidden="true" />
          {{
            modalSwitching
              ? "正在切换指数…"
              : modalRead.data
                ? "已显示上次年度结果，正在核对…"
                : "正在计算年度收益…"
          }}
        </p>
        <p v-if="modalRead.error" class="lp-error" role="alert">
          {{ errorText(modalRead.error) }}
          <button @click="loadModal()">重新读取</button>
        </p>
        <template v-if="modalRead.data">
          <p
            v-if="modalRead.data.benchmark_error"
            class="lp-annual-note"
            role="status"
          >
            指数暂不可用，账户收益仍可查看。
          </p>
          <div class="lp-annual-scroll">
            <table class="lp-annual-table">
              <thead>
                <tr>
                  <th scope="col">时间</th>
                  <th scope="col">账户</th>
                  <th scope="col">指数</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="row in modalRows"
                  :key="row.year || title(row, modalRead.data)"
                >
                  <th scope="row">
                    {{ title(row, modalRead.data)
                    }}<small v-if="periodVisible(row, modalRead.data)">{{
                      period(row)
                    }}</small>
                  </th>
                  <td
                    :class="{
                      'lp-annual-down':
                        selectedMetric(row).value?.startsWith('-'),
                    }"
                    :title="detail(selectedMetric(row))"
                  >
                    {{ percent(selectedMetric(row))
                    }}<small v-if="selectedMetric(row).value === null">{{
                      detail(selectedMetric(row))
                    }}</small>
                  </td>
                  <td
                    :class="{
                      'lp-annual-down': row.benchmark.value?.startsWith('-'),
                    }"
                    :title="detail(row.benchmark)"
                  >
                    {{ percent(row.benchmark)
                    }}<small v-if="row.benchmark.value === null">{{
                      detail(row.benchmark)
                    }}</small>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </LedgerDialog>
    <LedgerDialog
      v-if="benchmarkSheetTarget"
      title="选择对比指数"
      :show-write-status="false"
      @close="benchmarkSheetTarget = ''"
    >
      <div class="lp-dialog-body m-picker-list">
        <button
          v-for="definition in benchmarkDefinitions"
          :key="definition.code"
          type="button"
          class="m-picker-option"
          :class="{
            'is-selected':
              (benchmarkSheetTarget === 'modal' ? modalCode : code) ===
              definition.code,
          }"
          @click="chooseBenchmark(definition.code)"
        >
          <span>{{ definition.name }}</span>
          <span
            v-if="
              (benchmarkSheetTarget === 'modal' ? modalCode : code) ===
              definition.code
            "
            class="m-picker-state"
            >已选 ✓</span
          >
        </button>
      </div>
    </LedgerDialog>
  </section>
</template>
