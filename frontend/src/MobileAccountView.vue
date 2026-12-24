<script setup lang="ts">
import { computed, ref, watch } from "vue";
import LedgerOverview, { type OverviewHeroMetrics } from "./LedgerOverview.vue";
import StockHoldings, { type MobileStockHeroState } from "./StockHoldings.vue";
import type { Account, AccountListSummary } from "./ledger";
import { holdingNumber } from "./holdings";
import { signedWholeMoney, wholeMoney } from "./ledgerView";
import { stockTone } from "./stockBook";
import { maskMoney } from "./appPrivacy";
import { decimalToCents } from "./mobileAccountPrefs";
import {
  formatMobileUnitHint,
  signedMetricPercent,
  signedRateText,
} from "./mobileFormat";

const props = defineProps<{
  account: Account;
  listSummary?: AccountListSummary;
  refreshKey: number;
}>();

const emit = defineEmits<{
  changed: [];
  instruments: [];
  ready: [id: string];
  locate: [event: { id: string; date: string; accountId: string }];
  openRecords: [];
}>();

const stockHoldingsRef = ref<InstanceType<typeof StockHoldings>>();
const returnView = ref<"personal" | "manager">("personal");
const stockHero = ref<MobileStockHeroState>();
const overviewMetrics = ref<OverviewHeroMetrics>();

watch(
  () => props.account.id,
  () => {
    stockHero.value = undefined;
    overviewMetrics.value = undefined;
  },
);

const isSnapshotOnly = computed(() => {
  if (stockHero.value && !stockHero.value.loading) {
    return stockHero.value.fromRecords;
  }
  if (stockHero.value?.displayAssets !== undefined) {
    return stockHero.value.fromRecords;
  }
  if (props.listSummary) {
    return !props.listSummary.has_stock_book;
  }
  return false;
});

const displayAssets = computed(() => {
  if (stockHero.value?.displayAssets !== undefined) {
    return stockHero.value.displayAssets;
  }
  return (
    props.listSummary?.latest_assets ?? overviewMetrics.value?.latestAssets
  );
});

const displayAssetsText = computed(() => {
  const val = displayAssets.value;
  if (val == null) return "—";
  return maskMoney(
    isSnapshotOnly.value ? holdingNumber(val, 2) : wholeMoney(val),
  );
});

const assetsUnitHint = computed(() =>
  formatMobileUnitHint(displayAssets.value, false),
);

const heroProfitValue = computed(() => {
  if (!isSnapshotOnly.value) {
    return stockHero.value?.accountProfit ?? null;
  }
  if (overviewMetrics.value?.profit?.value != null) {
    return overviewMetrics.value.profit.value;
  }
  return props.listSummary?.profit ?? null;
});

const profitUnitHint = computed(() =>
  formatMobileUnitHint(heroProfitValue.value, true),
);

const snapshotRateValue = computed(() => {
  if (!isSnapshotOnly.value) return null;
  const metric = overviewMetrics.value?.rate;
  if (metric && metric.value !== null) {
    return {
      raw: metric.value,
      text: signedMetricPercent(metric),
    };
  }
  const fallback = props.listSummary?.return_rate;
  if (fallback != null && returnView.value === "personal") {
    return { raw: fallback, text: signedRateText(fallback) };
  }
  return null;
});

const snapshotAnnualValue = computed(() => {
  if (!isSnapshotOnly.value) return null;
  const metric = overviewMetrics.value?.annual;
  if (metric && metric.value !== null) {
    return {
      raw: metric.value,
      text: signedMetricPercent(metric),
    };
  }
  return null;
});

const positionRatio = computed(() => {
  const pos = decimalToCents(stockHero.value?.positionsValue);
  const total = decimalToCents(stockHero.value?.totalAssets);
  if (pos === null || total === null || total <= 0n) {
    return { text: "—", width: null as string | null };
  }
  const permille = (pos * 1000n + total / 2n) / total;
  const clamped = permille < 0n ? 0n : permille > 1000n ? 1000n : permille;
  const whole = clamped / 10n;
  const tenth = clamped % 10n;
  const text = whole >= 100n ? "100%" : `${whole}.${tenth}%`;
  const pct = Number(clamped) / 10;
  return {
    text,
    width: pct <= 0 ? "0%" : `${Math.min(100, Math.max(3, Math.round(pct)))}%`,
  };
});

