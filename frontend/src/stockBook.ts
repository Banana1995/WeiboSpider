import {
  decimal,
  LedgerError,
  type Account,
  type Currency,
  type FXQuote,
  type Instrument,
  type StockQuote,
} from "./ledger";
import { opaqueID, validDay, validSummary, versionString } from "./ledgerView";
import type { EffectiveSummary } from "./accountRecords";
import { validCashBalances, type CashBalance } from "./cashBalances";
import { validChannelName } from "./ledgerChannels";

export interface DividendEvent {
  id: string;
  market: string;
  code: string;
  currency: Currency;
  per_share: string;
  record_date: string;
  ex_date: string;
  pay_date: string;
  source: string;
  content: string;
}
export interface StockEntry {
  fx_currency?: Currency;
  id: string;
  version: string;
  sequence: string;
  instrument_id: string;
  channel?: string;
  kind: "buy" | "sell" | "dividend" | "tax" | "closed";
  date: string;
  quantity: string;
  price: string;
  fee: string;
  amount: string;
  fx: string;
  note: string;
  voided: boolean;
  override?: boolean;
  opening?: boolean;
  subscription?: boolean;
  event?: DividendEvent;
  cycle?: string;
  settlement_fx?: FXQuote;
  closed?: ClosedRecord;
  created_at: string;
  updated_at: string;
}
export interface ClosedFlow {
  kind: "buy" | "sell" | "dividend" | "tax" | "subscribe";
  date: string;
  price: string;
  quantity: string;
  fee: string;
  amount: string;
  fx: string;
  note?: string;
}
export interface ClosedRecord {
  opened_on: string;
  closed_on: string;
  quantity: string;
  income: string;
  expense: string;
  fees: string;
  profit: string;
  profit_rate: string;
  holding_days?: number;
  new_stock?: boolean;
  currency?: Currency;
  flows: ClosedFlow[];
  source?: string;
}
export interface ClosedItem extends StockEntry {
  instrument: Instrument;
}
export interface StockMetrics {
  cost: string | null;
  diluted_cost: string | null;
  profit: string | null;
  profit_rate: string | null;
  total_profit: string | null;
  total_rate: string | null;
  dividends: string;
  fees: string;
  tax: string;
  pending_dividend: string;
}
export interface StockItem {
  instrument: Instrument;
  quantity: string;
  price: string | null;
  market_value: string | null;
  account_market_value: string | null;
  weight: string | null;
  quote_status: "current" | "prior_date" | "unavailable" | "closed";
  quote: StockQuote | null;
  fx: FXQuote | null;
  opening: boolean;
  metrics: StockMetrics;
  channels: { channel: string; quantity: string }[];
}
export interface DividendChannel {
  channel: string;
  quantity: string;
  amount: string;
}
export interface StockBook {
  settlement_currency?: Currency;
  channel_summaries?: StockChannelSummary[];
  cash_balances?: CashBalance[];
  hk_local_channels?: string[];
  refresh_misses?: number;
  account_id: string;
  currency: Currency;
  version: string;
  cash: string;
  cash_date: string;
  as_of: string;
  positions_value: string | null;
  total_assets: string | null;
  account_profit?: string | null;
  record_summary?: EffectiveSummary;
  complete: boolean;
  items: StockItem[];
  entries: StockEntry[];
  dividend_channels?: Record<string, DividendChannel[]>;
  closed: ClosedItem[];
  sync_checked_at: string;
  sync_message: string;
}
export interface StockChannelSummary {
  channel: string;
  cash_value: string | null;
  positions_value: string | null;
  total_assets: string | null;
  profit: string | null;
  holdings: {
    instrument_id: string;
    quantity: string | null;
    cost: string | null;
    market_value: string | null;
    account_market_value: string | null;
    profit: string | null;
    account_profit: string | null;
  }[];
}
export interface StockWriteResult {
  account_id: string;
  version: string;
  id: string;
  action: string;
}
export const stockLabels = {
  buy: "买入",
  sell: "卖出",
  dividend: "分红",
  tax: "红利税",
  closed: "已清仓",
};
export const positiveDecimal = (v: string, scale: number) =>
  decimal(v, scale) && !v.startsWith("-") && /[1-9]/.test(v);
