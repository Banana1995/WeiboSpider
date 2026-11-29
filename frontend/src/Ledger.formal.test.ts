// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { defineComponent, nextTick } from "vue";
import { readFileSync } from "node:fs";
import Ledger from "./Ledger.vue";
import LedgerOverview from "./LedgerOverview.vue";
import { PendingWrite, type Account } from "./ledger";
import type { AccountRecord, EffectiveSummary } from "./accountRecords";
import type { BasisPoint } from "./ledgerChart";
import {
  returnReasons,
  validReturns,
  type ReturnMetric,
} from "./ledgerReturns";
import { todayShanghai, validateBasis, type AnalysisBasis } from "./ledgerView";
import {
  createLedgerWorkspace,
  ledgerWorkspaceKey,
  useLedgerWorkspace,
} from "./useLedgerWorkspace";
const styles = readFileSync("src/ledger.css", "utf8");
import { emptyStockBook } from "./stockBook.testHelpers";

const account: Account = {
  id: "a",
  name: "合成账户甲",
  currency: "CNY",
  opening_date: "2020-01-01",
  opening_cash: null,
  version: "1",
  current_holdings_input: "manual_snapshot",
};
const accounts = [
  account,
  { ...account, id: "b", name: "名称很长但仍然完整可访问的合成账户乙" },
  { ...account, id: "c", name: "合成账户丙" },
];
const summary: EffectiveSummary = {
  row_count: 6,
  asset_count: 4,
  flow_count: 1,
  log_count: 1,
  voided_count: 0,
  from: "2020-01-01",
  to: "2021-09-01",
  total_in: "100.00",
  total_out: "0.00",
  latest_assets: "90071992547409.03",
  latest_asset_date: "2021-09-01",
  latest_asset_count: 1,
};
const metric = (
  status: ReturnMetric["status"] = "available",
  reason = "",
): ReturnMetric => ({
  value: status === "unavailable" ? null : "0.260000000000",
  percentage: status === "unavailable" ? null : "26.00",
  status,
  reason,
});

// Synthetic transport facts, not a client-side financial calculator.
function fixture(id = "a", to = todayShanghai()): AnalysisBasis {
  const dates = [
    "2020-01-01",
    "2020-02-01",
    "2020-03-01",
    "2020-04-01",
    "2021-05-02",
    "2021-09-01",
  ];
  const points: BasisPoint[] = dates.map((date, i) => {
    const record: AccountRecord = {
      id: `sample-${i}`,
      account_id: id,
      date,
      sequence: `${i + 1}`,
      version: "1",
      kind: i === 4 ? "cash_flow" : i === 3 ? "log" : "asset",
      flow: i === 4 ? "100.00" : null,
      total_assets: i === 3 ? null : "90071992547409.03",
      note: "Synthetic",
      origin: "manual",
      original: null,
      voided: false,
      created_at: `${date}T00:00:00Z`,
      updated_at: `${date}T00:00:00Z`,
    };
    return {
      date,
      record_id: record.id,
      sequence: record.sequence!,
      version: "1",
      selected: true,
      assets: record.total_assets,
      flow: record.flow,
      status:
        i === 2 || i === 5 ? "carried" : i === 3 ? "unavailable" : "reported",
      source_id: i === 3 ? "" : `sample-${i === 2 || i === 5 ? i - 1 : i}`,
      source_version: i === 3 ? "" : "1",
      source_date: i === 3 ? "" : dates[i === 2 || i === 5 ? i - 1 : i]!,
      record,
    };
  });
  const curve = points.map((p, i) => {
    const m = metric(
      i === 2 || i === 5 ? "reference" : i === 3 ? "unavailable" : "available",
      i === 3 ? "missing_closing" : "",
    );
    return {
      date: p.date,
      record_id: p.record_id,
      baseline: i === 0,
      modified_dietz: m,
      twr: m,
      profit: {
        ...m,
        value: m.value === null ? null : "90071992547409.03",
        percentage: null,
      },
    };
  });
  const last = curve.at(-1)!;
  return {
    account_id: id,
    currency: "CNY",
    timezone: "Asia/Shanghai",
    from: "0001-01-01",
    to,
    revision: "a".repeat(64),
    change_revision: "1",
    status: "current",
    points,
    opening: points[0]!,
    closing: points.at(-1)!,
    net_flow: "100.00",
    previous_basis_affected: false,
    changes: [],
    returns: {
      revision: "a".repeat(64),
      requested_from: "",
      requested_to: to,
      start_mode: "baseline",
      effective_from: dates[0]!,
      effective_to: dates.at(-1)!,
      days: 609,
      period_days: 610,
      opening: points[0]!,
      closing: points.at(-1)!,
      net_flow: "100.00",
      denominator: "100",
      profit: last.profit,
      modified_dietz: last.modified_dietz,
      twr: last.twr,
      xirr: metric("unavailable", "possible_multiple_roots"),
      twr_annualized: metric("reference"),
      curve,
      warnings: ["carried_assets_unchanged"],
      flows: [
        {
          date: "2021-05-02",
          record_id: "sample-4",
          version: "1",
          flow: "100.00",
          weight_days: 122,
          period_days: 610,
        },
      ],
      investor_flows: [],
    },
  };
}
const response = (data: unknown) =>
  new Response(JSON.stringify(data), {
    headers: { "Content-Type": "application/json" },
  });
