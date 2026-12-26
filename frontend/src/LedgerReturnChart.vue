<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import type { EChartsType } from "echarts/core";
import { returnPercent } from "./ledgerReturns";
import {
  formatMobileAxisMoney,
  formatMobileAxisPercent,
  signedRateText,
} from "./mobileFormat";
import {
  accountEncoding,
  benchmarkRate,
  benchmarkLookbackDays,
  benchmarkEncodings,
  type Benchmark,
  type BenchmarkCode,
  type BenchmarkEncoding,
} from "./ledgerBenchmark";

const props = defineProps<{
  mode: "rate" | "profit" | "assets";
  seriesName?: string;
  markers?: { date: string; text: string }[];
  from?: string;
  samples: {
    date: string;
    value: number | null;
    text: string;
    note?: string;
  }[];
  flows: {
    id: string;
    date: string;
    amount: string;
    direction: "in" | "out";
    label?: string;
  }[];
  benchmarks: Benchmark[];
  mobile?: boolean;
}>();
const emit = defineEmits<{ locate: [{ id: string; date: string }] }>();

const TRANSFER_IN = "#b4482d";
const TRANSFER_OUT = "#365c4a";
const MOBILE_TRANSFER_IN = "#d94452";
const MOBILE_TRANSFER_OUT = "#12936f";

const element = ref<HTMLDivElement>();
const chartError = ref("");
let chart: EChartsType | undefined;
let observer: ResizeObserver | undefined;
let disposed = false;

const plotted = computed(() => props.samples.filter((s) => s.value !== null));
const activeBenchmarks = computed(() =>
  props.mode === "rate" ? props.benchmarks : [],
);
const encodingFor = (code: string): BenchmarkEncoding =>
  benchmarkEncodings[code as BenchmarkCode] ?? { color: "#62748b", dash: [] };

const time = (date: string) => Date.parse(`${date}T00:00:00Z`);

// Use the last market close not later than the account's opening day. A later
// first index point cannot be made into a 0% opening without losing its move.
function alignSeries(benchmark: Benchmark) {
  const baselineDate = props.from ?? plotted.value[0]?.date ?? "";
  const base = [...benchmark.items]
    .reverse()
    .find((p) => p.date <= baselineDate);
  let index = -1;
  return plotted.value.map((sample) => {
    while (
      index + 1 < benchmark.items.length &&
      benchmark.items[index + 1]!.date <= sample.date
    )
      index++;
    const item = index >= 0 ? benchmark.items[index] : undefined;
    const available =
      base &&
      item &&
      item.date >= base.date &&
      time(sample.date) - time(item.date) <= benchmarkLookbackDays * 86400000;
    const rate = available ? benchmarkRate(item.close, base.close) : null;
    const rateLabel =
      rate === null
        ? ""
        : props.mobile
          ? signedRateText(returnPercent(rate))
          : returnPercent(rate);
    return {
      value: [time(sample.date), rate === null ? null : Number(rate)],
      text:
        rate === null
          ? "缺少指数收盘点位"
          : `${rateLabel}（${item!.date} 收盘）`,
    };
  });
}

function curveValue(date: string): number | null {
  const samples = plotted.value;
  let low = 0;
  let high = samples.length - 1;
  let matchIndex = -1;
  while (low <= high) {
    const middle = (low + high) >> 1;
    if (samples[middle]!.date <= date) {
      matchIndex = middle;
      low = middle + 1;
    } else high = middle - 1;
  }
  if (matchIndex < 0) return null;
  const match = samples[matchIndex]!;
  if (
    props.mobile &&
    props.mode !== "assets" &&
    match.date < date &&
    matchIndex + 1 < samples.length
  ) {
    const next = samples[matchIndex + 1]!;
    const t0 = time(match.date);
    const t1 = time(next.date);
    const ratio = t1 > t0 ? (time(date) - t0) / (t1 - t0) : 0;
    return match.value! + (next.value! - match.value!) * ratio;
  }
  return match.value ?? null;
}

const flowSeries = computed(() =>
  props.mobile || props.mode === "profit"
    ? (["in", "out"] as const)
        .map((direction) => ({
          name: direction === "in" ? "转入" : "转出",
          type: "scatter" as const,
          symbol: "circle",
          symbolSize: 7,
          z: props.mobile ? 6 : 4,
          itemStyle: props.mobile
            ? {
                color:
                  direction === "in" ? MOBILE_TRANSFER_IN : MOBILE_TRANSFER_OUT,
                borderColor: "#ffffff",
                borderWidth: 1.5,
                shadowBlur: 3,
                shadowColor: "rgba(15, 23, 42, 0.16)",
              }
            : { color: direction === "in" ? TRANSFER_IN : TRANSFER_OUT },
          data: props.flows
            .filter((flow) => flow.direction === direction)
            .map((flow) => ({
              value: [time(flow.date), curveValue(flow.date)],
              flow: { id: flow.id, date: flow.date },
              text: `${flow.label ?? (direction === "in" ? "转入" : "转出")} ${flow.amount}`,
            }))
            .filter((point) => point.value[1] !== null),
        }))
        .filter((series) => !props.mobile || series.data.length > 0)
    : [],
);

