<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import type { PortfolioBasis } from "./ledgerPortfolios";
import {
  buildPortfolioPieModel,
  type PortfolioPieMode,
} from "./portfolioContributionChart";
import { money, signedWholeMoney, wholeMoney } from "./ledgerView";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";
import type { EChartsType } from "./ledgerEcharts";

const props = defineProps<{
  basis: PortfolioBasis;
  mode: PortfolioPieMode;
  selectedId: string;
}>();

const emit = defineEmits<{
  select: [accountId: string];
  switchMode: [mode: PortfolioPieMode];
}>();

const chartEl = ref<HTMLDivElement>();
let chart: EChartsType | undefined;
let observer: ResizeObserver | undefined;
let disposed = false;

const model = computed(() => buildPortfolioPieModel(props.basis, props.mode));
const selectedSlice = computed(
  () =>
    model.value.slices.find((s) => s.accountId === props.selectedId) ?? null,
);
const selectedMember = computed(
  () =>
    props.basis.members.find((m) => m.account_id === props.selectedId) ?? null,
);

function formatAmount(value: string, signed: boolean): string {
  if (appMode) {
    const formatted = signed ? signedWholeMoney(value) : wholeMoney(value);
    return maskMoney(formatted);
  }
  const formatted = money(value);
  if (
    signed &&
    formatted !== "—" &&
    !formatted.startsWith("-") &&
    value !== "0.00"
  ) {
    return `+${formatted}`;
  }
  return formatted;
}

const centerDisplay = computed(() => {
  const s = selectedSlice.value;
  if (s) {
    return {
      label: s.name,
      archived: s.archived,
      amount: formatAmount(s.amount, props.mode === "profit"),
      tone:
        props.mode === "profit"
          ? s.amount.startsWith("-")
            ? "stock-loss"
            : "stock-gain"
          : "",
      sub:
        props.mode === "assets"
          ? `资产占比 ${s.percent}`
          : model.value.kind === "losses"
            ? `亏损占比 ${s.percent}`
            : `盈利贡献 ${s.percent}`,
      clickable: true,
    };
  }
  const member = selectedMember.value;
  if (member) {
    const share = model.value.shareByAccount.get(member.account_id);
    if (props.mode === "assets") {
      return {
        label: member.name,
        archived: Boolean(member.archived),
        amount: formatAmount(member.assets, false),
        tone: "",
        sub: "资产已清零 (0.00%)",
        clickable: true,
      };
    }
    const rawProfit = member.profit.value;
    return {
      label: member.name,
      archived: Boolean(member.archived),
      amount: rawProfit === null ? "—" : formatAmount(rawProfit, true),
      tone:
        rawProfit === null
          ? ""
          : rawProfit.startsWith("-")
            ? "stock-loss"
            : /[1-9]/.test(rawProfit)
              ? "stock-gain"
              : "",
      sub: share?.negative ? "区间负贡献" : "区间无盈利贡献",
      clickable: true,
    };
  }
  const m = model.value;
  return {
    label: m.centerLabel,
    archived: false,
    amount: formatAmount(m.centerAmount, m.centerSigned),
    tone: m.centerSigned
      ? m.centerAmount.startsWith("-")
        ? "stock-loss"
        : /[1-9]/.test(m.centerAmount)
          ? "stock-gain"
          : ""
      : "",
    sub: m.centerSub,
    clickable: false,
  };
});

function hasCanvas2D(): boolean {
  if (typeof document === "undefined") return false;
  try {
    const canvas = document.createElement("canvas");
    return Boolean(canvas.getContext && canvas.getContext("2d"));
  } catch {
    return false;
  }
}

async function renderChart() {
  if (disposed || !hasCanvas2D()) return;
  await nextTick();
  const el = chartEl.value;
  if (disposed || !el) return;
  if (!chart) {
    const { init } = await import("./ledgerEcharts");
    if (disposed || !chartEl.value) return;
    chart = init(chartEl.value, undefined, { renderer: "canvas" });
    chart.on("click", (params) => {
      const data = params.data as { accountId?: string } | null | undefined;
      if (data?.accountId) emit("select", data.accountId);
    });
    if (typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(() => chart?.resize());
      observer.observe(chartEl.value);
    }
  }
  const slices = model.value.slices;
  const hasSlices = slices.length > 0;
  chart.setOption(
    {
      animation: true,
      animationDuration: 320,
      animationEasing: "cubicOut",
      tooltip: { show: false },
      series: [
        {
          type: "pie",
          radius: ["60%", "84%"],
          center: ["50%", "50%"],
          startAngle: 90,
          avoidLabelOverlap: false,
          stillShowZeroSum: true,
          label: { show: false },
          labelLine: { show: false },
          emphasis: {
            scale: true,
            scaleSize: 4,
          },
          selectedMode: false,
          itemStyle: {
            borderRadius: hasSlices && slices.length > 1 ? 6 : 0,
            borderColor: appMode ? "rgba(255, 255, 255, 0.9)" : "#ffffff",
            borderWidth: hasSlices && slices.length > 1 ? 2 : 0,
          },
          data: hasSlices
            ? slices.map((s) => {
                const hasSelection = Boolean(selectedMember.value);
                const isSelected =
                  selectedSlice.value?.accountId === s.accountId;
                return {
                  value: s.chartValue,
                  name: s.name,
                  accountId: s.accountId,
                  itemStyle: {
                    color: s.color,
                    opacity: !hasSelection
                      ? 1
                      : isSelected
                        ? 1
                        : selectedSlice.value
                          ? 0.34
                          : 0.48,
                  },
                };
              })
            : [
                {
                  value: 1,
                  name: "empty",
                  itemStyle: { color: "rgba(15, 23, 42, 0.08)" },
                  silent: true,
                },
              ],
        },
      ],
    },
    true,
  );
  chart.resize();
}

