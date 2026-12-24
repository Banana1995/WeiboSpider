<script setup lang="ts">
import { computed, ref, useId, watch } from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import { holdingMoney, holdingNumber } from "./holdings";
import { signedWholeMoney, wholeMoney } from "./ledgerView";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";
import { marketBadgeClass } from "./mobileFormat";
import {
  stockTone,
  type StockBook,
  type StockChannelSummary,
} from "./stockBook";

const props = defineProps<{ book: StockBook }>();
const { locked } = useLedgerWorkspace();
const selectedChannel = ref<string | null>(null);
const id = useId();
const rows = computed(() => {
  const items = new Map(props.book.items.map((i) => [i.instrument.id, i]));
  return (props.book.channel_summaries ?? []).map((row) => ({
    ...row,
    name: row.channel || "未分渠道",
    cash:
      props.book.cash_balances?.filter((c) => c.channel === row.channel) ?? [],
    holdings: row.holdings.map((h) => ({
      ...h,
      item: items.get(h.instrument_id)!,
    })),
  }));
});
const detail = computed(() =>
  rows.value.find((row) => row.channel === selectedChannel.value),
);
const detailCashDisplay = computed(() => {
  const row = detail.value;
  if (!row) return { primary: "—", showBreakdown: false };
  if (row.cash.length === 1 && row.cash[0]!.currency === props.book.currency) {
    return { primary: wholeMoney(row.cash[0]!.amount), showBreakdown: false };
  }
  if (row.cash.length > 0 && row.cash_value !== null) {
    return { primary: wholeMoney(row.cash_value), showBreakdown: true };
  }
  if (row.cash.length === 1) {
    return {
      primary: `${wholeMoney(row.cash[0]!.amount)} ${row.cash[0]!.currency}`,
      showBreakdown: false,
    };
  }
  if (row.cash.length > 1) {
    return { primary: "分币种", showBreakdown: true };
  }
  return {
    primary: row.cash_value === null ? "未登记" : wholeMoney(row.cash_value),
    showBreakdown: false,
  };
});
watch(detail, (row) => {
  if (!row) selectedChannel.value = null;
});
const facts = [
  { key: "positions_value", label: "持仓市值" },
  { key: "cash_value", label: "现金余额" },
  { key: "profit", label: "持仓盈亏" },
] as const satisfies readonly {
  key: keyof StockChannelSummary;
  label: string;
}[];
const signed = (v: string | null) =>
  `${stockTone(v) === "stock-gain" ? "+" : ""}${holdingMoney(v)}`;
// One tonal family per channel; the cash part of a segment is a lighter tint
// of the same hue so each broker reads as one block in the composition bar.
const palette = [
  "#1766b6",
  "#3d9a8b",
  "#c08a2e",
  "#7a5bb5",
  "#c0564b",
  "#4f7f9f",
];
const tone = (index: number) => palette[index % palette.length]!;
// Display-only shares; amounts themselves stay exact decimal strings.
const amount = (v: string | null) => (v === null ? null : Number(v));
const composition = computed(() => {
  const total = amount(props.book.total_assets);
  if (!total || total <= 0) return null;
  const parts = rows.value.map((row, index) => ({
    channel: row.channel,
    name: row.name,
    color: tone(index),
    positions: amount(row.positions_value),
    cash: amount(row.cash_value),
    positionsValue: row.positions_value,
    cashValue: row.cash_value,
  }));
  if (parts.some((p) => p.positions === null || p.cash === null)) return null;
  return parts.map((p) => ({
    ...p,
    share: ((p.positions! + p.cash!) / total) * 100,
    positionsShare: (p.positions! / total) * 100,
    cashShare: (p.cash! / total) * 100,
  }));
});
const visibleComposition = computed(
  () => composition.value?.filter((p) => p.share > 0) ?? [],
);
const share = (channel: string) => {
  if (rows.value.length <= 1) return "";
  const part = composition.value?.find((p) => p.channel === channel);
  return part ? `${part.share.toFixed(1)}%` : "";
};
</script>