let wrapper: VueWrapper;
let basis: AnalysisBasis;
let calls: string[];
let accountList: Account[];
let workspace: ReturnType<typeof createLedgerWorkspace>;
const manager = defineComponent({
  setup() {
    workspace = useLedgerWorkspace();
    return () => null;
  },
});
const returnChart = defineComponent({
  name: "LedgerReturnChart",
  props: {
    mode: { type: String, required: true },
    samples: { type: Array, required: true },
    flows: { type: Array, required: true },
    benchmarks: { type: Array, required: true },
  },
  emits: ["locate"],
  template: "<div class='lp-return-chart-stub' />",
});
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  basis = fixture();
  calls = [];
  accountList = accounts;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const url = new URL(input, "http://localhost");
      calls.push(url.pathname + url.search);
      if (url.pathname.endsWith("/accounts"))
        return response({ items: accountList });
      if (url.pathname.endsWith("/instruments")) return response({ items: [] });
      if (url.pathname.endsWith("/stock-book"))
        return response(emptyStockBook(url.pathname.split("/").at(-2)));
      if (url.pathname.endsWith("/current-holdings"))
        return response({
          account_id: url.pathname.split("/").at(-2),
          audit_id: "",
          snapshot: null,
        });
      if (url.pathname.endsWith("/holdings"))
        return response({
          account_id: url.pathname.split("/").at(-2),
          currency: "CNY",
          source: "manual_snapshot",
          as_of: todayShanghai(),
          ledger_at: new Date().toISOString(),
          revision: "a".repeat(64),
          manual_version: "0",
          trade_date_floor: null,
          configured: false,
          cash: null,
          complete: false,
          total_assets: null,
          items: [],
        });
      if (url.pathname.endsWith("/effective-summary")) return response(summary);
      if (url.pathname.endsWith("/analysis-basis")) {
        const id = url.pathname.split("/").at(-2)!;
        return response(
          id === "a" ? basis : fixture(id, url.searchParams.get("to")!),
        );
      }
      if (url.pathname.endsWith("/annual-returns")) {
        const id = url.pathname.split("/").at(-2)!;
        const code = url.searchParams.get("benchmark")!;
        const definition = {
          H00300: {
            name: "沪深300全收益",
            currency: "CNY",
            source: "中证指数",
          },
          H00922: {
            name: "中证红利全收益",
            currency: "CNY",
            source: "中证指数",
          },
          usINX: { name: "标普500", currency: "USD", source: "腾讯" },
        }[code as "H00300" | "H00922" | "usINX"]!;
        const first = {
          year: 2020,
          from: "2020-01-01",
          to: "2020-04-01",
          money_weighted: metric(),
          time_weighted: metric(),
          benchmark: metric(),
          benchmark_from: "2020-01-01",
          benchmark_to: "2020-04-01",
        };
        const last = {
          ...first,
          year: 2021,
          from: "2020-12-31",
          to: "2021-09-01",
          benchmark_from: "2020-12-31",
          benchmark_to: "2021-09-01",
        };
        const since = {
          ...first,
          year: 0,
          from: "2020-01-01",
          to: "2021-09-01",
          benchmark_to: "2021-09-01",
        };
        return response({
          account_id: id,
          currency: "CNY",
          as_of: todayShanghai(),
          revision: "a".repeat(64),
          benchmark_code: code,
          benchmark_name: definition.name,
          benchmark_currency: definition.currency,
          benchmark_source: definition.source,
          benchmark_error: "",
          annualized: {
            ...since,
            money_weighted: metric(),
            time_weighted: metric(),
          },
          since,
          years: [first, last],
        });
      }
      if (url.pathname.endsWith("/records"))
        return response({ items: [basis.points[4]!.record] });
      if (url.pathname.endsWith("/benchmark/status"))
        return response({
          items: ["H00300", "H00922", "usINX"].map((code) => ({
            code,
            last_attempt_at: "2026-09-24T12:00:00Z",
            last_success_at: "2026-09-24T12:00:00Z",
            last_close_date: "2021-09-01",
            error_code: "",
          })),
        });
      if (url.pathname.endsWith("/benchmark")) {
        const code = url.searchParams.get("code")!;
        const definitions: Record<
          string,
          { name: string; currency: string; source: string }
        > = {
          H00300: {
            name: "沪深300全收益",
            currency: "CNY",
            source: "中证指数",
          },
          H00922: {
            name: "中证红利全收益",
            currency: "CNY",
            source: "中证指数",
          },
          usINX: { name: "标普500", currency: "USD", source: "腾讯" },
        };
        const definition = definitions[code]!;
        return response({
          code,
          name: definition.name,
          currency: definition.currency,
          source: definition.source,
          from: "2020-01-01",
          to: "2021-09-01",
          items: [
            { date: "2020-01-01", close: "100", return: "0.00000000" },
            { date: "2021-09-01", close: "105", return: "0.05000000" },
          ],
        });
      }
      throw new Error(`Unexpected test request: ${input}`);
    }),
  );
});
afterEach(() => {
  wrapper?.unmount();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
async function overview() {
  workspace = createLedgerWorkspace(() => {});
  wrapper = mount(LedgerOverview, {
    props: { account, refreshKey: 0 },
    global: {
      provide: {
        [ledgerWorkspaceKey as symbol]: workspace,
      },
      stubs: { LedgerReturnChart: returnChart },
    },
  });
  await flushPromises();
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
}
async function ledger() {
  wrapper = mount(Ledger, {
    attachTo: document.body,
    global: {
      stubs: { LedgerManagement: manager, LedgerReturnChart: returnChart },
    },
  });
  await flushPromises();
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
}

it.each([false, true])(
  "reloads accounts after deletion, including the last account (%s)",
  async (last) => {
    if (last) accountList = [account];
    await ledger();
    await wrapper
      .findAll("button")
      .find((b) => b.text() === "管理账户")!
      .trigger("click");
    accountList = last ? [] : accounts.slice(1);
    wrapper.findComponent(manager).vm.$emit("deleted");
    await flushPromises();
    expect(wrapper.find("#account-tab-a").exists()).toBe(false);
    expect(wrapper.findComponent(manager).exists()).toBe(true);
    expect(wrapper.get(".lp-account-heading").text()).toContain("返回账户");
    await wrapper
      .findAll("button")
      .find((button) => button.text() === "返回账户")!
      .trigger("click");
    await flushPromises();
    if (!last)
      expect(wrapper.get("#account-tab-b").attributes("aria-selected")).toBe(
        "true",
      );
    expect(calls.filter((url) => url.includes("/accounts?"))).toHaveLength(2);
  },
);

it("validates the inclusive 610-day contract with unchanged 122-day flow weight", () => {
  expect(validateBasis(basis, account, "", basis.to)).toBe(basis);
  const r = basis.returns;
  expect(r.days).toBe(609);
  expect(r.flows[0]!.weight_days).toBe(122);
  expect(r.flows[0]!.period_days).toBe(610);
  for (const period_days of [undefined, 609, -1, 610.5, "610", 0]) {
    expect(
      validReturns({ ...r, period_days } as typeof r, r.revision, "", basis.to),
    ).toBe(false);
  }
  for (const flow of [
    { ...r.flows[0]!, period_days: 609 },
    { ...r.flows[0]!, weight_days: 610 },
    { ...r.flows[0]!, weight_days: -1 },
  ]) {
    expect(
      validReturns({ ...r, flows: [flow] }, r.revision, "", basis.to),
    ).toBe(false);
  }
});

it("shows account holdings immediately above records without automatically saving assets", async () => {
  await ledger();
  const holdings = wrapper.get('[data-test="account-holdings"]');
  expect(holdings.element.nextElementSibling).toBe(
    wrapper.get('[data-test="account-records"]').element,
  );
  expect(holdings.text()).toContain("添加第一只股票");
  expect(holdings.text()).toContain("添加持仓");
  expect(calls.filter((path) => path.endsWith("/stock-book"))).toEqual([
    "/api/platform/ledger/accounts/a/stock-book",
  ]);
  expect(
    calls.some((path) => /\/(valuation|instruments\/search)/.test(path)),
  ).toBe(false);
  await wrapper.get("#account-tab-b").trigger("click");
  await flushPromises();
  expect(calls.filter((path) => path.endsWith("/stock-book"))).toHaveLength(2);
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
});

it("opens management from the page heading and keeps recording inside the selected account", async () => {
  await ledger();
  const navigation = wrapper.get('.lp-workspace-switch[aria-label="账本导航"]');
  expect(navigation.findAll("button").map((button) => button.text())).toEqual([
    "单账户",
    "账户组合",
  ]);
  const heading = wrapper.get(".lp-account-heading");
  expect(heading.get("h1").text()).toBe("投资账本");
  expect(heading.findAll("button").map((button) => button.text())).toEqual([
    "管理账户",
  ]);
  const recordButton = () =>
    wrapper.get('[role="tabpanel"] .lp-account-toolbar .lp-primary');
  expect(recordButton().text()).toBe("＋ 记一笔");
  await wrapper.get("#account-tab-b").trigger("click");
  await flushPromises();
  expect(wrapper.get("#account-panel-b .lp-account-toolbar").text()).toContain(
    accounts[1]!.name,
  );
  await recordButton().trigger("click");
  await flushPromises();
  expect(wrapper.get("dialog").text()).toContain(accounts[1]!.name);
  await wrapper.get("dialog .lp-close").trigger("click");
  await flushPromises();
  await wrapper
    .get(".lp-account-heading")
    .findAll("button")
    .find((button) => button.text() === "管理账户")!
    .trigger("click");
  await flushPromises();
  expect(wrapper.get(".lp-account-heading h1").text()).toBe("管理账户");
  expect(
    wrapper
      .get(".lp-account-heading")
      .findAll("button")
      .map((b) => b.text()),
  ).toEqual(["返回账户"]);
  expect(
    wrapper.find('[role="tabpanel"] .lp-account-toolbar .lp-primary').exists(),
  ).toBe(false);
  expect(wrapper.findComponent(manager).exists()).toBe(true);
  await wrapper
    .get(".lp-account-heading")
    .findAll("button")
    .find((button) => button.text() === "返回账户")!
    .trigger("click");
  await flushPromises();
  expect(wrapper.get(".lp-account-heading h1").text()).toBe("投资账本");
  expect(wrapper.get("#account-panel-b .lp-account-toolbar").text()).toContain(
    "＋ 记一笔",
  );
});

it("keeps a same-day inclusive duration of one, but requires zero when the closing endpoint is missing", () => {
  const r = basis.returns;
  Object.assign(r, {
    effective_to: r.effective_from,
    days: 0,
    period_days: 1,
    closing: r.opening,
    curve: [r.curve[0]!],
    flows: [],
  });
  for (const key of [
    "profit",
    "modified_dietz",
    "xirr",
    "twr",
    "twr_annualized",
  ] as const)
    r[key] = metric("unavailable", "no_interval");
  expect(validReturns(r, r.revision, "", basis.to)).toBe(true);
  Object.assign(r, { effective_to: "", period_days: 0, closing: null });
  for (const key of [
    "profit",
    "modified_dietz",
    "xirr",
    "twr",
    "twr_annualized",
  ] as const)
    r[key] = metric("unavailable", "missing_closing");
  expect(validReturns(r, r.revision, "", basis.to)).toBe(true);
  expect(validReturns({ ...r, period_days: 1 }, r.revision, "", basis.to)).toBe(
    false,
  );
});

it("shows the recorded net investment and a distinct valuation difference, not a return, for a lone valuation", async () => {
  const flow = basis.points[0]!,
    close = basis.points[1]!;
  Object.assign(flow, {
    flow: "90071992547409.99",
    assets: null,
    status: "unavailable",
    source_date: "",
    source_id: "",
    source_version: "",
  });
  Object.assign(flow.record!, {
    kind: "cash_flow",
    flow: flow.flow,
    total_assets: null,
  });
  Object.assign(basis, {
    points: [flow, close],
    opening: null,
    closing: close,
    net_flow: flow.flow,
  });
  const r = basis.returns;
  Object.assign(r, {
    effective_from: close.date,
    effective_to: close.date,
    opening: close,
    closing: close,
    days: 0,
    period_days: 1,
    net_flow: "0.00",
    flows: [],
    warnings: [],
    curve: [{ ...r.curve[0]!, date: close.date, record_id: close.record_id }],
  });
  for (const key of [
    "profit",
    "modified_dietz",
    "xirr",
    "twr",
    "twr_annualized",
  ] as const)
    r[key] = metric("unavailable", "no_interval");
  await overview();
  const text = wrapper.get(".lp-chart-empty").text();
  expect(text).toContain("只有一个估值日");
  expect(text).toContain("1 笔资金流水，累计净投入 90,071,992,547,409.99 CNY");
  expect(text).toContain("差额为 -0.96 CNY");
  expect(wrapper.find('[data-test="period-days"]').exists()).toBe(false);
  expect(wrapper.findComponent(returnChart).exists()).toBe(false);
});

it("passes numeric samples with exact values and provenance to the chart without fabricating points", async () => {
  const original = structuredClone(basis);
  await overview();
  expect(wrapper.get('[data-test="period-days"]').text()).toBe(
    "统计时长 610 天",
  );
  const chartProps = () =>
    wrapper.findComponent(returnChart).props() as {
      mode: string;
      samples: {
        date: string;
        value: number | null;
        text: string;
        note: string;
      }[];
      flows: { date: string; direction: string }[];
    };
  expect(chartProps().mode).toBe("rate");
  expect(chartProps().samples.filter((p) => p.value !== null)).toHaveLength(5);
  const reference = chartProps().samples.find((p) => p.date === "2020-03-01")!;
  expect(reference.text).toBe("26.00%");
  expect(reference.note).toContain(
    "基于 2020-02-01 明确总资产加后续净转入推算",
  );
  expect(
    chartProps().samples.some(
      (p) => p.date === "2020-04-01" && p.value !== null,
    ),
  ).toBe(false);
  expect(wrapper.find('[data-test="curve-gaps"]').exists()).toBe(false);
  expect(wrapper.find('[aria-label="收益状态图例"]').exists()).toBe(false);
  expect(chartProps().flows.map((f) => [f.date, f.direction])).toEqual([
    ["2021-05-02", "in"],
  ]);
  await wrapper
    .findAll("button")
    .find((b) => b.text() === "累计收益曲线")!
    .trigger("click");
  await nextTick();
  expect(chartProps().mode).toBe("profit");
  expect(
    chartProps().samples.find((p) => p.date === "2020-03-01")!.text,
  ).toContain("90,071,992,547,409.03");
  expect(calls.filter((call) => !call.includes("/benchmark"))).toHaveLength(3);
  expect(styles).not.toContain(".lp-curve");
  expect(styles).not.toContain(".lp-event");
  expect(styles).toMatch(/\.lp-account-tabs\s*\{[^}]*overflow-x: auto/);
  expect(basis).toEqual(original);
});

it.each([0, 1])(
  "does not fabricate values when only %i numeric samples exist",
  async (count) => {
    for (const p of basis.returns.curve)
      p.modified_dietz = metric("unavailable", "missing_flow_boundary");
    if (count)
      basis.returns.curve[0]!.modified_dietz = {
        ...metric(),
        value: "0.000000000000",
        percentage: "0.00",
      };
    basis.returns.modified_dietz = basis.returns.curve.at(-1)!.modified_dietz;
    const original = structuredClone(basis);
    await overview();
    const chart = wrapper.findComponent(returnChart);
    if (count) {
      const chartSamples = chart.props().samples as {
        value: number | null;
        text: string;
      }[];
      expect(chartSamples.filter((p) => p.value !== null)).toHaveLength(1);
      expect(chartSamples.find((p) => p.value !== null)!.text).toContain(
        "0.00%",
      );
    } else {
      expect(chart.exists()).toBe(false);
      expect(wrapper.text()).toContain("这个区间还画不出曲线");
    }
    expect(basis).toEqual(original);
  },
);

it("separates manager estimate provenance and earlier boundaries from unchanged personal and profit values", async () => {
  const estimated = basis.returns.curve[2]!;
  estimated.twr_estimate = {
    assets: "90071992547509.03",
    source_record_id: "sample-1",
    source_date: "2020-02-01",
    net_flow: "100.00",
  };
  estimated.twr = {
    ...metric("reference"),
    value: "0.000000000000",
    percentage: "0.00",
  };
  const explicit = basis.points.at(-1)!;
  Object.assign(explicit, {
    status: "reported",
    source_id: explicit.record_id,
    source_date: explicit.date,
  });
  basis.returns.warnings.push("twr_estimated_assets");
  const original = structuredClone(basis);
  await overview();
  const sample = (date: string) =>
    (
      wrapper.findComponent(returnChart).props().samples as {
        date: string;
        text: string;
        note: string;
      }[]
    ).find((p) => p.date === date)!;
  expect(sample("2020-03-01").text).toBe("26.00%");
  expect(sample("2020-03-01").note).toContain(
    "基于 2020-02-01 明确总资产加后续净转入推算",
  );
  expect(sample("2020-03-01").note).not.toContain("90071992547509.03");
  // Estimated assets keep their per-point provenance, not a standing banner.
  const reference = () => wrapper.find(".lp-income .lp-reference");
  const referenceText = () => (reference().exists() ? reference().text() : "");
  expect(referenceText()).not.toContain("最近明确总资产加后续净转入推算");

  await wrapper
    .findAll("button")
    .find((b) => b.text() === "基金经理视角")!
    .trigger("click");
  await nextTick();
  expect(sample("2020-03-01").text).toBe("0.00%");
  expect(sample("2020-03-01").note).toContain(
    "TWR 估算资产 90071992547509.03 CNY",
  );
  expect(sample("2020-03-01").note).toContain("基于 2020-02-01 最后明确总资产");
  expect(sample("2020-03-01").note).toContain("累计净流入 100.00 CNY");
  expect(sample("2020-03-01").note).not.toContain("sample-1");
  expect(sample("2020-03-01").note).not.toContain("未增加资金流");
  expect(referenceText()).not.toContain("TWR");
  expect(wrapper.text()).not.toContain("最近明确总资产加后续净转入推算");
  expect(sample("2021-09-01").note).toContain("TWR 包含较早的估算边界");
  expect(sample("2021-09-01").note).not.toContain("沿用 2021-05-02");
  expect(sample("2021-09-01").note).not.toContain("TWR 估算资产");

  await wrapper
    .findAll("button")
    .find((b) => b.text() === "累计收益曲线")!
    .trigger("click");
  await nextTick();
  expect(sample("2020-03-01").text).toContain("90,071,992,547,409.03");
  expect(sample("2020-03-01").note).toContain(
    "基于 2020-02-01 明确总资产加后续净转入推算",
  );
  expect(sample("2020-03-01").note).not.toContain("TWR 估算资产");
  expect(wrapper.get(".lp-assets strong").text()).toBe("90,071,992,547,409.03");
  await wrapper
    .findAll("button")
    .find((b) => b.text() === "个人视角")!
    .trigger("click");
  await nextTick();
  await wrapper
    .findAll("button")
    .find((b) => b.text() === "收益率曲线")!
    .trigger("click");
  await nextTick();
  expect(sample("2020-03-01").text).toBe("26.00%");
  expect(wrapper.get('[data-test="annual-return"]').text()).toContain(
    returnReasons.possible_multiple_roots,
  );
  expect(wrapper.get(".lp-reference").text()).not.toContain("TWR");
  expect(basis).toEqual(original);
  expect(calls.filter((call) => !call.includes("/benchmark"))).toHaveLength(3);
});

it.each([
  "possible_multiple_roots",
  "precision_unresolved",
  "out_of_solver_range",
])(
  "explains %s immediately beside XIRR instead of inventing missing principal",
  async (reason) => {
    basis.returns.xirr = metric("unavailable", reason);
    await overview();
    const annual = wrapper.get('[data-test="annual-return"]');
    expect(annual.text()).toContain("XIRR");
    expect(annual.text()).toContain(returnReasons[reason]);
    expect(annual.text()).not.toContain("缺少期初");
    expect(annual.get("strong").text()).toBe("—");
    if (reason === "out_of_solver_range")
      expect(annual.text()).not.toContain("唯一根");
  },
);

it("does not invent duration or assets for missing endpoints", async () => {
  const unavailable = metric("unavailable", "missing_opening");
  Object.assign(basis, { points: [], opening: null, closing: null });
  Object.assign(basis.returns, {
    days: 0,
    period_days: 0,
    effective_from: "",
    effective_to: "",
    opening: null,
    closing: null,
    curve: [],
    flows: [],
    investor_flows: [],
    profit: unavailable,
    modified_dietz: unavailable,
    twr: unavailable,
    twr_annualized: unavailable,
    xirr: unavailable,
  });
  await overview();
  expect(wrapper.find('[data-test="period-days"]').exists()).toBe(false);
  expect(wrapper.get('[data-test="annual-return"]').text()).toContain(
    "缺少期初资产",
  );
  expect(wrapper.findComponent(returnChart).exists()).toBe(false);
});

it("uses accessible account tabs, roving keyboard focus and keeps focus after reads", async () => {
  await ledger();
  const tabs = wrapper.findAll('[role="tab"]');
  expect(tabs).toHaveLength(3);
  expect(wrapper.find("select#ledger-account").exists()).toBe(false);
  for (const tab of tabs) {
    expect(
      wrapper
        .get(`#${tab.attributes("aria-controls")}`)
        .attributes("aria-labelledby"),
    ).toBe(tab.attributes("id"));
  }
  expect(tabs[0]!.attributes("tabindex")).toBe("0");
  expect(tabs[1]!.attributes("title")).toBe(accounts[1]!.name);
  (tabs[0]!.element as HTMLElement).focus();
  await tabs[0]!.trigger("keydown", { key: "ArrowRight" });
  await flushPromises();
  expect(tabs[1]!.attributes("aria-selected")).toBe("true");
  expect(document.activeElement).toBe(tabs[1]!.element);
  expect(wrapper.get("#account-panel-a").attributes("hidden")).toBeDefined();
  await tabs[1]!.trigger("keydown", { key: "End" });
  await flushPromises();
  expect(document.activeElement).toBe(tabs[2]!.element);
  await tabs[2]!.trigger("keydown", { key: "ArrowRight" });
  await flushPromises();
  expect(document.activeElement).toBe(tabs[0]!.element);
  (tabs[1]!.element as HTMLButtonElement).disabled = true;
  await tabs[0]!.trigger("keydown", { key: "ArrowRight" });
  await flushPromises();
  expect(document.activeElement).toBe(tabs[2]!.element);
  await tabs[2]!.trigger("keydown", { key: "Home" });
  await flushPromises();
  expect(tabs[0]!.attributes("aria-selected")).toBe("true");
  expect(
    calls.some((path) => path.includes("/accounts/b/analysis-basis")),
  ).toBe(true);
  expect(calls.some((path) => path.includes("/records"))).toBe(false);
});

it("keeps a single account as a labelled tab", async () => {
  accountList = [account];
  await ledger();
  expect(wrapper.get('[role="tab"]').text()).toBe(account.name);
});

it("clears stale account metrics and does not move focus when an old request finishes", async () => {
  await ledger();
  const fetch = globalThis.fetch;
  let resolve!: (value: Response) => void;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options: RequestInit) =>
      input.includes("/accounts/b/analysis-basis")
        ? new Promise<Response>((done) => {
            resolve = done;
          })
        : fetch(input, options),
    ),
  );
  await wrapper.get("#account-tab-a").trigger("keydown", { key: "ArrowRight" });
  expect(wrapper.get(".lp-chart-empty").text()).toContain("正在读取收益记录");
  expect(wrapper.findComponent(returnChart).exists()).toBe(false);
  await wrapper.get("#account-tab-b").trigger("keydown", { key: "ArrowRight" });
  await flushPromises();
  resolve(response(fixture("b")));
  await flushPromises();
  expect(document.activeElement).toBe(wrapper.get("#account-tab-c").element);
  expect(wrapper.get("#account-tab-c").attributes("aria-selected")).toBe(
    "true",
  );
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
  expect(wrapper.get('[data-test="period-days"]').text()).toBe(
    "统计时长 610 天",
  );
});

