// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import StockHoldings from "./StockHoldings.vue";
import { emptyStockBook, stockItem } from "./stockBook.testHelpers";
import type {
  ClosedItem,
  ClosedRecord,
  StockBook,
  StockItem,
} from "./stockBook";
import type { Account, FXQuote } from "./ledger";
import {
  createLedgerWorkspace,
  ledgerWorkspaceKey,
} from "./useLedgerWorkspace";

const account: Account = {
  id: "a",
  name: "合成账户",
  currency: "CNY",
  opening_date: "2020-01-01",
  opening_cash: null,
  version: "1",
  current_holdings_input: "manual_snapshot",
};
const fx: FXQuote = {
  base: "HKD",
  quote: "CNY",
  mode: "latest",
  requested_date: "2026-09-25",
  rate: "0.85000000",
  date: "2026-09-24",
  source: "Synthetic FX",
  fetched_at: "2026-09-25T01:00:00Z",
};
function foreign(): StockItem {
  const item = stockItem();
  return {
    ...item,
    instrument: { ...item.instrument, name: "合成港币股" },
    quantity: "10.000000",
    price: "120.000000",
    market_value: "1200.00",
    account_market_value: "1020.00",
    quote: { ...item.quote!, price: "120.000000" },
    fx: { ...fx },
  };
}
function domestic(): StockItem {
  const item = foreign();
  return {
    ...item,
    instrument: {
      id: "cny",
      market: "SH",
      code: "600000",
      name: "合成人民币股",
      currency: "CNY",
    },
    price: "110.000000",
    market_value: "1100.00",
    account_market_value: "1100.00",
    quote: {
      ...item.quote!,
      symbol: "sh600000",
      currency: "CNY",
      price: "110.000000",
    },
    fx: null,
  };
}
function book(items: StockItem[]): StockBook {
  return { ...emptyStockBook(), version: "1", items };
}
let wrapper: VueWrapper;
let fetcher: ReturnType<typeof vi.fn>;
async function start(value: StockBook, selectedAccount = account) {
  fetcher = vi.fn(async () => new Response(JSON.stringify(value)));
  vi.stubGlobal("fetch", fetcher);
  wrapper = mount(StockHoldings, {
    attachTo: document.body,
    props: { account: selectedAccount, refreshKey: 0 },
    global: {
      provide: {
        [ledgerWorkspaceKey as symbol]: createLedgerWorkspace(() => {}),
      },
    },
  });
  await flushPromises();
}
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
});
afterEach(() => {
  wrapper?.unmount();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

it("shows historical channel shares under a single automatic dividend", async () => {
  const item = domestic();
  const data = book([item]);
  data.entries = [
    {
      id: "payment",
      created_at: "2025-03-06T08:00:00Z",
      updated_at: "2025-03-06T08:00:00Z",
      instrument_id: item.instrument.id,
      version: "1",
      sequence: "3",
      date: "2025-03-06",
      kind: "dividend",
      amount: "1.00",
      quantity: "4.000000",
      fee: "0.00",
      price: "0.251000",
      fx: "1.00000000",
      voided: false,
      note: "",
      event: {
        id: "event",
        source: "Tencent",
        content: "",
        market: "SH",
        code: item.instrument.code,
        currency: "CNY",
        per_share: "0.251000",
        record_date: "2025-03-05",
        ex_date: "2025-03-06",
        pay_date: "2025-03-06",
      },
    },
  ];
  data.dividend_channels = {
    payment: [
      { channel: "甲券商", quantity: "1.000000", amount: "0.25" },
      { channel: "乙券商", quantity: "3.000000", amount: "0.75" },
    ],
  };
  await start(data);
  await wrapper.get(".stock-row").trigger("click");
  expect(wrapper.findAll(".stock-trade-row")).toHaveLength(1);
  // 4 shares earned 1.004, paid as 1.00; today's holding is 10 shares.
  expect(wrapper.get(".stock-trade-values strong").text()).toBe(
    "0.251 元/股 × 4 股",
  );
  const detail = wrapper.get(".dividend-channels");
  expect(detail.text()).toContain("2025-03-05");
  expect(
    detail.findAll("li").map((row) => row.text().replace(/\s/g, "")),
  ).toEqual(["甲券商1股0.25CNY", "乙券商3股0.75CNY"]);
});

it("opens a cash-only broker and keeps native balances visible even without a conversion", async () => {
  await start({
    ...book([]),
    cash_balances: [
      { channel: "券商甲", currency: "HKD", amount: "100.01" },
      { channel: "券商乙", currency: "CNY", amount: "0.00" },
      { channel: "券商丙", currency: "HKD", amount: "10.09" },
    ],
    channel_summaries: [
      {
        channel: "券商乙",
        cash_value: "0.00",
        total_assets: "0.00",
        positions_value: "0.00",
        profit: "0.00",
        holdings: [],
      },
      ...["券商甲", "券商丙"].map((channel) => ({
        channel,
        cash_value: null,
        total_assets: null,
        positions_value: "0.00",
        profit: "0.00",
        holdings: [],
      })),
    ],
  });
  const rows = wrapper.findAll(".stock-channel-row");
  expect(rows).toHaveLength(3);
  expect(rows[0]!.text()).not.toContain("—");
  expect(rows[1]!.text()).toContain("—");
  await rows[1]!.trigger("click");
  const dialog = wrapper.get("dialog[open]");
  expect(dialog.get("h2").text()).toBe("券商甲 · 持仓明细");
  expect(dialog.text()).toContain("该渠道暂无持仓");
  expect(dialog.text()).toMatch(/100\.01\s*HKD/);
  expect(dialog.text()).toContain("汇率暂缺");
  expect(wrapper.get(".stock-cash").text()).toMatch(/110\.10\s*HKD/);
});

it("drills into only the selected broker's shares, native values and cost in a shared security", async () => {
  const hk = foreign(),
    cn = domestic();
  const holding = {
    instrument_id: hk.instrument.id,
    quantity: "2",
    market_value: "240.00",
    account_market_value: "204.00",
    cost: "125.00",
    profit: "-10.00",
    account_profit: "-8.50",
  };
  await start({
    ...book([hk, cn]),
    cash_balances: [{ channel: "甲", currency: "CNY", amount: "500.00" }],
    channel_summaries: [
      {
        channel: "甲",
        cash_value: "500.00",
        positions_value: "204.00",
        total_assets: "704.00",
        profit: "-8.50",
        holdings: [holding],
      },
      {
        channel: "乙",
        cash_value: null,
        positions_value: "1916.00",
        total_assets: null,
        profit: null,
        holdings: [
          {
            ...holding,
            quantity: "8",
            market_value: "960.00",
            account_market_value: "816.00",
            cost: "100.00",
            profit: "160.00",
            account_profit: "136.00",
          },
          {
            instrument_id: cn.instrument.id,
            quantity: "10",
            market_value: "1100.00",
            account_market_value: "1100.00",
            cost: null,
            profit: null,
            account_profit: null,
          },
        ],
      },
    ],
  });
  await wrapper.get(".stock-toggle").trigger("click");
  const summary = wrapper.get(".stock-channel-summary");
  expect(summary.find(".stock-channel-bar").exists()).toBe(false);
  const [a, b] = summary.findAll<HTMLButtonElement>(".stock-channel-row");
  expect(a!.text()).toContain("704.00");
  expect(a!.text()).toContain("-8.50");
  a!.element.focus();
  await a!.trigger("click");
  const detail = wrapper.get("dialog[open]");
  expect(detail.get("h2").text()).toBe("甲 · 持仓明细");
  expect(summary.text()).not.toContain("2 股");
  expect(detail.text()).toContain("2 股");
  expect(detail.text()).toContain("125");
  expect(detail.text()).toMatch(/-10\.00\s*HKD/);
  expect(detail.text()).toContain("≈ -8.50 CNY"); // same amount in the account currency
  expect(detail.text()).toContain("≈ 204.00 CNY");
  expect(detail.text()).not.toContain(cn.instrument.name);
  await detail.get('[aria-label="关闭弹窗"]').trigger("click");
  await flushPromises();
  expect(wrapper.find("dialog").exists()).toBe(false);
  expect(document.activeElement).toBe(a!.element);
  await b!.trigger("click");
  const other = wrapper.get("dialog[open]");
  expect(other.get("h2").text()).toBe("乙 · 持仓明细");
  expect(other.text()).toContain(cn.instrument.name);
  expect(other.text()).toContain("8 股");
  expect(other.text()).toContain("成本暂缺");
  expect(other.text()).toContain("未登记");
  await other.trigger("cancel");
  expect(wrapper.find("dialog").exists()).toBe(false);
  expect(fetcher).toHaveBeenCalledTimes(1);
});
it("gives the holdings table a lifetime profit column instead of hiding it in the detail", async () => {
  await start(book([foreign()]));
  expect(wrapper.get(".stock-list-labels").text()).toContain(
    "累计盈亏 / 累计收益率",
  );
  const cell = wrapper.get(".stock-row .stock-lifetime-value");
  expect(cell.text()).toContain("+86,720.00");
  expect(cell.text()).toContain("13.55%");
  expect(cell.classes()).toContain("stock-gain");
});

it("shows an unknown lifetime profit as a dash rather than a zero", async () => {
  const item = foreign();
  item.metrics = { ...item.metrics, total_profit: null, total_rate: null };
  await start(book([item]));
  const cell = wrapper.get(".stock-row .stock-lifetime-value");
  expect(cell.text()).toBe("累计盈亏——");
});

it("shows native and account currency market values without duplicating domestic amounts", async () => {
  await start(book([foreign(), domestic()]));
  const [hk, cny] = wrapper.findAll(".stock-row");
  expect(hk!.get(".stock-market-value strong").text()).toMatch(
    /1,200\.00\s*HKD/,
  );
  expect(hk!.get(".stock-value-converted").text()).toMatch(/≈ 1,020\.00\s*CNY/);
  expect(hk!.get(".stock-market-value").text()).toContain("10 股");
  expect(cny!.get(".stock-market-value strong").text()).toMatch(
    /1,100\.00\s*CNY/,
  );
  expect(cny!.find(".stock-value-converted").exists()).toBe(false);
  await hk!.trigger("click");
  const detail = wrapper.get("dialog.stock-detail-dialog");
  expect(detail.get(".stock-market-value strong").text()).toMatch(
    /1,200\.00\s*HKD/,
  );
  expect(detail.get(".stock-value-converted").text()).toMatch(
    /≈ 1,020\.00\s*CNY/,
  );
  expect(detail.get(".stock-detail-fx").text()).toContain("0.8500 CNY");
  expect(detail.get(".stock-detail-fx").text()).toContain("2026-09-24");
  expect(detail.get(".stock-detail-fx").text()).toContain("Synthetic FX");
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it("sorts mixed currencies by account value and keeps unavailable conversions last in both directions", async () => {
  const missing: StockItem = {
    ...foreign(),
    instrument: {
      ...foreign().instrument,
      id: "missing",
      code: "00883",
      name: "合成缺汇率",
    },
    market_value: "2000.00",
    account_market_value: null,
    fx: null,
  };
  const zero: StockItem = {
    ...foreign(),
    instrument: {
      ...foreign().instrument,
      id: "zero",
      code: "01030",
      name: "合成已清仓",
    },
    quantity: "0.000000",
    market_value: "0.00",
    account_market_value: "0.00",
    price: null,
    quote: null,
    quote_status: "closed",
    fx: null,
  };
  await start({
    ...book([foreign(), domestic(), missing, zero]),
    complete: false,
    total_assets: null,
  });
  const allButton = wrapper
    .findAll(".stock-filter button")
    .find((b) => b.text() === "全部")!;
  await allButton.trigger("click");
  const sort = wrapper
    .findAll(".stock-list-labels button")
    .find((b) => b.text().includes("市值 / 数量"))!;
  const names = () =>
    wrapper.findAll(".stock-identity strong").map((el) => el.text());
  await sort.trigger("click");
  expect(names()).toEqual([
    "合成人民币股",
    "合成港币股",
    "合成已清仓",
    "合成缺汇率",
  ]);
  await sort.trigger("click");
  expect(names()).toEqual([
    "合成已清仓",
    "合成港币股",
    "合成人民币股",
    "合成缺汇率",
  ]);
  const rows = wrapper.findAll(".stock-row");
  expect(rows[0]!.get(".stock-value-converted").text()).toContain("0.00 CNY");
  expect(rows[3]!.get(".stock-value-converted").text()).toBe("人民币估值暂缺");
  await rows[3]!.trigger("click");
  const detail = wrapper.get("dialog.stock-detail-dialog");
  expect(detail.get(".stock-value-converted").text()).toBe("人民币估值暂缺");
  expect(detail.find(".stock-detail-fx").exists()).toBe(false);
});

it("deduplicates shared FX references and exposes their actual date and source on hover, focus or tap", async () => {
  const second = {
    ...foreign(),
    instrument: { ...foreign().instrument, id: "second", code: "00883" },
  };
  await start(book([foreign(), second]));
  expect(wrapper.findAll(".stock-fx-trigger")).toHaveLength(1);
  const trigger = wrapper.get(".stock-fx-trigger");
  expect(trigger.text()).toContain("1 HKD = 0.8500 CNY");
  expect(wrapper.find('[role="tooltip"]').exists()).toBe(false);
  await trigger.trigger("mouseenter");
  await flushPromises();
  expect(wrapper.get('[role="tooltip"]').text()).toContain(
    "汇率日期 2026-09-24",
  );
  expect(wrapper.get('[role="tooltip"]').text()).toContain(
    "来源：Synthetic FX",
  );
  expect(trigger.attributes("aria-describedby")).toBe(
    wrapper.get('[role="tooltip"]').attributes("id"),
  );
  await wrapper.get(".stock-fx-reference").trigger("mouseleave");
  await trigger.trigger("focus");
  await flushPromises();
  expect(trigger.attributes("aria-expanded")).toBe("true");
  await trigger.trigger("keydown", { key: "Escape" });
  expect(wrapper.find('[role="tooltip"]').exists()).toBe(false);
  await trigger.trigger("click");
  await flushPromises();
  expect(wrapper.get('[role="tooltip"]').text()).toContain(
    "非历史成交结算汇率",
  );
  window.dispatchEvent(new Event("resize"));
  await flushPromises();
  expect(wrapper.find('[role="tooltip"]').exists()).toBe(false);
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it("uses the account's currency and retains precise backend values instead of assuming CNY", async () => {
  const usd: Account = { ...account, currency: "USD" };
  const item = foreign();
  item.account_market_value = "153.87";
  item.fx = { ...fx, quote: "USD", rate: "0.12822500" };
  await start({ ...book([item]), currency: "USD" }, usd);
  expect(wrapper.get(".stock-value-converted").text()).toContain("153.87 USD");
  expect(wrapper.get(".stock-fx-trigger").text()).toContain("0.128225 USD");
});

it("shows lifetime trade fees alongside dividends in the stock's own currency", async () => {
  const hk = foreign(),
    cn = domestic();
  hk.metrics = { ...hk.metrics, fees: "1234.56", tax: "0.20" };
  await start(book([hk, cn]));
  const open = async (name: string) => {
    await wrapper
      .findAll(".stock-row")
      .find((row) => row.text().includes(name))!
      .trigger("click");
    return wrapper.get("dialog.stock-detail-dialog");
  };
  const detail = await open(hk.instrument.name);
  const summary = detail.get(".stock-dividend-summary").text();
  expect(summary).toContain("累计手续费 1,234.56 HKD");
  expect(summary).toContain("累计分红");
  expect(summary).toContain("已扣红利税 0.20 HKD");
  await detail.get(".lp-close").trigger("click");
  expect(
    (await open(cn.instrument.name)).get(".stock-dividend-summary").text(),
  ).toContain("累计手续费 0.00 CNY");
});

it("does not display a zero subtotal when none of the holdings can be valued", async () => {
  const missing: StockItem = {
    ...foreign(),
    price: null,
    quote: null,
    fx: null,
    market_value: null,
    account_market_value: null,
    weight: null,
    quote_status: "unavailable",
  };
  await start({
    ...book([missing]),
    complete: false,
    positions_value: null,
    total_assets: null,
  });
  const subtotal = wrapper.get(".stock-totals").findAll(".stock-total")[1]!;
  expect(subtotal.get("strong").text()).toBe("—");
  expect(subtotal.text()).not.toContain("0.00");
  expect(wrapper.get(".stock-total-note").text()).toContain("报价或汇率暂缺");
});

it("shows recovered weights and the last available price without historical price labels", async () => {
  const item = foreign();
  item.quote = {
    ...item.quote!,
    date: "2026-03-19",
    quoted_at: "2026-03-19T00:00:00+08:00",
  };
  item.quote_status = "prior_date";
  item.weight = "45.95";
  const local = { ...domestic(), weight: "49.55" };
  await start({
    ...book([item, local]),
    cash: "100.00",
    positions_value: "2120.00",
    total_assets: "2220.00",
  });
  expect(wrapper.get(".stock-totals").text()).toContain("2,220.00");
  expect(wrapper.text()).not.toContain("含历史参考价估值");
  const rows = wrapper.findAll(".stock-row");
  // Positions list the largest share of the account first by default.
  expect(rows[0]!.text()).toContain("49.55%");
  expect(rows[1]!.text()).toContain("45.95%");
  expect(wrapper.text()).not.toContain("参考价日期");
  await rows.find((row) => row.text().includes("合成港币股"))!.trigger("click");
  const detail = wrapper.get(".stock-detail-dialog");
  expect(detail.get(".stock-quote").attributes("aria-label")).toBe("最新价");
  expect(detail.text()).not.toContain("2026-03-19");
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it("identifies a partial subtotal and explains unavailable weights without inventing percentages", async () => {
  const item = {
    ...foreign(),
    quote: null,
    price: null,
    market_value: null,
    account_market_value: null,
    weight: null,
    quote_status: "unavailable" as const,
  };
  await start({
    ...book([item, { ...domestic(), weight: null }]),
    complete: false,
    total_assets: null,
    positions_value: "1100.00",
  });
  expect(wrapper.get(".stock-totals").text()).toContain("已知持仓市值");
  expect(wrapper.get(".stock-total-note").text()).toContain("仓位暂不可算");
  for (const row of wrapper.findAll(".stock-row")) {
    expect(row.get("span:nth-child(3) > strong").text()).toBe("—");
  }
});

it("lists recorded closed rounds under 已清仓 without mixing them into current holdings", async () => {
  const item = domestic();
  const closed: ClosedItem = {
    id: "closed-1",
    version: "1",
    sequence: "1",
    instrument_id: item.instrument.id,
    kind: "closed",
    date: "2026-01-05",
    quantity: "0.000000",
    price: "0.000000",
    fee: "0.00",
    amount: "0.00",
    fx: "0.00000000",
    note: "历史补录",
    voided: false,
    closed: {
      opened_on: "2025-12-05",
      closed_on: "2026-01-05",
      quantity: "100.000000",
      income: "145280.42",
      expense: "142466.71",
      fees: "112.99",
      profit: "2813.71",
      profit_rate: "1.97",
      new_stock: true,
      currency: "HKD",
      flows: [
        {
          kind: "buy",
          date: "2025-12-05",
          price: "1424.46",
          quantity: "100",
          fee: "20.71",
          amount: "142466.71",
          fx: "1",
        },
        {
          kind: "tax",
          date: "2026-01-04",
          price: "0",
          quantity: "0",
          fee: "0",
          amount: "10.00",
          fx: "1",
        },
      ],
      source: "synthetic",
    },
    instrument: item.instrument,
    created_at: "2026-01-05T00:00:00Z",
    updated_at: "2026-01-05T00:00:00Z",
  };
  await start({ ...book([item]), closed: [closed] });
  expect(wrapper.findAll(".stock-closed-row")).toHaveLength(0);
  const closedButton = wrapper
    .findAll(".stock-filter button")
    .find((b) => b.text().startsWith("已清仓"))!;
  expect(closedButton.text()).toContain("1");
  await closedButton.trigger("click");
  expect(wrapper.findAll(".stock-closed-row")).toHaveLength(1);
  expect(wrapper.get(".stock-closed-row").text()).toContain("+2,813.71");
  expect(wrapper.get(".stock-closed-row").text()).toContain("新股");
  await wrapper.get(".stock-closed-row").trigger("click");
  const dialog = wrapper.get("dialog");
  expect(dialog.text()).toContain("2025-12-05 ~ 2026-01-05");
  expect(dialog.text()).toContain("流水明细");
  expect(dialog.text()).toContain("HKD");
  expect(dialog.text()).toContain("红利税");
});

it("lists a fully sold round under closed instead of a zero-share holding", async () => {
  const zero: StockItem = {
    ...foreign(),
    instrument: {
      ...foreign().instrument,
      id: "zero",
      code: "600519",
      name: "合成茅台",
    },
    quantity: "0.000000",
    market_value: "0.00",
    account_market_value: "0.00",
    price: null,
    quote: null,
    quote_status: "closed",
    fx: null,
  };
  const closed: ClosedItem = {
    id: "auto-zero-1",
    instrument_id: "zero",
    version: "1",
    sequence: "9",
    kind: "closed",
    date: "2026-11-27",
    quantity: "0.000000",
    price: "0.000000",
    fee: "0.00",
    amount: "0.00",
    fx: "1.00000000",
    note: "",
    voided: false,
    created_at: "",
    updated_at: "",
    instrument: { ...zero.instrument },
    closed: {
      opened_on: "2025-02-10",
      closed_on: "2026-11-27",
      quantity: "100.000000",
      income: "150771.72",
      expense: "143456.85",
      fees: "116.43",
      profit: "7314.87",
      profit_rate: "5.10",
      holding_days: 655,
      currency: "CNY",
      flows: [],
    },
  };
  await start({ ...book([foreign(), zero]), closed: [closed] });
  const all = wrapper
    .findAll(".stock-filter button")
    .find((b) => b.text() === "全部")!;
  await all.trigger("click");
  const names = wrapper
    .findAll(".stock-row .stock-identity strong")
    .map((el) => el.text());
  expect(names).toContain("合成港币股");
  expect(names).not.toContain("合成茅台");
  expect(wrapper.get(".stock-closed-list").text()).toContain("合成茅台");
});

it("merges the closed rounds of one stock into a single row and lists every round in the detail", async () => {
  const item = domestic();
  const round = (
    id: string,
    sequence: string,
    record: ClosedRecord,
    channel: string,
  ): ClosedItem => ({
    id,
    version: "1",
    sequence,
    instrument_id: item.instrument.id,
    kind: "closed",
    date: record.closed_on,
    quantity: "0.000000",
    price: "0.000000",
    fee: "0.00",
    amount: "0.00",
    fx: "1.00000000",
    note: "",
    voided: false,
    channel,
    instrument: item.instrument,
    closed: record,
    created_at: "",
    updated_at: "",
  });
  const first = round(
    "closed-a",
    "4",
    {
      opened_on: "2025-07-03",
      closed_on: "2025-11-06",
      quantity: "800.000000",
      income: "1000.00",
      expense: "900.00",
      fees: "10.00",
      profit: "100.00",
      profit_rate: "11.11",
      currency: "CNY",
      flows: [
        {
          kind: "buy",
          date: "2025-07-03",
          price: "1.125",
          quantity: "800",
          fee: "10.00",
          amount: "900.00",
          fx: "1",
        },
      ],
    },
    "券商甲",
  );
  const second = round(
    "closed-b",
    "9",
    {
      opened_on: "2026-06-29",
      closed_on: "2026-09-01",
      quantity: "100.000000",
      income: "300.00",
      expense: "200.00",
      fees: "5.00",
      profit: "100.00",
      profit_rate: "50.00",
      currency: "CNY",
      flows: [
        {
          kind: "sell",
          date: "2026-09-01",
          price: "3.00",
          quantity: "100",
          fee: "5.00",
          amount: "300.00",
          fx: "1",
        },
      ],
    },
    "券商乙",
  );
  await start({ ...book([]), closed: [second, first] });
  await wrapper
    .findAll(".stock-filter button")
    .find((b) => b.text().startsWith("已清仓"))!
    .trigger("click");
  const rows = wrapper.findAll(".stock-closed-row");
  expect(rows).toHaveLength(1);
  const text = rows[0]!.text();
  expect(text).toContain("900 股");
  expect(text).toContain("2025-07-03 ~ 2026-09-01 · 2 轮");
  expect(text).toContain("+200.00");
  expect(text).toContain("18.18%");
  expect(text).toContain("券商乙、券商甲");
  await rows[0]!.trigger("click");
  const dialog = wrapper.get("dialog.stock-closed-dialog");
  expect(dialog.text()).toContain("共 2 轮");
  expect(dialog.text()).toContain("累计清仓数量");
  expect(dialog.text()).toContain("各轮合计");
  expect(
    dialog.findAll(".stock-closed-round-badge").map((b) => b.text()),
  ).toEqual(["第 1 轮", "第 2 轮"]);
  expect(dialog.text()).toContain("2026-06-29 ~ 2026-09-01");
  expect(dialog.text()).toContain("2025-07-03 ~ 2025-11-06");
  expect(dialog.text()).toContain("券商乙");
  expect(dialog.text()).toContain("卖出");
  expect(dialog.text()).toContain("买入");
  expect(dialog.findAll(".stock-closed-flows")).toHaveLength(2);
});

it("shows the channel composition bar only when multiple channels are completely valued", async () => {
  const cn = domestic();
  const single = {
    channel: "甲",
    cash_value: "100.00",
    positions_value: "1100.00",
    total_assets: "1200.00",
    profit: "100.00",
    holdings: [],
  };
  await start({
    ...book([cn]),
    cash: "100.00",
    positions_value: "1100.00",
    total_assets: "1200.00",
    channel_summaries: [single],
  });
  expect(wrapper.find(".stock-channel-bar").exists()).toBe(false);
  expect(wrapper.find(".stock-channel-share").exists()).toBe(false);

  await wrapper.setProps({ refreshKey: 1 });
  await start({
    ...book([cn]),
    cash: "400.00",
    positions_value: "1600.00",
    total_assets: "2000.00",
    channel_summaries: [
      { ...single, total_assets: "1200.00" },
      {
        channel: "乙",
        cash_value: "300.00",
        positions_value: "500.00",
        total_assets: "800.00",
        profit: "50.00",
        holdings: [],
      },
    ],
  });
  expect(wrapper.find(".stock-channel-bar").exists()).toBe(true);
  expect(wrapper.findAll(".stock-channel-segment")).toHaveLength(2);
  expect(
    wrapper.findAll(".stock-channel-share").map((el) => el.text()),
  ).toEqual(["60.0%", "40.0%"]);
});

it("sorts holdings by lifetime profit and closed positions by profit, quantity, and holding days", async () => {
  const high: StockItem = {
    ...domestic(),
    instrument: {
      ...domestic().instrument,
      id: "high",
      code: "600001",
      name: "高盈股",
    },
    metrics: {
      ...domestic().metrics,
      total_profit: "500.00",
      total_rate: "10.00",
    },
  };
  const low: StockItem = {
    ...domestic(),
    instrument: {
      ...domestic().instrument,
      id: "low",
      code: "600002",
      name: "低盈股",
    },
    metrics: {
      ...domestic().metrics,
      total_profit: "-100.00",
      total_rate: "-5.00",
    },
  };
  const unknown: StockItem = {
    ...domestic(),
    instrument: {
      ...domestic().instrument,
      id: "unk",
      code: "600003",
      name: "暂缺股",
    },
    metrics: { ...domestic().metrics, total_profit: null, total_rate: null },
  };
  const makeClosed = (
    id: string,
    name: string,
    code: string,
    qty: string,
    opened_on: string,
    closed_on: string,
    profit: string,
  ): ClosedItem => ({
    id: `c-${id}`,
    version: "1",
    sequence: id,
    instrument_id: `ci-${id}`,
    instrument: { id: `ci-${id}`, market: "SH", code, name, currency: "CNY" },
    channel: "甲",
    kind: "closed",
    date: closed_on,
    quantity: qty,
    price: "0.000000",
    fee: "0.00",
    amount: "0.00",
    fx: "0.00000000",
    note: "",
    voided: false,
    created_at: "2026-10-01T00:00:00Z",
    updated_at: "2026-10-01T00:00:00Z",
    closed: {
      opened_on,
      closed_on,
      quantity: qty,
      income: "1000.00",
      expense: "1000.00",
      fees: "5.00",
      profit,
      profit_rate: "10.00",
      flows: [],
    },
  });
  await start({
    ...book([low, unknown, high]),
    closed: [
      makeClosed(
        "1",
        "短持多赚",
        "600101",
        "100.000000",
        "2026-09-01",
        "2026-09-11",
        "900.00",
      ),
      makeClosed(
        "2",
        "长持少赚",
        "600102",
        "500.000000",
        "2025-01-01",
        "2026-09-01",
        "100.00",
      ),
    ],
  });
  expect(
    wrapper
      .findAll(".stock-filter button")
      .map((b) => b.text().replace(/\d+$/, "")),
  ).toEqual(["全部", "当前持仓", "已清仓"]);

  const totalSort = wrapper
    .findAll(".stock-list .stock-sort")
    .find((b) => b.text().startsWith("累计盈亏"))!;
  await totalSort.trigger("click");
  expect(
    wrapper.findAll(".stock-row .stock-identity strong").map((el) => el.text()),
  ).toEqual(["高盈股", "低盈股", "暂缺股"]);
  await totalSort.trigger("click");
  expect(
    wrapper.findAll(".stock-row .stock-identity strong").map((el) => el.text()),
  ).toEqual(["低盈股", "高盈股", "暂缺股"]);

  await wrapper
    .findAll(".stock-filter button")
    .find((b) => b.text().startsWith("已清仓"))!
    .trigger("click");
  const closedNames = () =>
    wrapper
      .findAll(".stock-closed-row .stock-identity strong")
      .map((el) => el.text());
  const closedSortBtn = (prefix: string) =>
    wrapper
      .findAll(".stock-closed-list .stock-sort")
      .find((b) => b.text().startsWith(prefix))!;

  await closedSortBtn("清仓数量").trigger("click");
  expect(closedNames()).toEqual(["长持少赚", "短持多赚"]);
  await closedSortBtn("持有区间").trigger("click");
  expect(closedNames()).toEqual(["长持少赚", "短持多赚"]);
  await closedSortBtn("已实现盈亏").trigger("click");
  expect(closedNames()).toEqual(["短持多赚", "长持少赚"]);
  await closedSortBtn("已实现盈亏").trigger("click");
  expect(closedNames()).toEqual(["长持少赚", "短持多赚"]);
});
