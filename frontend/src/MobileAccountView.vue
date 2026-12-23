<script setup lang="ts">
import { computed, ref, watch } from "vue";
import LedgerOverview, { type OverviewHeroMetrics } from "./LedgerOverview.vue";
import StockHoldings, { type MobileStockHeroState } from "./StockHoldings.vue";
import type { Account, AccountListSummary } from "./ledger";
import { holdingNumber } from "./holdings";
import { returnPercent } from "./ledgerReturns";
import { signedWholeMoney, wholeMoney } from "./ledgerView";
import { stockTone } from "./stockBook";
import { maskMoney } from "./appPrivacy";
import { decimalToCents } from "./mobileAccountPrefs";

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

const heroProfitValue = computed(() => {
  if (!isSnapshotOnly.value && stockHero.value?.accountProfit != null) {
    return stockHero.value.accountProfit;
  }
  if (overviewMetrics.value?.profit?.value != null) {
    return overviewMetrics.value.profit.value;
  }
  return props.listSummary?.profit ?? null;
});

const heroRateValue = computed(() => {
  const metric = overviewMetrics.value?.rate;
  if (metric && metric.value !== null) {
    return {
      raw: metric.value,
      text: returnPercent(metric.value, metric.percentage),
    };
  }
  const fallback = props.listSummary?.return_rate;
  if (fallback != null && returnView.value === "personal") {
    const text = fallback.startsWith("-") ? `${fallback}%` : `+${fallback}%`;
    return { raw: fallback, text };
  }
  return null;
});

const heroAnnualValue = computed(() => {
  const metric = overviewMetrics.value?.annual;
  if (metric && metric.value !== null) {
    return {
      raw: metric.value,
      text: returnPercent(metric.value, metric.percentage),
    };
  }
  return null;
});

const positionRatioText = computed(() => {
  const pos = decimalToCents(stockHero.value?.positionsValue);
  const total = decimalToCents(stockHero.value?.totalAssets);
  if (pos === null || total === null || total <= 0n) return "—";
  const permille = (pos * 1000n + total / 2n) / total;
  const whole = permille / 10n;
  const tenth = permille % 10n;
  return `${whole}.${tenth}%`;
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
          {{ isSnapshotOnly ? "账本总资产" : "账户总资金" }}
          <em class="m-hero-ccy">{{ account.currency }}</em>
        </span>
        <div class="m-unified-hero-right">
          <span
            v-if="stockHero?.loading"
            class="m-hero-status"
            role="status"
            aria-label="正在读取持仓"
          >
            {{
              stockHero.manual
                ? "刷新报价中…"
                : stockHero.displayAssets != null
                  ? "更新行情…"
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
          <div
            class="m-mode-pills m-hero-view-pills"
            role="group"
            aria-label="收益视角"
          >
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="returnView === 'personal'"
              @click="returnView = 'personal'"
            >
              个人
            </button>
            <button
              type="button"
              class="m-mode-pill"
              :aria-pressed="returnView === 'manager'"
              @click="returnView = 'manager'"
            >
              经理
            </button>
          </div>
        </div>
      </div>

      <div class="m-hero-figure">
        <strong>{{ displayAssetsText }}</strong>
      </div>

      <div class="m-unified-return-strip">
        <span class="m-unified-profit" data-test="hero-account-profit">
          <span class="m-unified-ret-label">累计收益</span>
          <strong :class="toneClass(heroProfitValue)">{{
            heroProfitValue != null
              ? maskMoney(signedWholeMoney(heroProfitValue))
              : "—"
          }}</strong>
        </span>
        <span
          v-if="heroRateValue"
          class="m-unified-rate-pill"
          :class="heroRateValue.raw.startsWith('-') ? 'is-down' : 'is-up'"
        >
          {{ heroRateValue.text }}
        </span>
        <span class="m-unified-annual" data-test="annual-return">
          <span class="m-unified-ret-label">{{
            returnView === "personal" ? "年化" : "TWR年化"
          }}</span>
          <strong :class="toneClass(heroAnnualValue?.raw)">{{
            heroAnnualValue ? heroAnnualValue.text : "—"
          }}</strong>
        </span>
      </div>

      <p
        v-if="isSnapshotOnly"
        class="m-hero-note m-hero-note-calm"
        data-test="asset-observation"
      >
        {{
          recordSummary?.latest_asset_date
            ? `最近记录 · ${recordSummary.latest_asset_date}`
            : "暂无总资产记录"
        }}
      </p>
      <p
        v-else-if="stockHero && stockHero.complete === false"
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
            <strong class="m-hero-stat-val">{{ positionRatioText }}</strong>
          </div>
        </template>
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
      :collapse-annual="!isSnapshotOnly"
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