onMounted(() => {
  void renderChart();
});

watch(
  [model, () => props.selectedId],
  () => {
    void renderChart();
  },
  { flush: "post" },
);

onBeforeUnmount(() => {
  disposed = true;
  observer?.disconnect();
  try {
    chart?.dispose();
  } catch {
    // ignore canvas teardown errors in non-browser environments
  }
  chart = undefined;
});
</script>

<template>
  <div
    class="m-pie-wrap"
    :class="{ 'lp-pie-web': !appMode }"
    data-test="portfolio-contrib-pie"
  >
    <div class="m-pie-stage">
      <div
        ref="chartEl"
        class="m-pie-canvas"
        role="img"
        :aria-label="
          mode === 'assets'
            ? '组合成员资产占比环形图'
            : '组合成员收益贡献环形图'
        "
      />
      <button
        type="button"
        class="m-pie-center"
        :disabled="!centerDisplay.clickable"
        :aria-label="
          centerDisplay.clickable ? '点击取消高亮恢复组合合计' : undefined
        "
        @click="centerDisplay.clickable && emit('select', '')"
      >
        <span class="m-pie-center-label">
          <span class="m-pie-center-name">{{ centerDisplay.label }}</span>
          <em v-if="centerDisplay.archived" class="m-pie-center-arch"
            >已归档</em
          >
        </span>
        <strong class="m-pie-center-val" :class="centerDisplay.tone">{{
          centerDisplay.amount
        }}</strong>
        <span class="m-pie-center-sub">{{ centerDisplay.sub }}</span>
      </button>
    </div>

    <div
      v-if="mode === 'assets' && model.kind === 'empty'"
      class="m-pie-empty-cta"
    >
      <span>当前无在途资产</span>
      <button
        type="button"
        class="m-pie-switch-link"
        @click="emit('switchMode', 'profit')"
      >
        查看收益贡献 ›
      </button>
    </div>
    <div
      v-else-if="mode === 'assets' && model.zeroAssetCount > 0"
      class="m-pie-hint"
    >
      <span>
        含 {{ model.zeroAssetCount }} 个资产已清零成员<template
          v-if="model.zeroAssetArchivedCount"
          >（含归档）</template
        >，
      </span>
      <button
        type="button"
        class="m-pie-switch-link"
        @click="emit('switchMode', 'profit')"
      >
        切至「收益贡献」看历史盈利 ›
      </button>
    </div>

    <div
      v-if="mode === 'profit' && model.negativeItems.length"
      class="m-pie-neg-box"
      data-test="portfolio-pie-negatives"
    >
      <div class="m-pie-neg-head">
        <span>负贡献项（不计入正盈利环图）</span>
        <span v-if="model.netProfit !== null">
          净收益
          <b
            :class="
              model.netProfit.startsWith('-') ? 'stock-loss' : 'stock-gain'
            "
            >{{ formatAmount(model.netProfit, true) }}</b
          >
        </span>
      </div>
      <div class="m-pie-neg-list">
        <button
          v-for="item in model.negativeItems"
          :key="item.accountId"
          type="button"
          class="m-pie-neg-row"
          :class="{ 'is-selected': selectedId === item.accountId }"
          @click="emit('select', item.accountId)"
        >
          <span class="m-pie-neg-name">
            <i
              class="m-ch-dot"
              :style="{ background: item.color }"
              aria-hidden="true"
            />
            <span>{{ item.name }}</span>
            <em v-if="item.archived" class="m-archived-chip">已归档</em>
          </span>
          <strong class="stock-loss">{{
            formatAmount(item.amount, true)
          }}</strong>
        </button>
      </div>
    </div>
  </div>
</template>