const recordSummary = computed(
  () => stockHero.value?.recordSummary ?? props.listSummary,
);

const recordCount = computed(
  () => recordSummary.value?.row_count ?? props.listSummary?.row_count ?? null,
);

function toneClass(value: string | null | undefined): string {
  const t = stockTone(value ?? null);
  if (t === "stock-gain") return "m-hero-up";
  if (t === "stock-loss") return "m-hero-down";
  return "";
}

function refreshPrices() {
  stockHoldingsRef.value?.refreshPrices();
}

defineExpose({ refreshPrices });
</script>

<template>
  <div class="m-account-unified" data-test="mobile-account-unified">
    <section class="m-hero-card m-unified-hero" aria-label="账户资产与收益概览">
      <div class="m-hero-top">
        <span class="m-hero-label">
          <span>{{ isSnapshotOnly ? "账本总资产" : "账户总资金" }}</span>
          <em class="m-hero-ccy">{{ account.currency }}</em>
          <small v-if="assetsUnitHint" class="m-hero-unit-hint"
            >约 {{ maskMoney(assetsUnitHint) }}</small
          >
        </span>
        <div class="m-unified-hero-right">
          <span
            v-if="isSnapshotOnly"
            class="m-hero-date-badge"
            data-test="asset-observation"
          >
            {{
              recordSummary?.latest_asset_date
                ? `截至 ${recordSummary.latest_asset_date}`
                : "暂无总资产记录"
            }}
          </span>
          <span
            v-else-if="stockHero?.loading"
            class="m-hero-status"
            role="status"
            aria-label="正在读取持仓"
          >
            {{
              stockHero.manual
                ? "刷新报价中…"
                : stockHero.displayAssets != null
                  ? "同步行情…"
                  : "读取中…"
            }}
          </span>
          <span
            v-else-if="stockHero?.priceNotice"
            class="m-hero-status"
            role="status"
          >
            {{ stockHero.priceNotice }}
          </span>
          <span
            v-else-if="stockHero?.error"
            class="m-hero-status is-warn"
            role="status"
          >
            读取失败
          </span>
          <button
            v-else-if="!isSnapshotOnly && stockHero?.hasHoldingsOrClosed"
            type="button"
            class="m-hero-refresh-pill"
            aria-label="刷新实时报价"
            @click="refreshPrices"
          >
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              aria-hidden="true"
            >
              <path
                d="M13.5 8a5.5 5.5 0 11-1.6-3.9M13.5 2.5v2.8h-2.8"
                stroke="currentColor"
                stroke-width="1.5"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
            <span>刷新行情</span>
          </button>
        </div>
      </div>

      <div class="m-hero-figure">
        <strong>{{ displayAssetsText }}</strong>
      </div>

      <div class="m-unified-return-strip">
        <span class="m-unified-profit" data-test="hero-account-profit">
          <span class="m-unified-ret-label">{{
            isSnapshotOnly ? "累计收益" : "持仓账本盈亏"
          }}</span>
          <strong :class="toneClass(heroProfitValue)">{{
            heroProfitValue != null
              ? maskMoney(signedWholeMoney(heroProfitValue))
              : "—"
          }}</strong>
          <small
            v-if="profitUnitHint"
            class="m-unified-unit-sub"
            :class="toneClass(heroProfitValue)"
          >
            {{ maskMoney(profitUnitHint) }}
          </small>
        </span>
        <template v-if="isSnapshotOnly">
          <span
            v-if="snapshotRateValue"
            class="m-unified-rate-pill"
            :class="
              snapshotRateValue.raw.startsWith('-')
                ? 'is-down'
                : /[1-9]/.test(snapshotRateValue.raw)
                  ? 'is-up'
                  : ''
            "
          >
            {{ snapshotRateValue.text }}
          </span>
          <span v-if="snapshotAnnualValue" class="m-unified-annual">
            <span class="m-unified-ret-label">{{
              returnView === "personal" ? "年化" : "TWR年化"
            }}</span>
            <strong :class="toneClass(snapshotAnnualValue.raw)">{{
              snapshotAnnualValue.text
            }}</strong>
          </span>
        </template>
      </div>

      <p
        v-if="!isSnapshotOnly && stockHero && stockHero.complete === false"
        class="m-hero-note"
      >
        {{
          stockHero.positionsValue === null
            ? "部分报价或汇率暂缺"
            : "部分估值暂缺，总资金及仓位暂不可算"
        }}
      </p>

      <div class="m-hero-stats">
        <template v-if="isSnapshotOnly">
          <div class="m-hero-stat">
            <span class="m-hero-stat-label">累计转入</span>
            <strong class="m-hero-stat-val">{{
              maskMoney(wholeMoney(recordSummary?.total_in))
            }}</strong>
          </div>
          <div class="m-hero-stat">
            <span class="m-hero-stat-label">累计转出</span>
            <strong class="m-hero-stat-val">{{
              maskMoney(wholeMoney(recordSummary?.total_out))
            }}</strong>
          </div>
          <div class="m-hero-stat">
            <span class="m-hero-stat-label">记录笔数</span>
            <strong class="m-hero-stat-val">{{
              recordCount !== null ? `${recordCount} 条` : "—"
            }}</strong>
          </div>
        </template>
        <template v-else>
          <div class="m-hero-stat">
            <span class="m-hero-stat-label">持仓市值</span>
            <strong class="m-hero-stat-val">{{
              maskMoney(wholeMoney(stockHero?.positionsValue))
            }}</strong>
          </div>
          <div class="m-hero-stat">
            <span class="m-hero-stat-label">现金余额</span>
            <strong class="m-hero-stat-val">{{
              stockHero?.heroCashDisplay.primary === "分币种"
                ? "分币种"
                : maskMoney(stockHero?.heroCashDisplay.primary ?? "—")
            }}</strong>
          </div>
          <div class="m-hero-stat">
            <span class="m-hero-stat-label">当前仓位</span>
            <strong class="m-hero-stat-val">{{ positionRatio.text }}</strong>
          </div>
        </template>
      </div>

      <div
        v-if="!isSnapshotOnly && positionRatio.width !== null"
        class="m-hero-pos-track"
        aria-hidden="true"
      >
        <i class="m-hero-pos-fill" :style="{ width: positionRatio.width }" />
      </div>

      <div
        v-if="
          !isSnapshotOnly &&
          stockHero?.heroCashDisplay.showBreakdown &&
          stockHero.cashTotals.length
        "
        class="m-hero-cash-bar"
        aria-label="原币现金明细"
      >
        <span class="m-hero-cash-tag">原币现金</span>
        <span class="m-hero-cash-items">
          <span
            v-for="t in stockHero.cashTotals"
            :key="t.currency"
            class="m-hero-cash-item"
          >
            {{ maskMoney(wholeMoney(t.amount)) }} <em>{{ t.currency }}</em>
          </span>
        </span>
      </div>
    </section>

    <LedgerOverview
      :key="`overview-${account.id}`"
      :account="account"
      :refresh-key="refreshKey"
      embedded
      :external-view="returnView"
      @update:view="returnView = $event"
      @metrics="overviewMetrics = $event"
      @locate="emit('locate', $event)"
    />

    <section
      class="lp-holdings"
      aria-label="账户持仓"
      data-test="account-holdings"
    >
      <StockHoldings
        ref="stockHoldingsRef"
        :key="`stock-${account.id}`"
        :account="account"
        :refresh-key="refreshKey"
        hide-hero
        @hero-state="stockHero = $event"
        @changed="
          emit('changed');
          emit('instruments');
        "
        @ready="emit('ready', $event)"
      />
    </section>

    <button
      type="button"
      class="m-glass-panel m-records-entry"
      data-test="open-records-footer"
      @click="emit('openRecords')"
    >
      <span>资金与总资产历史记录</span>
      <span class="m-records-entry-right">
        <small v-if="recordCount !== null">{{ recordCount }} 条</small>
        <span class="m-row-chevron" aria-hidden="true">›</span>
      </span>
    </button>
  </div>
</template>