it("locks workspace navigation while a write is pending", async () => {
  await ledger();
  await wrapper
    .findAll("button")
    .find((b) => b.text() === "管理账户")!
    .trigger("click");
  await flushPromises();
  workspace.pending.value = new PendingWrite("/accounts/a/records", "POST", {});
  await nextTick();
  expect(
    wrapper
      .get(".lp-workspace-switch")
      .findAll("button")
      .every((tab) => tab.attributes("disabled") !== undefined),
  ).toBe(true);
  expect(
    wrapper
      .get(".lp-account-heading")
      .findAll("button")
      .every((button) => button.attributes("disabled") !== undefined),
  ).toBe(true);
  expect(wrapper.emitted("locked")?.at(-1)).toEqual([true]);
  const event = new MouseEvent("click", { bubbles: true, cancelable: true });
  wrapper.get('a[href="/liquor"]').element.dispatchEvent(event);
  expect(event.defaultPrevented).toBe(true);
});

it("locks the account tabs for a record modal even before any write is pending", async () => {
  const show = HTMLDialogElement.prototype.showModal;
  const close = HTMLDialogElement.prototype.close;
  HTMLDialogElement.prototype.showModal = vi.fn();
  HTMLDialogElement.prototype.close = vi.fn();
  try {
    await ledger();
    await wrapper.get("[data-ledger-focus]").trigger("click");
    expect(wrapper.find("dialog").exists()).toBe(true);
    expect(
      wrapper
        .findAll('[role="tab"]')
        .every((tab) => tab.attributes("disabled") !== undefined),
    ).toBe(true);
    await wrapper.get("#account-tab-b").trigger("click");
    expect(wrapper.get("#account-tab-a").attributes("aria-selected")).toBe(
      "true",
    );
    await wrapper.get('[aria-label="关闭弹窗"]').trigger("click");
    await flushPromises();
    expect(wrapper.find("dialog").exists()).toBe(false);
    expect(
      wrapper.get("#account-tab-b").attributes("disabled"),
    ).toBeUndefined();
  } finally {
    HTMLDialogElement.prototype.showModal = show;
    HTMLDialogElement.prototype.close = close;
  }
});

