import { decimal, LedgerError, type Decimal, type Instrument } from "./ledger";
import { validCashBalances, type CashBalance } from "./cashBalances";

export interface CurrentPosition {
  instrument_id: string;
  quantity: Decimal;
}
export interface CurrentHoldings {
  account_id: string;
  audit_id: string;
  snapshot: {
    version: string;
    saved_at: string;
    cash: Decimal;
    cash_balances?: CashBalance[];
    positions: CurrentPosition[];
  } | null;
}
export interface CurrentHoldingsInput {
  securities?: Instrument[];
  expected_version: string;
  cash: Decimal;
  positions: CurrentPosition[];
}
export function validateCurrentHoldings(
  value: CurrentHoldings,
  accountId: string,
): CurrentHoldings {
  const s = value?.snapshot;
  if (
    !value ||
    value.account_id !== accountId ||
    (s === null
      ? value.audit_id !== ""
      : !s ||
        !/^[1-9]\d*$/.test(value.audit_id) ||
        !/^[1-9]\d*$/.test(s.version) ||
        !Number.isFinite(Date.parse(s.saved_at)) ||
        typeof s.cash !== "string" ||
        !decimal(s.cash, 2) ||
        s.cash.startsWith("-") ||
        (s.cash_balances !== undefined &&
          !validCashBalances(s.cash_balances)) ||
        !Array.isArray(s.positions) ||
        s.positions.length > 200 ||
        s.positions.some(
          (p, n) =>
            !/^[A-Za-z0-9_-]{1,128}$/.test(p.instrument_id) ||
            (n > 0 && p.instrument_id <= s.positions[n - 1]!.instrument_id) ||
            typeof p.quantity !== "string" ||
            !decimal(p.quantity, 6) ||
            p.quantity.startsWith("-") ||
            !/[1-9]/.test(p.quantity),
        ))
  )
    throw new LedgerError("invalid_response");
  return value;
}