<template>
  <section v-if="appMode" class="m-ch-panel" :aria-labelledby="`${id}-heading`">
    <div class="m-ch-head">
      <h3 :id="`${id}-heading`" class="m-card-heading">券商渠道</h3>
      <span>{{ rows.length }} 个渠道 · 按 {{ book.currency }} 折算</span>
    </div>
    <div
      v-if="visibleComposition.length && rows.length > 1"
      class="m-ch-bar"
      aria-hidden="true"
    >
      <span
        v-for="part in visibleComposition"
        :key="part.channel"
        class="m-ch-bar-seg"
        :style="{ background: part.color, flexGrow: part.share }"
      />
    </div>
    <div class="m-ch-rail" :class="{ 'is-single': rows.length === 1 }">
      <button
        v-for="(row, index) in rows"
        :key="row.channel"
        type="button"
        class="m-ch-card"
        aria-haspopup="dialog"
        :disabled="locked"
        @click="selectedChannel = row.channel"
      >
        <span class="m-ch-card-top">
          <i class="m-ch-dot" :style="{ background: tone(index) }" />
          <strong class="m-ch-name">{{ row.name }}</strong>
          <span v-if="share(row.channel)" class="m-ch-share">{{
            share(row.channel)
          }}</span>
        </span>
        <strong class="m-ch-amount">{{
          maskMoney(
            wholeMoney(
              row.total_assets !== null
                ? row.total_assets
                : row.positions_value,
            ),
          )
        }}</strong>
        <span class="m-ch-sub">
          <template v-if="row.holdings.length">
            <span>{{ row.holdings.length }} 只持仓</span>
            <span
              v-if="row.profit !== null"
              class="m-ch-pnl"
              :class="stockTone(row.profit)"
              >{{ maskMoney(signedWholeMoney(row.profit)) }}</span
            >
          </template>
          <template v-else><span>仅现金账户</span></template>
        </span>
      </button>
    </div>
  </section>
  <section
    v-else
    class="stock-channel-summary"
    :aria-labelledby="`${id}-heading`"
  >
    <header class="stock-section-head stock-channel-heading">
      <h3 :id="`${id}-heading`">渠道汇总</h3>
      <small>{{ rows.length }} 个券商渠道，金额折合 {{ book.currency }}</small>
    </header>
    <div
      v-if="visibleComposition.length && rows.length > 1"
      class="stock-channel-bar"
      aria-hidden="true"
    >
      <span
        v-for="part in visibleComposition"
        :key="part.channel"
        class="stock-channel-segment"
        :style="{ '--seg': part.color, flexGrow: part.share }"
        :title="`${part.name} ${part.share.toFixed(1)}%（持仓 ${holdingMoney(part.positionsValue)} / 现金 ${holdingMoney(part.cashValue)}）`"
        ><i
          v-if="part.positionsShare > 0"
          class="stock-channel-segment-positions"
          :style="{ flexGrow: part.positionsShare }" /><i
          v-if="part.cashShare > 0"
          class="stock-channel-segment-cash"
          :style="{ flexGrow: part.cashShare }"
      /></span>
    </div>
    <div class="stock-channel-tiles">
      <button
        v-for="(row, index) in rows"
        :key="row.channel"
        type="button"
        class="stock-channel-row"
        :style="{ '--seg': tone(index) }"
        aria-haspopup="dialog"
        :disabled="locked"
        @click="selectedChannel = row.channel"
      >
        <span class="stock-channel-name"
          ><strong>{{ row.name }}</strong
          ><small>{{
            row.holdings.length ? `${row.holdings.length} 只持仓` : "仅现金"
          }}</small
          ><span class="stock-channel-meta"
            ><span v-if="share(row.channel)" class="stock-channel-share">{{
              share(row.channel)
            }}</span
            ><span class="stock-channel-chevron" aria-hidden="true"
              >›</span
            ></span
          ></span
        >
        <span class="stock-channel-total"
          ><small>总资产</small
          ><strong>{{ holdingMoney(row.total_assets) }}</strong></span
        >
        <span class="stock-channel-facts">
          <span v-for="fact in facts" :key="fact.key"
            ><small>{{ fact.label }}</small
            ><strong
              :class="fact.key === 'profit' ? stockTone(row.profit) : ''"
              >{{
                fact.key === "profit"
                  ? signed(row.profit)
                  : holdingMoney(row[fact.key])
              }}</strong
            ></span
          >
        </span>
      </button>
    </div>
  </section>

  <LedgerDialog
    v-if="detail && appMode"
    class="stock-detail-dialog m-channel-sheet"
    :title="detail.name"
    :caption="`${detail.holdings.length ? `${detail.holdings.length} 只持仓` : '仅现金'} · ${book.currency}`"
    :show-write-status="false"
    @close="selectedChannel = null"
  >
    <div class="lp-dialog-body m-sheet-body">
      <div class="m-detail-kpis">
        <div class="m-detail-kpi">
          <span>持仓市值</span>
          <strong>{{ maskMoney(wholeMoney(detail.positions_value)) }}</strong>
        </div>
        <div class="m-detail-kpi">
          <span>现金余额</span>
          <strong>{{
            detailCashDisplay.primary === "未登记" ||
            detailCashDisplay.primary === "分币种"
              ? detailCashDisplay.primary
              : maskMoney(detailCashDisplay.primary)
          }}</strong>
        </div>
        <div class="m-detail-kpi">
          <span>持仓盈亏</span>
          <strong :class="stockTone(detail.profit)">{{
            detail.profit === null
              ? "—"
              : maskMoney(signedWholeMoney(detail.profit))
          }}</strong>
        </div>
      </div>
      <div
        v-if="detailCashDisplay.showBreakdown && detail.cash.length"
        class="m-detail-cash-bar"
      >
        <span class="m-hero-cash-tag">原币现金</span>
        <span class="m-hero-cash-items">
          <span
            v-for="c in detail.cash"
            :key="c.currency"
            class="m-hero-cash-item"
          >
            {{ maskMoney(wholeMoney(c.amount)) }} <em>{{ c.currency }}</em>
          </span>
        </span>
      </div>

      <p v-if="!detail.holdings.length" class="m-empty-inline">
        该渠道暂无持仓。
      </p>
      <div v-else class="m-sheet-list">
        <div class="m-list-head m-holdings-grid is-in-sheet">
          <span>名称 / 股数</span>
          <span class="is-right">现价 / 成本</span>
          <span class="is-right">市值 / 盈亏</span>
        </div>
        <div
          v-for="h in detail.holdings"
          :key="h.instrument_id"
          class="m-sheet-holding m-holdings-grid"
        >
          <div class="m-h-col-identity">
            <span class="m-holding-title-line">
              <strong class="m-holding-name">{{
                h.item.instrument.name
              }}</strong>
            </span>
            <span class="m-holding-code-line">
              <span
                class="m-market-badge"
                :class="marketBadgeClass(h.item.instrument.market)"
                >{{ h.item.instrument.market }}</span
              >
              <span class="m-stock-code">{{ h.item.instrument.code }}</span>
            </span>
            <span class="m-stock-qty">{{
              h.quantity === null
                ? "股数待核对"
                : `${holdingNumber(h.quantity)} 股`
            }}</span>
          </div>
          <div class="m-h-col-price">
            <strong class="m-price-live">{{
              holdingNumber(h.item.price)
            }}</strong>
            <span class="m-price-cost">{{
              h.cost === null ? "—" : holdingNumber(h.cost)
            }}</span>
          </div>
          <div class="m-h-col-pnl">
            <span class="m-holding-val-wrap">
              <strong class="m-holding-val">{{
                maskMoney(wholeMoney(h.market_value))
              }}</strong>
              <small
                v-if="h.item.instrument.currency !== book.currency"
                class="m-val-ccy"
                >{{ h.item.instrument.currency }}</small
              >
            </span>
            <span class="m-holding-pnl-amt" :class="stockTone(h.profit)">{{
              h.profit === null ? "—" : maskMoney(signedWholeMoney(h.profit))
            }}</span>
          </div>
        </div>
      </div>
    </div>
  </LedgerDialog>
  <LedgerDialog
    v-else-if="detail"
    class="stock-detail-dialog stock-channel-dialog"
    :title="`${detail.name} · 持仓明细`"
    :show-write-status="false"
    @close="selectedChannel = null"
  >
    <div class="lp-dialog-body">
      <div class="stock-channel-balances">
        <small>原币现金</small>
        <span v-for="c in detail.cash" :key="c.currency"
          >{{ holdingMoney(c.amount) }} <small>{{ c.currency }}</small></span
        >
        <span v-if="!detail.cash.length">{{
          detail.cash_value === null
            ? "未登记"
            : `${holdingMoney(detail.cash_value)} ${book.currency}`
        }}</span>
        <small v-if="detail.cash.length && detail.cash_value === null"
          >汇率暂缺</small
        >
      </div>
      <p v-if="!detail.holdings.length" class="stock-channel-empty">
        该渠道暂无持仓。
      </p>
      <template v-else>
        <div
          class="stock-list-labels stock-channel-detail-labels"
          aria-hidden="true"
        >
          <span>股票</span><span>持有数量</span><span>现价 / 成本</span
          ><span>持仓市值</span><span>持仓盈亏</span>
        </div>
        <div
          v-for="h in detail.holdings"
          :key="h.instrument_id"
          class="stock-grid-line stock-channel-holding"
        >
          <span class="stock-identity"
            ><strong>{{ h.item.instrument.name }}</strong
            ><small
              ><span class="stock-market">{{ h.item.instrument.market }}</span>
              {{ h.item.instrument.code }}</small
            ></span
          >
          <span
            ><small class="stock-channel-field">持有数量</small
            ><strong>{{
              h.quantity === null
                ? "渠道股数待核对"
                : `${holdingNumber(h.quantity)} 股`
            }}</strong></span
          >
          <span
            ><small class="stock-channel-field">现价 / 成本</small
            ><strong>{{ holdingNumber(h.item.price) }}</strong
            ><small>{{
              h.cost === null ? "成本暂缺" : holdingNumber(h.cost)
            }}</small></span
          >
          <span
            ><small class="stock-channel-field">持仓市值</small
            ><strong
              >{{ holdingMoney(h.market_value) }}
              <small
                v-if="h.market_value !== null"
                class="stock-value-currency"
                >{{ h.item.instrument.currency }}</small
              ></strong
            >
            <small
              v-if="h.item.instrument.currency !== book.currency"
              class="stock-value-converted"
              >{{
                h.account_market_value === null
                  ? "折算暂缺"
                  : `≈ ${holdingMoney(h.account_market_value)} ${book.currency}`
              }}</small
            >
          </span>
          <span
            ><small class="stock-channel-field">持仓盈亏</small
            ><strong :class="stockTone(h.profit)"
              >{{ signed(h.profit) }}
              <small v-if="h.profit !== null" class="stock-value-currency">{{
                h.item.instrument.currency
              }}</small></strong
            >
            <small
              v-if="h.item.instrument.currency !== book.currency"
              class="stock-value-converted"
              >{{
                h.account_profit === null
                  ? "折算暂缺"
                  : `≈ ${holdingMoney(h.account_profit)} ${book.currency}`
              }}</small
            ></span
          >
        </div>
      </template>
    </div>
  </LedgerDialog>
</template>