const number = (v: unknown, scale: number, signed = false): v is string =>
  typeof v === "string" && decimal(v, scale) && (signed || !v.startsWith("-"));
const nullable = (v: unknown, scale: number, signed = false) =>
  v === null || number(v, scale, signed);
const channelRows = (
  v: unknown,
): v is { channel: string; quantity: string }[] =>
  Array.isArray(v) &&
  v.every(
    (row) =>
      row &&
      typeof row.channel === "string" &&
      typeof row.quantity === "string" &&
      decimal(row.quantity, 6),
  );
const ratio = (v: unknown) =>
  v === null || (typeof v === "string" && /^-?\d{1,40}\.\d{2}$/.test(v));
function validClosed(c: unknown): c is ClosedRecord {
  if (!c || typeof c !== "object") return false;
  const r = c as ClosedRecord;
  return (
    validDay(r.opened_on) &&
    validDay(r.closed_on) &&
    r.opened_on <= r.closed_on &&
    number(r.quantity, 6) &&
    number(r.income, 2) &&
    number(r.expense, 2) &&
    number(r.fees, 2) &&
    number(r.profit, 2, true) &&
    typeof r.profit_rate === "string" &&
    /^-?\d{1,20}(\.\d{1,2})?$/.test(r.profit_rate) &&
    (r.currency === undefined ||
      r.currency === null ||
      ["CNY", "HKD", "USD"].includes(r.currency)) &&
    Array.isArray(r.flows) &&
    r.flows.length <= 1000 &&
    r.flows.every(
      (f) =>
        f &&
        ["buy", "sell", "dividend", "tax", "subscribe"].includes(f.kind) &&
        validDay(f.date) &&
        number(f.price, 6) &&
        number(f.quantity, 6) &&
        number(f.fee, 2) &&
        number(f.amount, 2) &&
        number(f.fx, 8),
    )
  );
}
export function validateStockBook(
  b: StockBook,
  account: Pick<Account, "id" | "currency">,
): StockBook {
  if (
    !b ||
    b.account_id !== account.id ||
    b.currency !== account.currency ||
    !(b.version === "0" || versionString(b.version)) ||
    (b.record_summary !== undefined &&
      (b.version !== "0" || !validSummary(b.record_summary))) ||
    !number(b.cash, 2) ||
    (b.cash_balances !== undefined && !validCashBalances(b.cash_balances)) ||
    (b.hk_local_channels !== undefined &&
      (!Array.isArray(b.hk_local_channels) ||
        b.hk_local_channels.some(
          (ch: unknown) => typeof ch !== "string" || !ch.trim(),
        ))) ||
    !validDay(b.as_of) ||
    !(b.cash_date === "" || validDay(b.cash_date)) ||
    !nullable(b.positions_value, 2) ||
    !nullable(b.total_assets, 2) ||
    (b.account_profit !== undefined && !nullable(b.account_profit, 2, true)) ||
    typeof b.complete !== "boolean" ||
    b.complete !== (b.total_assets !== null) ||
    !Array.isArray(b.items) ||
    b.items.length > 200 ||
    !Array.isArray(b.entries) ||
    b.entries.length > 10000 ||
    typeof b.sync_checked_at !== "string" ||
    typeof b.sync_message !== "string"
  )
    throw new LedgerError("invalid_response");
  const ids = new Set<string>();
  const identities = new Set<string>();
  for (const row of b.items) {
    const i = row?.instrument,
      m = row?.metrics;
    if (
      !i ||
      !opaqueID(i.id) ||
      ids.has(i.id) ||
      typeof i.name !== "string" ||
      typeof i.market !== "string" ||
      typeof i.code !== "string" ||
      identities.has(`${i.market}/${i.code}`) ||
      !["CNY", "HKD", "USD"].includes(i.currency) ||
      !number(row.quantity, 6) ||
      !nullable(row.price, 6) ||
      !nullable(row.market_value, 2) ||
      !nullable(row.account_market_value, 2) ||
      !nullable(row.weight, 2) ||
      !["current", "prior_date", "unavailable", "closed"].includes(
        row.quote_status,
      ) ||
      typeof row.opening !== "boolean" ||
      !m ||
      !channelRows(row.channels) ||
      !nullable(m.cost, 6) ||
      !nullable(m.diluted_cost, 6, true) ||
      !nullable(m.profit, 2, true) ||
      !nullable(m.total_profit, 2, true) ||
      !ratio(m.profit_rate) ||
      !ratio(m.total_rate) ||
      !number(m.dividends, 2) ||
      !number(m.fees, 2) ||
      !number(m.tax, 2) ||
      !number(m.pending_dividend, 2)
    )
      throw new LedgerError("invalid_response");
    if (
      row.quote !== null &&
      (!row.quote ||
        row.quote.price !== row.price ||
        row.quote.currency !== i.currency ||
        !validDay(row.quote.date))
    )
      throw new LedgerError("invalid_response");
    ids.add(i.id);
    identities.add(`${i.market}/${i.code}`);
  }
  if (b.channel_summaries !== undefined) {
    if (!Array.isArray(b.channel_summaries))
      throw new LedgerError("invalid_response");
    const channels = new Set<string>();
    for (const row of b.channel_summaries) {
      if (
        !row ||
        (row.channel !== "" && !validChannelName(row.channel)) ||
        channels.has(row.channel) ||
        !nullable(row.cash_value, 2) ||
        !nullable(row.positions_value, 2) ||
        !nullable(row.total_assets, 2) ||
        !nullable(row.profit, 2, true) ||
        (row.total_assets !== null) !==
          (row.cash_value !== null && row.positions_value !== null) ||
        !Array.isArray(row.holdings)
      )
        throw new LedgerError("invalid_response");
      channels.add(row.channel);
      const held = new Set<string>();
      for (const h of row.holdings) {
        if (
          !h ||
          !ids.has(h.instrument_id) ||
          held.has(h.instrument_id) ||
          !(
            h.quantity === null ||
            (number(h.quantity, 6) && /[1-9]/.test(h.quantity))
          ) ||
          !nullable(h.cost, 6) ||
          !nullable(h.market_value, 2) ||
          !nullable(h.account_market_value, 2) ||
          !nullable(h.profit, 2, true) ||
          !nullable(h.account_profit, 2, true)
        )
          throw new LedgerError("invalid_response");
        held.add(h.instrument_id);
      }
    }
  }
  const entryIDs = new Set<string>();
  for (const c of b.closed ?? []) {
    if (c?.instrument && opaqueID(c.instrument.id)) ids.add(c.instrument.id);
  }
  for (const e of b.entries) {
    if (
      !e ||
      !opaqueID(e.id) ||
      entryIDs.has(e.id) ||
      !ids.has(e.instrument_id) ||
      !versionString(e.version) ||
      !versionString(e.sequence) ||
      !["buy", "sell", "dividend", "tax", "closed"].includes(e.kind) ||
      (e.channel !== undefined && typeof e.channel !== "string") ||
      !validDay(e.date) ||
      !number(e.quantity, 6) ||
      !number(e.price, 6) ||
      !number(e.fee, 2) ||
      !number(e.amount, 2) ||
      !number(e.fx, 8) ||
      typeof e.voided !== "boolean" ||
      typeof e.note !== "string" ||
      (e.kind === "closed" && !validClosed(e.closed)) ||
      (e.event &&
        (!opaqueID(e.event.id) ||
          !validDay(e.event.ex_date) ||
          !validDay(e.event.pay_date) ||
          !number(e.event.per_share, 6)))
    )
      throw new LedgerError("invalid_response");
    entryIDs.add(e.id);
  }
  if (b.dividend_channels !== undefined) {
    const channels = b.dividend_channels;
    if (!channels || typeof channels !== "object" || Array.isArray(channels))
      throw new LedgerError("invalid_response");
    for (const [id, parts] of Object.entries(channels)) {
      if (
        !entryIDs.has(id) ||
        !Array.isArray(parts) ||
        !parts.length ||
        parts.some(
          (p) =>
            !p ||
            typeof p.channel !== "string" ||
            (p.channel !== "" && !validChannelName(p.channel)) ||
            !number(p.quantity, 6) ||
            !number(p.amount, 2),
        )
      )
        throw new LedgerError("invalid_response");
    }
  }
  if (b.closed !== undefined && !Array.isArray(b.closed))
    throw new LedgerError("invalid_response");
  for (const c of b.closed ?? []) {
    if (
      !c ||
      !c.instrument ||
      !opaqueID(c.instrument.id) ||
      typeof c.instrument.market !== "string" ||
      typeof c.instrument.code !== "string" ||
      typeof c.instrument.name !== "string" ||
      !["CNY", "HKD", "USD"].includes(c.instrument.currency) ||
      c.kind !== "closed" ||
      !validClosed(c.closed)
    )
      throw new LedgerError("invalid_response");
  }
  return b;
}
export interface StockItemQuote {
  instrument_id: string;
  quantity: string;
  price: string | null;
  market_value: string | null;
  account_market_value: string | null;
  weight: string | null;
  quote_status: "current" | "prior_date" | "unavailable" | "closed";
  quote: StockQuote | null;
  fx: FXQuote | null;
  metrics: StockMetrics;
}
export interface StockBookQuotes {
  record_summary?: EffectiveSummary;
  account_id: string;
  currency: Currency;
  version: string;
  as_of: string;
  cash: string;
  cash_date: string;
  positions_value: string | null;
  total_assets: string | null;
  account_profit?: string | null;
  complete: boolean;
  items: StockItemQuote[];
  channel_summaries?: StockChannelSummary[];
  sync_checked_at: string;
  sync_message: string;
}
export function applyStockBookQuotes(
  book: StockBook,
  quotes: StockBookQuotes,
  account: Pick<Account, "id" | "currency">,
): StockBook | null {
  if (
    !quotes ||
    quotes.account_id !== book.account_id ||
    quotes.currency !== book.currency ||
    quotes.version !== book.version ||
    quotes.as_of !== book.as_of ||
    quotes.cash !== book.cash ||
    quotes.cash_date !== book.cash_date ||
    !Array.isArray(quotes.items) ||
    quotes.items.length !== book.items.length
  ) {
    return null;
  }
  const byID = new Map<string, StockItemQuote>();
  for (const row of quotes.items) {
    if (!row || !opaqueID(row.instrument_id) || byID.has(row.instrument_id))
      return null;
    byID.set(row.instrument_id, row);
  }
  const nextItems: StockItem[] = [];
  for (const item of book.items) {
    const q = byID.get(item.instrument.id);
    if (!q || q.quantity !== item.quantity) return null;
    nextItems.push({
      ...item,
      price: q.price,
      market_value: q.market_value,
      account_market_value: q.account_market_value,
      weight: q.weight,
      quote_status: q.quote_status,
      quote: q.quote,
      fx: q.fx,
      metrics: q.metrics,
    });
  }
  const merged: StockBook = {
    ...book,
    positions_value: quotes.positions_value,
    total_assets: quotes.total_assets,
    account_profit: quotes.account_profit,
    record_summary: quotes.record_summary,
    complete: quotes.complete,
    items: nextItems,
    channel_summaries: quotes.channel_summaries,
    sync_checked_at: quotes.sync_checked_at,
    sync_message: quotes.sync_message,
  };
  return validateStockBook(merged, account);
}
export const stockTone = (value: string | null) =>
  value == null || !/[1-9]/.test(value)
    ? ""
    : value.startsWith("-")
      ? "stock-loss"
      : "stock-gain";
const units = (s: string, scale: number) => {
  const [w, f = ""] = s.split(".");
  return BigInt(w! + f.padEnd(scale, "0"));
};
export function tradePreview(
  quantity: string,
  price: string,
  fee: string,
  kind: string,
): string | null {
  if (
    !positiveDecimal(quantity, 6) ||
    !positiveDecimal(price, 6) ||
    !number(fee, 2)
  )
    return null;
  const gross =
    (units(quantity, 6) * units(price, 6) + 5000000000n) / 10000000000n;
  const net = gross + (kind === "sell" ? -units(fee, 2) : units(fee, 2));
  if (net < 0n || net > 9223372036854775807n) return null;
  return `${net / 100n}.${(net % 100n).toString().padStart(2, "0")}`;
}
