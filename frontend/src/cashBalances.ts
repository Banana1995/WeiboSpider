import { decimal, type Currency } from "./ledger";

export interface CashBalance {
  channel: string;
  currency: Currency;
  amount: string;
}
export const cashCurrencies: Currency[] = ["CNY", "HKD", "USD"];
export const currencyName: Record<Currency, string> = {
  CNY: "人民币",
  HKD: "港币",
  USD: "美元",
};
export function validCashBalances(rows: unknown): rows is CashBalance[] {
  if (!Array.isArray(rows) || rows.length > 96) return false;
  const keys = new Set<string>();
  return rows.every((r) => {
    if (
      !r ||
      typeof r.channel !== "string" ||
      r.channel === "" ||
      r.channel.trim() !== r.channel ||
      new TextEncoder().encode(r.channel).length > 128 ||
      /[\u0000-\u001f\u007f-\u009f]/.test(r.channel) ||
      !cashCurrencies.includes(r.currency) ||
      typeof r.amount !== "string" ||
      !decimal(r.amount, 2) ||
      r.amount.startsWith("-")
    )
      return false;
    const id = `${r.channel}\0${r.currency}`;
    if (keys.has(id)) return false;
    keys.add(id);
    return true;
  });
}
export function cashByCurrency(rows: CashBalance[]) {
  return cashCurrencies.flatMap((currency) => {
    const matching = rows.filter((r) => r.currency === currency);
    if (!matching.length) return [];
    const cents = matching.reduce((s, r) => {
      const [w, f = ""] = r.amount.split(".");
      return s + BigInt(w!) * 100n + BigInt(f.padEnd(2, "0"));
    }, 0n);
    return [
      {
        currency,
        amount: `${cents / 100n}.${(cents % 100n).toString().padStart(2, "0")}`,
      },
    ];
  });
}