it("opens the folded record table from a real chart event without resetting overview", async () => {
  const original = HTMLElement.prototype.scrollIntoView;
  HTMLElement.prototype.scrollIntoView = vi.fn();
  try {
    await ledger();
    const records = wrapper.get("details.lp-records");
    expect((records.element as HTMLDetailsElement).open).toBe(false);
    wrapper
      .findComponent(returnChart)
      .vm.$emit("locate", { id: "sample-4", date: "2021-05-02" });
    await flushPromises();
    await records.trigger("toggle");
    await flushPromises();
    expect((records.element as HTMLDetailsElement).open).toBe(true);
    expect(wrapper.get('[data-record-id="sample-4"]').classes()).toContain(
      "lp-highlighted",
    );
    expect(wrapper.get('[data-test="period-days"]').text()).toBe(
      "统计时长 610 天",
    );
    expect(calls.filter((path) => path.includes("/records?"))).toHaveLength(1);
    expect(
      calls.filter((path) => path.includes("/analysis-basis?")),
    ).toHaveLength(1);
    await wrapper.get("#account-tab-b").trigger("click");
    await flushPromises();
    expect(
      (wrapper.get("details.lp-records").element as HTMLDetailsElement).open,
    ).toBe(false);
    expect(wrapper.find('[data-record-id="sample-4"]').exists()).toBe(false);
  } finally {
    HTMLElement.prototype.scrollIntoView = original;
  }
});

