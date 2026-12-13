<script setup lang="ts">
import { maskMoney } from "./appPrivacy";
import { holdingNumber } from "./holdings";
import type { DividendChannel, DividendEvent } from "./stockBook";

defineProps<{ event: DividendEvent; parts?: DividendChannel[] }>();
</script>

<template>
  <div v-if="parts?.length" class="dividend-channels">
    <div class="dividend-basis">
      渠道分配 ·
      <template
        v-if="event.market === 'HK' || event.record_date > event.ex_date"
        >按除息前持股</template
      >
      <template v-else>按 {{ event.record_date }} 登记持股</template>
    </div>
    <ul aria-label="分红渠道明细">
      <li v-for="part in parts" :key="part.channel">
        <span>{{ part.channel || "未标注渠道" }}</span>
        <span>{{ holdingNumber(part.quantity) }} 股</span>
        <b
          >{{ maskMoney(holdingNumber(part.amount, 2)) }}
          {{ event.currency }}</b
        >
      </li>
    </ul>
  </div>
</template>

<style scoped>
.dividend-channels {
  grid-column: 1 / -1;
  min-width: 0;
  font-size: 0.8125rem;
  line-height: 1.6;
  font-variant-numeric: tabular-nums;
}
.dividend-basis {
  color: var(--lp-muted, var(--m-muted));
}
ul {
  list-style: none;
  margin: 3px 0 0;
  padding: 0;
}
li {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 0.8fr) minmax(0, 1.25fr);
  gap: 8px;
  overflow-wrap: anywhere;
}
li > :not(:first-child) {
  text-align: right;
}
b {
  font-weight: 550;
}
</style>
