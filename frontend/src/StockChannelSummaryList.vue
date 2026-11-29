<script setup lang="ts">
import { computed, ref, useId, watch } from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import { holdingMoney, holdingNumber } from "./holdings";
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
watch(detail, (row) => {
  if (!row) selectedChannel.value = null;
});
const columns = [
  { key: "total_assets", label: "总资产" },
  { key: "positions_value", label: "持仓市值" },
  { key: "cash_value", label: "现金余额" },
  { key: "profit", label: "持仓盈亏" },
] as const satisfies readonly {
  key: keyof StockChannelSummary;
  label: string;
}[];
const signed = (v: string | null) =>
  `${stockTone(v) === "stock-gain" ? "+" : ""}${holdingMoney(v)}`;
</script>

<template>
  <section class="stock-channel-summary" :aria-labelledby="`${id}-heading`">
    <header class="stock-channel-heading">
      <h3 :id="`${id}-heading`">渠道汇总</h3>
      <small>金额折合 {{ book.currency }}</small>
    </header>
    <div class="stock-list-labels" aria-hidden="true">
      <span>券商渠道</span>
      <span v-for="column in columns" :key="column.key">{{ column.label }}</span
      ><span />
    </div>
    <button
      v-for="row in rows"
      :key="row.channel"
      type="button"
      class="stock-grid-line stock-grid-row stock-channel-row"
      aria-haspopup="dialog"
      :disabled="locked"
      @click="selectedChannel = row.channel"
    >
      <span class="stock-identity"
        ><strong>{{ row.name }}</strong
        ><small>{{
          row.holdings.length ? `${row.holdings.length} 只持仓` : "仅现金"
        }}</small></span
      >
      <span v-for="col in columns" :key="col.key">
        <small class="stock-channel-field">{{ col.label }}</small>
        <strong :class="col.key === 'profit' ? stockTone(row.profit) : ''">{{
          col.key === "profit" ? signed(row.profit) : holdingMoney(row[col.key])
        }}</strong>
      </span>
      <span class="stock-chevron" aria-hidden="true">›</span>
    </button>
  </section>

  <LedgerDialog
    v-if="detail"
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