it("starts with the CSI 300 and S&P 500, and toggles cached curves without reloading", async () => {
  await overview();
  const toggle = (name: string) =>
    wrapper.findAll("button").find((b) => b.text().includes(name))!;
  const benchmarkCodes = () =>
    (
      wrapper.findComponent(returnChart).props().benchmarks as {
        code: string;
      }[]
    )
      .map((b) => b.code)
      .sort();
  expect(benchmarkCodes()).toEqual(["H00300", "usINX"]);
  expect(toggle("沪深300全收益").attributes("aria-pressed")).toBe("true");
  expect(toggle("标普500").attributes("aria-pressed")).toBe("true");
  expect(
    calls.includes(
      "/api/platform/ledger/benchmark?code=H00300&from=2019-12-02&to=2021-09-01",
    ),
  ).toBe(true);
  const firstRequests = calls.filter((call) => call.includes("/benchmark?"));
  expect(firstRequests).toHaveLength(2);
  expect(firstRequests.some((call) => call.includes("code=usINX"))).toBe(true);

  await toggle("中证红利全收益").trigger("click");
  await flushPromises();
  expect(
    calls.includes(
      "/api/platform/ledger/benchmark?code=H00922&from=2019-12-02&to=2021-09-01",
    ),
  ).toBe(true);
  expect(benchmarkCodes()).toEqual(["H00300", "H00922", "usINX"]);
  // One legend doubles as the control; account is solid, each index a distinct dash.
  expect(wrapper.find(".lp-account-legend").text()).toContain("账户");
  const swatches = wrapper
    .findAll(".lp-legend .lp-swatch line")
    .map((line) => line.attributes("stroke-dasharray") ?? "");
  expect(swatches).toEqual(["", "6 3", "1.5 3", "8 3 2 3"]);
  expect(new Set(swatches.slice(1)).size).toBe(3);
  expect(
    (
      wrapper.findComponent(returnChart).props().samples as {
        value: number | null;
      }[]
    ).some((s) => s.value !== null),
  ).toBe(true);

  await toggle("沪深300全收益").trigger("click");
  await flushPromises();
  expect(toggle("沪深300全收益").attributes("aria-pressed")).toBe("false");
  expect(benchmarkCodes()).toEqual(["H00922", "usINX"]);
  await toggle("沪深300全收益").trigger("click");
  await flushPromises();
  expect(benchmarkCodes()).toEqual(["H00300", "H00922", "usINX"]);
  expect(calls.filter((call) => call.includes("/benchmark?"))).toHaveLength(3);
});

