<script setup lang="ts">
import { computed } from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import { holdingMoney, holdingNumber } from "./holdings";
import { stockTone } from "./stockBook";
import type { ClosedGroup, ClosedRound } from "./closedPositions";

const props = defineProps<{ group: ClosedGroup; accountCurrency: string }>();
defineEmits<{ close: [] }>();

const currency = computed(() => props.group.currency ?? props.accountCurrency);
const rounds = computed(() => props.group.rounds);
// Rounds read as a history: the oldest close first, numbered from one.
const ordered = computed(() => [...rounds.value].reverse());
const merged = computed(() => rounds.value.length > 1);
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
const rate = (s: string | null) => (s == null ? "—" : `${s}%`);
const roundLabel = (index: number) => `第 ${index + 1} 轮`;
const flowDetail = (flow: { kind: string; quantity: string; price: string }) =>
  flow.kind === "subscribe"
    ? `${holdingNumber(flow.quantity)} 份 × ${holdingNumber(flow.price)}`
    : flow.kind === "buy" || flow.kind === "sell"
      ? `${holdingNumber(flow.quantity)} 股 × ${holdingNumber(flow.price)}`
      : flow.kind === "dividend"
        ? `每股 ${holdingNumber(flow.price)}`
        : "现金扣除";
const roundCurrency = (round: ClosedRound) =>
  round.record.currency ?? props.group.instrument.currency;
</script>

<template>
  <LedgerDialog
    class="stock-detail-dialog stock-closed-dialog"
    :title="props.group.instrument.name"
    :caption="`已清仓 · ${props.group.instrument.code}.${props.group.instrument.market}${merged ? ` · ${rounds.length} 轮` : ''}`"
    :show-write-status="false"
    @close="$emit('close')"
  >
    <template #title-extra>
      <span class="stock-closed-status"> 已于 {{ group.closedOn }} 清仓 </span>
      <span v-if="group.newStock" class="stock-new-badge">新股</span>
    </template>
    <div class="lp-dialog-body stock-closed-body">
      <section class="stock-closed-hero" aria-label="清仓结果">
        <div class="stock-closed-result">
          <span class="stock-closed-label"
            >总盈亏 <small>{{ currency }}</small></span
          >
          <strong
            class="stock-closed-profit"
            :class="stockTone(group.profit)"
            >{{ signed(group.profit) }}</strong
          >
          <span class="stock-closed-rate" :class="stockTone(group.profit)"
            >收益率 {{ rate(group.profitRate) }}</span
          >
        </div>
        <dl class="stock-closed-facts">
          <div>
            <dt>{{ merged ? "清仓区间" : "持有区间" }}</dt>
            <dd>{{ group.openedOn }} ~ {{ group.closedOn }}</dd>
            <small v-if="merged">共 {{ rounds.length }} 轮</small>
            <small v-else-if="rounds[0]?.record.holding_days"
              >持有 {{ rounds[0].record.holding_days }} 天</small
            >
          </div>
          <div>
            <dt>{{ merged ? "累计清仓数量" : "清仓数量" }}</dt>
            <dd>{{ holdingNumber(group.quantity) }} 股</dd>
            <small v-if="merged">各轮合计</small>
          </div>
        </dl>
        <div class="stock-closed-figures">
          <div>
            <span>累计收入</span>
            <strong>{{ holdingMoney(group.income) }}</strong>
            <small>{{ currency }}</small>
          </div>
          <div>
            <span>累计支出</span>
            <strong>{{ holdingMoney(group.expense) }}</strong>
            <small>{{ currency }}</small>
          </div>
          <div>
            <span>交易费用</span>
            <strong>{{ holdingMoney(group.fees) }}</strong>
            <small>{{ currency }}</small>
          </div>
        </div>
      </section>

      <section
        v-for="(round, index) in ordered"
        :key="round.item.id"
        class="stock-closed-round"
        :aria-label="merged ? roundLabel(index) : '流水明细'"
      >
        <header v-if="merged" class="stock-closed-round-head">
          <div class="stock-closed-round-title">
            <span class="stock-closed-round-badge">{{
              roundLabel(index)
            }}</span>
            <strong
              >{{ round.record.opened_on }} ~
              {{ round.record.closed_on }}</strong
            >
            <small>{{ holdingNumber(round.record.quantity) }} 股</small>
            <small v-if="round.item.channel">{{ round.item.channel }}</small>
            <span v-if="round.record.new_stock" class="stock-new-badge"
              >新股</span
            >
          </div>
          <div
            class="stock-closed-round-profit"
            :class="stockTone(round.record.profit)"
          >
            <strong>{{ signed(round.record.profit) }}</strong>
            <small>{{ rate(round.record.profit_rate) }}</small>
          </div>
        </header>
        <dl v-if="merged" class="stock-closed-round-figures">
          <div>
            <dt>收入</dt>
            <dd>{{ holdingMoney(round.record.income) }}</dd>
          </div>
          <div>
            <dt>支出</dt>
            <dd>{{ holdingMoney(round.record.expense) }}</dd>
          </div>
          <div>
            <dt>交易费用</dt>
            <dd>{{ holdingMoney(round.record.fees) }}</dd>
          </div>
        </dl>
        <section class="stock-closed-flows" aria-label="流水明细">
          <header class="stock-closed-flows-head">
            <h3>流水明细</h3>
            <span v-if="round.record.flows.length"
              >{{ round.record.flows.length }} 笔 · 金额
              {{ roundCurrency(round) }}</span
            >
          </header>
          <p v-if="!round.record.flows.length" class="lp-empty">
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
              v-for="(flow, flowIndex) in round.record.flows"
              :key="flowIndex"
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
      </section>

      <details class="stock-method stock-closed-method">
        <summary>金额与统计口径</summary>
        <p>
          金额按 {{ currency }}（记录币种）汇总；价格为{{
            props.group.instrument.currency
          }}计价。累计收入、累计支出与总盈亏按券商页面原值展示，不保证是简单相减关系，以券商总盈亏为准。
        </p>
      </details>
    </div>
  </LedgerDialog>
</template>
