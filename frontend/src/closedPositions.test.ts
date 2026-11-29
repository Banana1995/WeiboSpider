import { expect, it } from "vitest";
import { closedRate, groupClosed } from "./closedPositions";
import type { ClosedItem, ClosedRecord } from "./stockBook";
import type { Instrument } from "./ledger";
import { stockItem } from "./stockBook.testHelpers";

const instrument = (): Instrument => ({
  id: "cny",
  market: "SZ",
  code: "000933",
  name: "合成股份",
  currency: "CNY",
});

function row(
  id: string,
  sequence: string,
  record: Partial<ClosedRecord>,
  channel?: string,
): ClosedItem {
  const item = stockItem();
  const closed: ClosedRecord = {
    opened_on: "2025-07-03",
    closed_on: "2025-11-06",
    quantity: "800.000000",
    income: "1000.00",
    expense: "900.00",
    fees: "10.00",
    profit: "100.00",
    profit_rate: "11.11",
    currency: "CNY",
    flows: [],
    ...record,
  };
  return {
    id,
    version: "1",
    sequence,
    instrument_id: "cny",
    kind: "closed",
    date: closed.closed_on,
    quantity: "0.000000",
    price: "0.000000",
    fee: "0.00",
    amount: "0.00",
    fx: "1.00000000",
    note: "",
    voided: false,
    ...(channel ? { channel } : {}),
    closed,
    instrument: instrument(),
    created_at: "",
    updated_at: "",
  };
}

it("merges every closed round of one security and keeps the rounds newest first", () => {
  const [group] = groupClosed([
    row(
      "b",
      "9",
      {
        opened_on: "2026-06-29",
        closed_on: "2026-09-01",
        quantity: "100.000000",
        income: "300.00",
        expense: "200.00",
        fees: "5.00",
      },
      "券商乙",
    ),
    row("a", "4", {}, "券商甲"),
  ]);
  expect(group!.instrument.code).toBe("000933");
  expect(group!.rounds.map((r) => r.item.id)).toEqual(["b", "a"]);
  expect(group!.quantity).toBe("900.000000");
  expect(group!.income).toBe("1300.00");
  expect(group!.expense).toBe("1100.00");
  expect(group!.fees).toBe("15.00");
  expect(group!.profit).toBe("200.00");
  expect(group!.profitRate).toBe("18.18");
  expect(group!.openedOn).toBe("2025-07-03");
  expect(group!.closedOn).toBe("2026-09-01");
  expect(group!.channels).toEqual(["券商乙", "券商甲"]);
  expect(group!.channelLabel).toBe("券商乙、券商甲");
  expect(group!.rounds[0]!.record.profit_rate).toBe("11.11");
});

it("marks a merged row whose rounds are not all assigned to a channel", () => {
  const [mixed] = groupClosed([
    row("a", "1", {}),
    row("b", "2", { closed_on: "2026-01-05" }, "券商乙"),
  ]);
  expect(mixed!.channelLabel).toBe("券商乙、未分渠道");
  const [single] = groupClosed([row("c", "3", {})]);
  expect(single!.channelLabel).toBe("未分渠道");
});

it("keeps the recorded rate for a single round and separates different securities", () => {
  const other: Instrument = {
    id: "other",
    market: "SH",
    code: "512690",
    name: "合成基金",
    currency: "CNY",
  };
  const second: ClosedItem = {
    ...row("c", "12", { profit_rate: "5.00", profit: "50.00" }),
    instrument_id: "other",
    instrument: other,
  };
  const groups = groupClosed([row("a", "1", { profit_rate: "1.97" }), second]);
  expect(groups.map((g) => g.instrument.code)).toEqual(["000933", "512690"]);
  expect(groups[0]!.profitRate).toBe("1.97");
  expect(groups[0]!.rounds).toHaveLength(1);
  expect(groups[0]!.holdingDays).toBe(126);
  expect(groups[1]!.profitRate).toBe("5.00");
});

it("rounds the merged rate half away from zero and leaves it empty without expense", () => {
  expect(closedRate("0.01", "3.00")).toBe("0.33");
  expect(closedRate("-1.00", "3.00")).toBe("-33.33");
  expect(closedRate("100.00", "0.00")).toBeNull();
  const [group] = groupClosed([
    row("a", "1", { expense: "0.00", profit: "0.00" }),
    row("b", "2", { expense: "0.00", profit: "0.00", closed_on: "2025-12-31" }),
  ]);
  expect(group!.profitRate).toBeNull();
  expect(group!.newStock).toBe(false);
});

it("marks a security as new when any of its rounds is a new stock", () => {
  const [group] = groupClosed([
    row("a", "1", { new_stock: true }),
    row("b", "2", { closed_on: "2026-01-05" }),
  ]);
  expect(group!.newStock).toBe(true);
});