it("restores the two default benchmark curves when switching accounts", async () => {
  await overview();
  const pressed = () =>
    wrapper
      .findAll(".lp-benchmark")
      .filter((button) => button.attributes("aria-pressed") === "true")
      .map((button) => button.text());
  expect(pressed()).toEqual(["沪深300全收益", "标普500"]);
  await wrapper.setProps({ account: { ...account, id: "b" } });
  await flushPromises();
  expect(pressed()).toEqual(["沪深300全收益", "标普500"]);
  expect(calls.filter((call) => call.includes("/benchmark?"))).toHaveLength(2);
});

it("shows the cached account immediately on return and silently refreshes it", async () => {
  await overview();
  await wrapper.setProps({ account: { ...account, id: "b" } });
  await flushPromises();
  const originalFetch = globalThis.fetch;
  let finish!: (value: Response) => void;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) =>
      input.includes("/accounts/a/analysis-basis")
        ? new Promise<Response>((resolve) => {
            finish = resolve;
          })
        : originalFetch(input, options),
    ),
  );
  await wrapper.setProps({ account });
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(true);
  expect(wrapper.find('[data-test="cached-overview"]').exists()).toBe(false);
  expect(wrapper.text()).not.toContain("正在核对最新数据");
  expect(wrapper.find(".lp-chart-empty").exists()).toBe(false);
  expect(wrapper.findComponent(returnChart).props("benchmarks")).toHaveLength(
    2,
  );
  expect(wrapper.text()).toContain("26.00%");
  const updated = fixture();
  updated.returns.modified_dietz = {
    ...metric(),
    value: "0.420000000000",
    percentage: "42.00",
  };
  updated.returns.curve.at(-1)!.modified_dietz = updated.returns.modified_dietz;
  finish(response(updated));
  await flushPromises();
  expect(wrapper.find('[data-test="cached-overview"]').exists()).toBe(false);
  expect(wrapper.text()).toContain("42.00%");
});