function percentLabel(value: number): string {
  return `${(value * 100).toFixed(2)}%`;
}
function amountLabel(value: number): string {
  const sign = value < 0 ? "-" : "";
  return (
    sign +
    Math.round(Math.abs(value))
      .toString()
      .replace(/\B(?=(\d{3})+(?!\d))/g, ",")
  );
}

function tooltip(raw: unknown): string {
  const items = (Array.isArray(raw) ? raw : [raw]) as {
    value?: [number, number];
    seriesName?: string;
    seriesType?: string;
    data?: { text?: string; flow?: { id: string; date: string } };
  }[];
  const first = items.find((item) => Array.isArray(item.value))?.value;
  if (!first) return "";
  const date = new Date(first[0]).toISOString().slice(0, 10);
  const rows = items
    .filter((item) => item.seriesType === "line")
    .map(
      (item) =>
        `${item.seriesName}：${item.data?.text ?? item.value?.[1] ?? ""}`,
    );
  const events = items
    .filter((item) => item.seriesType === "scatter" && item.data?.text)
    .map((item) => item.data!.text!);
  // One row per series/event; escape our own strings before HTML line breaks.
  return [date, ...rows, ...events]
    .map((line) =>
      line.replace(
        /[&<>"]/g,
        (character) =>
          ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[
            character
          ]!,
      ),
    )
    .join("<br/>");
}

function onClick(params: unknown) {
  const flow = (params as { data?: { flow?: { id: string; date: string } } })
    .data?.flow;
  if (flow) emit("locate", flow);
}

function render() {
  if (!chart) return;
  try {
    const isMobile = Boolean(props.mobile);
    const spanMs =
      plotted.value.length >= 2
        ? time(plotted.value.at(-1)!.date) - time(plotted.value[0]!.date)
        : 0;
    const mobileDateFormatter =
      spanMs > 180 * 86400000 ? "{yyyy}-{MM}" : "{MM}-{dd}";
    const account = {
      name: props.seriesName ?? "账户",
      type: "line" as const,
      data: plotted.value.map((sample) => ({
        value: [time(sample.date), sample.value],
        text: sample.text,
      })),
      showSymbol: false,
      symbol: "none",
      smooth: false,
      step: props.mode === "assets" ? ("end" as const) : false,
      connectNulls: false,
      sampling: "lttb" as const,
      animation: false,
      lineStyle: {
        width: isMobile ? 2.2 : 1.8,
        color: accountEncoding.color,
        type: "solid" as const,
      },
      ...(isMobile
        ? {
            areaStyle: {
              origin: "start" as const,
              color: {
                type: "linear" as const,
                x: 0,
                y: 0,
                x2: 0,
                y2: 1,
                colorStops: [
                  { offset: 0, color: "rgba(23, 102, 182, 0.12)" },
                  { offset: 1, color: "rgba(23, 102, 182, 0.0)" },
                ],
              },
            },
          }
        : {}),
      itemStyle: { color: accountEncoding.color },
      triggerLineEvent: true,
      emphasis: {
        focus: "series" as const,
        scale: false,
        lineStyle: { width: 2.8 },
      },
      blur: {
        lineStyle: { opacity: 0.45 },
        itemStyle: { opacity: 0.45 },
      },
    };
    const benchmarks = activeBenchmarks.value.map((benchmark) => {
      const encoding = encodingFor(benchmark.code);
      return {
        name: benchmark.name,
        type: "line" as const,
        data: alignSeries(benchmark),
        showSymbol: false,
        symbol: "none",
        smooth: false,
        connectNulls: false,
        sampling: "lttb" as const,
        animation: false,
        lineStyle: {
          width: 1.5,
          color: encoding.color,
          type: encoding.dash.length ? encoding.dash : ("solid" as const),
        },
        itemStyle: { color: encoding.color },
        triggerLineEvent: true,
        emphasis: {
          focus: "series" as const,
          scale: false,
          lineStyle: { width: 2.8 },
        },
        blur: {
          lineStyle: { opacity: 0.45 },
          itemStyle: { opacity: 0.45 },
        },
      };
    });
    chart.setOption(
      {
        animation: false,
        useUTC: true,
        textStyle: {
          fontFamily:
            '-apple-system, BlinkMacSystemFont, "PingFang SC", sans-serif',
          color: "#62748b",
        },
        grid: isMobile
          ? { left: 46, right: 12, top: 14, bottom: 26 }
          : { left: 56, right: 18, top: 18, bottom: 30 },
        tooltip: {
          trigger: "axis",
          confine: true,
          backgroundColor: isMobile ? "rgba(15, 23, 42, 0.92)" : "#fff",
          borderColor: isMobile ? "rgba(255, 255, 255, 0.12)" : "#ccd7e2",
          padding: isMobile ? [8, 11] : [10, 12],
          textStyle: {
            color: isMobile ? "#f8fafc" : "#263445",
            fontSize: 12,
          },
          formatter: tooltip,
          axisPointer: { triggerEmphasis: false },
        },
        xAxis: {
          type: "time",
          // Keep the shared axis tooltip, but only the line actually under the
          // pointer should highlight rather than every series at that date.
          axisPointer: { triggerEmphasis: false },
          axisLabel: {
            hideOverlap: true,
            formatter: isMobile ? mobileDateFormatter : "{yyyy}-{MM}-{dd}",
            color: isMobile ? "#64748b" : "#62748b",
            ...(isMobile ? { fontSize: 10.5 } : {}),
          },
          axisLine: {
            lineStyle: { color: isMobile ? "#dce3ee" : "#ccd7e2" },
          },
          splitLine: { show: false },
        },
        yAxis: {
          type: "value",
          scale: true,
          ...(isMobile ? { splitNumber: 4 } : {}),
          axisLabel: {
            color: isMobile ? "#64748b" : "#62748b",
            ...(isMobile ? { fontSize: 11 } : {}),
            formatter: isMobile
              ? props.mode === "rate"
                ? formatMobileAxisPercent
                : formatMobileAxisMoney
              : props.mode === "rate"
                ? percentLabel
                : amountLabel,
          },
          splitLine: {
            lineStyle: {
              color: isMobile ? "#e8edf5" : "#e5eaf0",
              type: "dashed",
            },
          },
        },
        series: [
          account,
          ...benchmarks,
          ...flowSeries.value,
          ...(props.markers?.length
            ? [
                {
                  name: "成员开始计入",
                  type: "scatter",
                  symbol: "diamond",
                  symbolSize: 8,
                  itemStyle: { color: "#62748b" },
                  data: props.markers
                    .map((m) => ({
                      value: [time(m.date), curveValue(m.date)],
                      text: m.text,
                    }))
                    .filter((m) => m.value[1] !== null),
                },
              ]
            : []),
        ],
      },
      true,
    );
    chartError.value = "";
  } catch {
    chartError.value = "图形暂不可用，收益数值仍以记录明细为准。";
  }
}

watch(
  () => [
    props.mode,
    props.from,
    props.samples,
    props.flows,
    props.benchmarks,
    props.markers,
    props.seriesName,
    props.mobile,
  ],
  render,
);
onMounted(() => {
  if (!element.value) return;
  void import("./ledgerEcharts")
    .then(({ init }) => {
      if (disposed || !element.value) return;
      chart = init(element.value, undefined, {
        devicePixelRatio: window.devicePixelRatio || 1,
      });
      chart.on("click", onClick);
      observer = new ResizeObserver(() => chart?.resize());
      observer.observe(element.value);
      render();
    })
    .catch(() => {
      if (!disposed)
        chartError.value = "图形暂不可用，收益数值仍以记录明细为准。";
    });
});
onBeforeUnmount(() => {
  disposed = true;
  observer?.disconnect();
  chart?.dispose();
  chart = undefined;
});
</script>

<template>
  <section class="lp-return-chart">
    <p v-if="chartError" class="lp-chart-error" role="status">
      {{ chartError }}
    </p>
    <div
      ref="element"
      class="lp-return-canvas"
      role="img"
      :aria-label="
        mode === 'assets'
          ? '组合资产曲线；未更新资产时沿用最近总资产并计入净转入'
          : mode === 'profit'
            ? '累计收益曲线；红点为转入、绿点为转出，点选可定位记录'
            : '收益率曲线；账户为实线，对比指数使用不同虚线样式以区分'
      "
    />
  </section>
</template>

<style scoped>
.lp-return-chart {
  min-width: 0;
}
.lp-return-canvas {
  width: 100%;
  height: 320px;
}
@media (max-width: 700px) {
  .lp-return-canvas {
    height: 260px;
  }
}
</style>
