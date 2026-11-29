<script setup lang="ts">
import { computed } from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import { holdingMoney, holdingNumber } from "./holdings";
import { stockTone, type ClosedItem } from "./stockBook";

const props = defineProps<{ item: ClosedItem; accountCurrency: string }>();
defineEmits<{ close: [] }>();

const record = computed(() => props.item.closed!);
const currency = computed(() => record.value.currency ?? props.accountCurrency);
const flowLabels: Record<string, string> = {
  buy: "买入",
  subscribe: "申购",
  sell: "卖出",
  dividend: "股息入账",
  tax: "红利税",
};
const signed = (s: string | null) =>
  s == null
    ? "—"
    : `${stockTone(s) === "stock-gain" ? "+" : ""}${holdingMoney(s)}`;
const flowDetail = (flow: { kind: string; quantity: string; price: string }) =>
  flow.kind === "subscribe"
    ? `${holdingNumber(flow.quantity)} 份 × ${holdingNumber(flow.price)}`
    : flow.kind === "buy" || flow.kind === "sell"
      ? `${holdingNumber(flow.quantity)} 股 × ${holdingNumber(flow.price)}`
      : flow.kind === "dividend"
        ? `每股 ${holdingNumber(flow.price)}`
        : "现金扣除";
</script>

<template>
  <LedgerDialog
    class="stock-detail-dialog stock-closed-dialog"
    :title="props.item.instrument.name"
    :caption="`已清仓 · ${props.item.instrument.code}.${props.item.instrument.market}${props.item.channel ? ` · ${props.item.channel}` : ''}`"
    :show-write-status="false"
    @close="$emit('close')"
  >
    <template #title-extra>
      <span class="stock-closed-status">
        已于 {{ record.closed_on }} 清仓
      </span>
      <span v-if="record.new_stock" class="stock-new-badge">新股</span>
    </template>
    <div class="lp-dialog-body stock-closed-body">
      <section class="stock-closed-hero" aria-label="清仓结果">
        <div class="stock-closed-result">
          <span class="stock-closed-label"
            >总盈亏 <small>{{ currency }}</small></span
          >
          <strong
            class="stock-closed-profit"
            :class="stockTone(record.profit)"
            >{{ signed(record.profit) }}</strong
          >
          <span class="stock-closed-rate" :class="stockTone(record.profit)"
            >收益率 {{ record.profit_rate }}%</span
          >
        </div>
        <dl class="stock-closed-facts">
          <div>
            <dt>持有区间</dt>
            <dd>{{ record.opened_on }} ~ {{ record.closed_on }}</dd>
            <small v-if="record.holding_days"
              >持有 {{ record.holding_days }} 天</small
            >
          </div>
          <div>
            <dt>清仓数量</dt>
            <dd>{{ holdingNumber(record.quantity) }} 股</dd>
          </div>
        </dl>
        <div class="stock-closed-figures">
          <div>
            <span>累计收入</span>
            <strong>{{ holdingMoney(record.income) }}</strong>
            <small>{{ currency }}</small>
          </div>
          <div>
            <span>累计支出</span>
            <strong>{{ holdingMoney(record.expense) }}</strong>
            <small>{{ currency }}</small>
          </div>
          <div>
            <span>交易费用</span>
            <strong>{{ holdingMoney(record.fees) }}</strong>
            <small>{{ currency }}</small>
          </div>
        </div>
      </section>

      <section class="stock-closed-flows" aria-label="流水明细">
        <header class="stock-closed-flows-head">
          <h3>流水明细</h3>
          <span v-if="record.flows.length"
            >{{ record.flows.length }} 笔 · 金额 {{ currency }}</span
          >
        </header>
        <p v-if="!record.flows.length" class="lp-empty">
          这条记录只保存了汇总，没有逐笔流水。
        </p>
        <template v-else>
          <div class="stock-closed-flow-columns" aria-hidden="true">
            <span>类型</span>
            <span>日期</span>
            <span>明细</span>
            <span class="stock-closed-num">费用</span>
            <span class="stock-closed-num">金额</span>
          </div>
          <article
            v-for="(flow, index) in record.flows"
            :key="index"
            class="stock-closed-flow"
            :class="`stock-trade-${flow.kind === 'subscribe' ? 'buy' : flow.kind}`"
          >
            <span class="stock-trade-badge">{{ flowLabels[flow.kind] }}</span>
            <span class="stock-closed-date">{{ flow.date }}</span>
            <span class="stock-closed-detail">{{ flowDetail(flow) }}</span>
            <span class="stock-closed-num stock-closed-fee">{{
              holdingNumber(flow.fee, 2)
            }}</span>
            <strong class="stock-closed-num stock-closed-amount"
              >{{ flow.kind === "tax" ? "−" : ""
              }}{{ holdingMoney(flow.amount) }}</strong
            >
          </article>
        </template>
      </section>

      <div class="stock-closed-foot">
        <p class="stock-closed-note">
          来自券商历史已清仓页面，仅做历史归因，不进入当前持仓、当前轮成本或账户资金流。
        </p>
        <p v-if="record.source" class="stock-closed-source">
          <span>来源</span>{{ record.source }}
        </p>
      </div>
      <details class="stock-method stock-closed-method">
        <summary>金额与统计口径</summary>
        <p>
          金额按 {{ currency }}（记录币种）汇总；价格为{{
            props.item.instrument.currency
          }}计价。累计收入、累计支出与总盈亏按券商页面原值展示，不保证是简单相减关系，以券商总盈亏为准。
        </p>
      </details>
    </div>
  </LedgerDialog>
</template>