it("drops a cached chart if its revalidation reports a deleted account", async () => {
  await overview();
  await wrapper.setProps({ account: { ...account, id: "b" } });
  await flushPromises();
  const originalFetch = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) =>
      input.includes("/accounts/a/analysis-basis")
        ? Promise.resolve(
            new Response(JSON.stringify({ code: "not_found" }), {
              status: 404,
            }),
          )
        : originalFetch(input, options),
    ),
  );
  await wrapper.setProps({ account });
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(false);
  expect(wrapper.find('[role="alert"]').exists()).toBe(true);
});

it("keeps a cached chart visibly stale after a transient revalidation failure", async () => {
  await overview();
  await wrapper.setProps({ account: { ...account, id: "b" } });
  await flushPromises();
  const originalFetch = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) =>
      input.includes("/accounts/a/analysis-basis")
        ? Promise.resolve(
            new Response(JSON.stringify({ code: "storage_busy" }), {
              status: 503,
            }),
          )
        : originalFetch(input, options),
    ),
  );
  await wrapper.setProps({ account });
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(true);
  expect(wrapper.get('[role="alert"]').text()).toContain("可能已过期");
  expect(wrapper.find('[data-test="cached-overview"]').exists()).toBe(false);
});

it("clears cached finances when a write starts and requires fresh reads after success", async () => {
  await overview();
  const originalFetch = globalThis.fetch;
  let finishWrite!: (value: Response) => void;
  let finishRead!: (value: Response) => void;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) => {
      if (options?.method === "POST")
        return new Promise<Response>((resolve) => {
          finishWrite = resolve;
        });
      if (input.includes("/accounts/a/analysis-basis"))
        return new Promise<Response>((resolve) => {
          finishRead = resolve;
        });
      return originalFetch(input, options);
    }),
  );
  workspace.send(
    new PendingWrite("/accounts/a/records", "POST", {}),
    "保存",
    () => true,
  );
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(false);
  finishWrite(response({}));
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(false);
  expect(wrapper.find('[data-test="cached-overview"]').exists()).toBe(false);
  finishRead(response(fixture()));
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(true);
});

it("shows a per-index error and retries without breaking the account curve", async () => {
  const original = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) => {
      const url = new URL(input, "http://localhost");
      if (
        url.pathname.endsWith("/benchmark") &&
        url.searchParams.get("code") === "H00922"
      )
        return Promise.resolve(
          new Response(
            JSON.stringify({
              code: "benchmark_unavailable",
              message: "upstream",
            }),
            {
              status: 502,
              headers: { "Content-Type": "application/json" },
            },
          ),
        );
      return original(input, options);
    }),
  );
  await overview();
  await wrapper
    .findAll("button")
    .find((b) => b.text().includes("中证红利全收益"))!
    .trigger("click");
  await flushPromises();
  expect(wrapper.findComponent(returnChart).exists()).toBe(true);
  expect(
    wrapper
      .findAll('[role="alert"]')
      .some((alert) => alert.text().includes("中证红利全收益")),
  ).toBe(true);
});
