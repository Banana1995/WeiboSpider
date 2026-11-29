<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import { decimal, type Currency } from "./ledger";
import { maxAccountChannels, validChannelName } from "./ledgerChannels";
import { money } from "./ledgerView";
import type { useLedgerAssetDraft } from "./useLedgerAssetDraft";

type AssetDraft = ReturnType<typeof useLedgerAssetDraft>;
const props = defineProps<{
  draft: AssetDraft;
  currency: Currency;
  totalLabel: string;
  unavailable: boolean;
}>();
const amountInput = ref<HTMLInputElement>();
const nameInput = ref<HTMLInputElement>();
const amount = computed({
  get: () => props.draft.active?.amount ?? props.draft.direct,
  set: (value: string) => props.draft.setAmount(value),
});
const name = computed({
  get: () => props.draft.rawName,
  set: (value: string) => props.draft.setName(value),
});
const amountLabel = computed(() =>
  props.draft.active
    ? `${props.draft.active.name || "新渠道"}余额`
    : props.totalLabel,
);
const scopes = computed(() => [
  { key: null, name: "不分渠道" },
  ...props.draft.choices,
]);
const included = computed(
  () => new Set(props.draft.rows.map((row) => row.key)),
);
const unrecorded = computed(() =>
  props.draft.choices
    .filter((item) => !included.value.has(item.key))
    .map((item) => item.name),
);
function rowStatus(row: AssetDraft["rows"][number]) {
  if (!validChannelName(row.name)) return "待填渠道名";
  if (
    props.draft.rows.some(
      (other) => other.key !== row.key && other.name === row.name,
    )
  )
    return "渠道重名";
  if (!row.amount) return "待填金额";
  if (!decimal(row.amount, 2) || row.amount.startsWith("-")) return "金额无效";
  if (row.entered) return "本次填写";
  return props.draft.editing ? "原记录" : `沿用 ${props.draft.sourceDate}`;
}
async function focusAmount() {
  await nextTick();
  amountInput.value?.focus();
  amountInput.value?.select();
}
function select(key: string | number | null) {
  props.draft.select(key);
  void focusAmount();
}
async function add() {
  props.draft.add();
  await nextTick();
  nameInput.value?.focus();
}
</script>

<template>
  <section class="lp-asset-fields" aria-label="资产记录">
    <div class="lp-choice">
      <span class="lp-choice-label">资产渠道</span>
      <div class="lp-chip-group" role="group" aria-label="资产渠道">
        <span
          v-for="(item, i) in scopes"
          :key="item.key ?? -1"
          class="lp-asset-scope"
        >
          <button
            type="button"
            :aria-pressed="draft.state.active === item.key"
            :disabled="
              item.key !== null &&
              (unavailable ||
                (!included.has(item.key) &&
                  draft.rows.length >= maxAccountChannels))
            "
            @click="select(draft.state.active === item.key ? null : item.key)"
          >
            {{ item.name || "新渠道" }}
          </button>
          <button
            v-if="i === scopes.length - 1"
            type="button"
            class="lp-chip-add"
            aria-label="新增渠道"
            title="新增渠道"
            :disabled="unavailable || draft.rows.length >= maxAccountChannels"
            @click="add"
          >
            ＋
          </button>
        </span>
      </div>
    </div>
    <label v-if="typeof draft.state.active === 'number'"
      >新渠道名称
      <input
        ref="nameInput"
        v-model="name"
        :disabled="unavailable"
        maxlength="128"
        required
        placeholder="填写渠道名称"
      />
    </label>
    <div class="lp-asset-amount">
      <label>
        <span
          >{{ amountLabel }} <small>{{ currency }}</small></span
        >
        <input
          ref="amountInput"
          v-model="amount"
          :disabled="draft.state.active !== null && unavailable"
          :aria-label="amountLabel"
          inputmode="decimal"
          placeholder="0.00"
          required
        />
      </label>
      <div v-if="draft.active && !unavailable" class="lp-asset-reference">
        <small v-if="draft.active.previous !== undefined">
          {{ draft.editing ? "原记录" : "上次记录" }}（{{
            draft.sourceDate
          }}）：{{ money(draft.active.previous) }} {{ draft.sourceCurrency }}
        </small>
        <button
          v-if="
            draft.active.previous === undefined ||
            (draft.sameCurrency && draft.active.entered)
          "
          type="button"
          class="lp-text-button"
          @click="
            draft.undo();
            focusAmount();
          "
        >
          {{
            draft.active.previous === undefined ? "移出本次记录" : "恢复原金额"
          }}
        </button>
      </div>
      <small v-else-if="draft.state.active === null" class="lp-field-hint"
        >只记总额可直接保存；点渠道可分别填写余额。</small
      >
    </div>
    <section
      v-if="draft.active && !unavailable"
      class="lp-channel-sum"
      aria-label="本次渠道汇总"
    >
      <h3>
        本次渠道汇总 <small>{{ currency }}</small>
      </h3>
      <p
        v-if="
          !draft.sameCurrency &&
          draft.rows.some((row) => row.previous !== undefined)
        "
        class="lp-field-hint"
      >
        参考金额为 {{ draft.sourceCurrency }}，请用
        {{ currency }} 填写各渠道余额。
      </p>
      <ul class="lp-asset-lines">
        <li
          v-for="row in draft.rows"
          :key="row.key"
          :class="{ 'lp-asset-current': draft.state.active === row.key }"
        >
          <span>{{ row.name || "新渠道" }}</span>
          <small>{{ rowStatus(row) }}</small>
          <span class="lp-asset-number">{{ money(row.amount) }}</span>
        </li>
      </ul>
      <small v-if="unrecorded.length"
        >未记余额，不计入：{{ unrecorded.join("、") }}</small
      >
      <div class="lp-channel-total">
        <span>{{ totalLabel }}</span>
        <output aria-live="polite">{{
          draft.sum === null ? "待核对" : money(draft.sum)
        }}</output
        ><small v-if="draft.sum !== null">{{ currency }}</small>
      </div>
    </section>
  </section>
</template>
