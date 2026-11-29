<script setup lang="ts">
import { computed } from "vue";
import type { ChannelAsset } from "./accountRecords";
import { channelAssetsTotal } from "./ledgerChannels";
import { money } from "./ledgerView";

const props = withDefaults(
  defineProps<{
    modelValue: ChannelAsset[];
    previous: ChannelAsset[];
    sourceDate: string;
    currency: string;
    known?: string[];
  }>(),
  { known: () => [] },
);
const emit = defineEmits<{ "update:modelValue": [value: ChannelAsset[]] }>();
const total = computed(() => channelAssetsTotal(props.modelValue));
const previous = computed(
  () => new Map(props.previous.map((c) => [c.name, c.amount])),
);
const custom = (name: string) => !props.known.includes(name);
function update(index: number, field: "name" | "amount", event: Event) {
  const value = (event.target as HTMLInputElement).value;
  emit(
    "update:modelValue",
    props.modelValue.map((item, i) =>
      i === index ? { ...item, [field]: value } : item,
    ),
  );
}
function reuse() {
  emit(
    "update:modelValue",
    props.modelValue.map((item) => ({
      ...item,
      amount: previous.value.get(item.name) ?? item.amount,
    })),
  );
}
</script>

<template>
  <section class="lp-channel-editor" aria-label="渠道金额">
    <p v-if="sourceDate || previous.size" class="lp-channel-hint">
      <span v-if="sourceDate">上次渠道记录：{{ sourceDate }}</span>
      <button
        v-if="previous.size"
        type="button"
        class="lp-text-button"
        @click="reuse"
      >
        填入上次金额
      </button>
    </p>
    <div
      v-for="(item, i) in modelValue"
      :key="i"
      class="lp-channel-entry lp-channel-row"
    >
      <div class="lp-channel-entry-head">
        <label v-if="custom(item.name)" class="lp-channel-name">
          <span class="sr-only">渠道名称 {{ i + 1 }}</span>
          <input
            :value="item.name"
            :aria-label="`渠道名称 ${i + 1}`"
            placeholder="渠道名称"
            maxlength="128"
            required
            @input="update(i, 'name', $event)"
          />
        </label>
        <span v-else class="lp-channel-name">{{ item.name }}</span>
        <button
          type="button"
          class="lp-text-button"
          :aria-label="`移除渠道 ${item.name || i + 1}`"
          @click="
            emit(
              'update:modelValue',
              modelValue.filter((_, n) => n !== i),
            )
          "
        >
          移除
        </button>
      </div>
      <label>
        金额 <small>{{ currency }}</small>
        <input
          :value="item.amount"
          :aria-label="`${item.name || `渠道 ${i + 1}`}资产金额`"
          inputmode="decimal"
          placeholder="0.00"
          required
          @input="update(i, 'amount', $event)"
        />
        <small v-if="previous.has(item.name)" class="lp-field-hint"
          >上次：{{ money(previous.get(item.name)) }}</small
        >
      </label>
    </div>
    <p class="lp-channel-total">
      合计资产 <output aria-live="polite">{{ money(total) }}</output>
      <small>{{ currency }}</small>
    </p>
  </section>
</template>
