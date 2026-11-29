import type { Currency, Instrument } from "./ledger";
import type { ClosedItem, ClosedRecord } from "./stockBook";

export interface ClosedRound {
  item: ClosedItem;
  record: ClosedRecord;
}
// One listed row per security: every closed round of the same instrument is
// kept in `rounds` (most recent close first) and the totals are exact sums.
export interface ClosedGroup {
  instrument: Instrument;
  rounds: ClosedRound[];
  quantity: string;
  income: string;
  expense: string;
  fees: string;
  profit: string;
  profitRate: string | null;
  openedOn: string;
  closedOn: string;
  holdingDays: number;
  channels: string[];
  channelLabel: string;
  newStock: boolean;
  currency: Currency;
}

const scaled = (value: string, scale: number): bigint => {
  const negative = value.startsWith("-");
  const [whole = "0", fraction = ""] = value.replace("-", "").split(".");
  const digits = fraction.padEnd(scale, "0").slice(0, scale);
  const v = BigInt((whole || "0") + digits);
  return negative ? -v : v;
};
const format = (value: bigint, scale: number): string => {
  const negative = value < 0n;
  const digits = (negative ? -value : value)
    .toString()
    .padStart(scale + 1, "0");
  const whole = digits.slice(0, digits.length - scale);
  const fraction = digits.slice(digits.length - scale);
  return `${negative ? "-" : ""}${whole}${scale ? `.${fraction}` : ""}`;
};
const add = (values: string[], scale: number) =>
  format(
    values.reduce((sum, v) => sum + scaled(v, scale), 0n),
    scale,
  );

// Same ratio rule as the book projection: profit / expense, rounded half away
// from zero to two decimals; an undefined ratio is reported as null.
export function closedRate(profit: string, expense: string): string | null {
  const numerator = scaled(profit, 2) * 10000n;
  const denominator = scaled(expense, 2);
  if (denominator <= 0n) return null;
  const negative = numerator < 0n;
  const absolute = negative ? -numerator : numerator;
  let cents = absolute / denominator;
  if ((absolute % denominator) * 2n >= denominator) cents += 1n;
  const text = `${cents / 100n}.${(cents % 100n).toString().padStart(2, "0")}`;
  return negative && cents !== 0n ? `-${text}` : text;
}

const day = (value: string) => Date.parse(`${value}T00:00:00Z`);
const days = (from: string, to: string) =>
  Math.max(0, Math.round((day(to) - day(from)) / 86_400_000));

export function groupClosed(items: ClosedItem[]): ClosedGroup[] {
  const grouped = new Map<string, ClosedRound[]>();
  const order: string[] = [];
  for (const item of items) {
    if (!item?.closed) continue;
    const key = item.instrument.id;
    let rounds = grouped.get(key);
    if (!rounds) {
      rounds = [];
      grouped.set(key, rounds);
      order.push(key);
    }
    rounds.push({ item, record: item.closed });
  }
  return order.map((key) => {
    const rounds = grouped.get(key)!.sort((a, b) => {
      const byDate = b.record.closed_on.localeCompare(a.record.closed_on);
      if (byDate) return byDate;
      const left = BigInt(b.item.sequence);
      const right = BigInt(a.item.sequence);
      return left > right ? 1 : left < right ? -1 : 0;
    });
    const first = rounds[0]!;
    const openedOn = rounds.reduce(
      (min, r) => (r.record.opened_on < min ? r.record.opened_on : min),
      first.record.opened_on,
    );
    const closedOn = rounds.reduce(
      (max, r) => (r.record.closed_on > max ? r.record.closed_on : max),
      first.record.closed_on,
    );
    const income = add(
      rounds.map((r) => r.record.income),
      2,
    );
    const expense = add(
      rounds.map((r) => r.record.expense),
      2,
    );
    const profit = add(
      rounds.map((r) => r.record.profit),
      2,
    );
    const channels = [
      ...new Set(
        rounds.map((r) => r.item.channel ?? "").filter((name) => name),
      ),
    ];
    // A round recorded without a broker channel stays visible: the merged row
    // must not claim every round belongs to the named channels.
    if (rounds.some((r) => !r.item.channel)) channels.push("未分渠道");
    return {
      instrument: first.item.instrument,
      rounds,
      quantity: add(
        rounds.map((r) => r.record.quantity),
        6,
      ),
      income,
      expense,
      fees: add(
        rounds.map((r) => r.record.fees),
        2,
      ),
      profit,
      // A single round keeps the recorded rate; merged rounds use the same
      // profit / expense rule the book projection applies.
      profitRate:
        rounds.length === 1
          ? first.record.profit_rate
          : closedRate(profit, expense),
      openedOn,
      closedOn,
      holdingDays: days(openedOn, closedOn),
      channels,
      channelLabel: channels.join("、"),
      newStock: rounds.some((r) => r.record.new_stock),
      currency: first.record.currency ?? first.item.instrument.currency,
    };
  });
}
