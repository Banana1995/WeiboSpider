// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import LedgerReturnChart from "./LedgerReturnChart.vue";

const chart = vi.hoisted(() => ({
  setOption: vi.fn(),
  on: vi.fn(),
  resize: vi.fn(),
  dispose: vi.fn(),
}));
const init = vi.hoisted(() => vi.fn(() => chart));
vi.mock("./ledgerEcharts", () => ({ init }));

const samples = [
  { date: "2026-01-01", value: 0, text: "0.00%" },
  { date: "2026-01-02", value: 0.05, text: "5.00%" },
  { date: "2026-01-05", value: 0.1, text: "10.00%" },
];

async function mountChart(props: Record<string, unknown> = {}) {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  const wrapper = mount(LedgerReturnChart, {
    props: {
      mode: "rate",
      samples,
      flows: [],
      benchmarks: [],
      ...props,
    },
  });
  await vi.dynamicImportSettled();
  await flushPromises();
  return wrapper;
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("LedgerReturnChart mobile enhancements vs desktop preservation", () => {
  it("keeps desktop rate chart free of scatter flow dots and preserves desktop formatters", async () => {
    const flows = [
      {
        id: "f-open",
        date: "2026-01-01",
        amount: "300,000.00",
        direction: "in",
      },
    ];
    const desktopRate = await mountChart({ mode: "rate", flows });
    const desktopRateOpt = chart.setOption.mock.calls.at(-1)![0];
    expect(desktopRateOpt.series).toHaveLength(1);
    expect(desktopRateOpt.yAxis.axisLabel.formatter(0.35)).toBe("35.00%");
    desktopRate.unmount();

    const desktopProfit = await mountChart({ mode: "profit", flows });
    const desktopProfitOpt = chart.setOption.mock.calls.at(-1)![0];
    expect(desktopProfitOpt.yAxis.axisLabel.formatter(1500000)).toBe(
      "1,500,000",
    );
    expect(desktopProfitOpt.series[1].itemStyle).toEqual({ color: "#b4482d" });
    desktopProfit.unmount();
  });

  it("renders ringed transfer dots on mobile in both rate and profit modes with interpolated curve Y and 万/亿 axis", async () => {
    const flows = [
      { id: "f-open", date: "2026-01-01", amount: "30万", direction: "in" },
      { id: "f-mid", date: "2026-01-03", amount: "5万", direction: "out" },
    ];
    const rateChart = await mountChart({ mode: "rate", mobile: true, flows });
    const rateOption = chart.setOption.mock.calls.at(-1)![0];
    expect(rateOption.yAxis.axisLabel.formatter(0.35)).toBe("35%");
    expect(rateOption.yAxis.axisLabel.formatter(0.025)).toBe("2.5%");
    expect(rateOption.series).toHaveLength(3);
    expect(rateOption.series[1].name).toBe("转入");
    expect(rateOption.series[1].itemStyle).toMatchObject({
      color: "#d94452",
      borderColor: "#ffffff",
      borderWidth: 1.5,
    });
    expect(rateOption.series[2].name).toBe("转出");
    expect(rateOption.series[2].itemStyle).toMatchObject({
      color: "#12936f",
      borderColor: "#ffffff",
      borderWidth: 1.5,
    });
    // Linearly interpolated between 2026-01-02 (0.05) and 2026-01-05 (0.10): 1/3 of the way
    expect(rateOption.series[2].data[0].value[1]).toBeCloseTo(
      0.05 + (0.05 * 1) / 3,
      6,
    );
    rateChart.unmount();

    const hiddenChart = await mountChart({
      mode: "rate",
      mobile: true,
      flows: [],
    });
    const hiddenOption = chart.setOption.mock.calls.at(-1)![0];
    expect(hiddenOption.series).toHaveLength(1);
    hiddenChart.unmount();

    const profitChart = await mountChart({
      mode: "profit",
      mobile: true,
      flows,
    });
    const profitOption = chart.setOption.mock.calls.at(-1)![0];
    expect(profitOption.yAxis.axisLabel.formatter(1500000)).toBe("150万");
    expect(profitOption.yAxis.axisLabel.formatter(-130000)).toBe("-13万");
    expect(profitOption.yAxis.axisLabel.formatter(120000000)).toBe("1.2亿");
    profitChart.unmount();
  });
});
