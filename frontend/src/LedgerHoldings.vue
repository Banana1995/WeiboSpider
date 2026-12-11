<script setup lang="ts">
import { ref } from "vue";
import StockHoldings from "./StockHoldings.vue";
import { type Account, type Instrument } from "./ledger";
import { useLedgerWorkspace } from "./useLedgerWorkspace";

defineProps<{
  account?: Account;
  accounts: Account[];
  instruments: Instrument[];
  instrumentsError: string;
  instrumentsLoading: boolean;
  refreshKey: number;
}>();
const emit = defineEmits<{
  locked: [boolean];
  create: [];
  instruments: [];
  changed: [];
  ready: [id: string];
}>();
const { locked } = useLedgerWorkspace();
const stockHoldings = ref<InstanceType<typeof StockHoldings>>();
function openTrade(mode: "buy" | "cash" = "buy") {
  stockHoldings.value?.openAction(mode);
}
function refreshPrices() {
  stockHoldings.value?.refreshPrices();
}
defineExpose({ openTrade, refreshPrices });
</script>

<template>
  <section
    class="lp-holdings"
    :class="{ 'lp-management-body': !account }"
    aria-label="账户持仓"
    data-test="account-holdings"
  >
    <template v-if="account">
      <StockHoldings
        ref="stockHoldings"
        :key="account.id"
        :account="account"
        :refresh-key="refreshKey"
        @changed="
          emit('changed');
          emit('instruments');
        "
        @ready="emit('ready', $event)"
      />
    </template>
    <div v-else class="lp-empty">
      <p>先创建账户，再添加持仓。</p>
      <button :disabled="locked" @click="emit('create')">新建账户</button>
    </div>
  </section>
</template>
