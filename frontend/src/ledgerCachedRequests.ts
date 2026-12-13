import {
  LedgerError,
  query,
  request,
  requestConditional,
  type Account,
} from "./ledger";
import type { EffectiveSummary } from "./accountRecords";
import {
  todayShanghai,
  validateBasis,
  validSummary,
  type AnalysisBasis,
} from "./ledgerView";
import {
  validateAnnualReturns,
  type AnnualReturns,
} from "./ledgerAnnualReturns";
import {
  benchmarkLookbackFrom,
  benchmarkRate,
  validBenchmark,
  type Benchmark,
  type BenchmarkCode,
} from "./ledgerBenchmark";
import { validateStockBook, type StockBook } from "./stockBook";
import { LedgerReadCache } from "./ledgerReadCache";
import type { CachedLedgerRequest } from "./useLedgerCachedRead";

type AccountIdentity = Pick<Account, "id" | "currency">;

export const defaultBenchmarks: BenchmarkCode[] = ["H00300", "usINX"];

export function stockBookCacheKey(a: AccountIdentity): string {
  return `stock-book-v3|${a.id}|${a.currency}`;
}

export function stockBookRequest(
  a: AccountIdentity,
): CachedLedgerRequest<StockBook> {
  const path = `/accounts/${encodeURIComponent(a.id)}/stock-book`;
  return {
    key: stockBookCacheKey(a),
    read: async (signal) =>
      validateStockBook(await request<StockBook>(path, { signal }), a),
    readConditional: async (signal, etag) => {
      const res = await requestConditional<StockBook>(path, { signal, etag });
      if (res.notModified) return res;
      return {
        notModified: false,
        data: validateStockBook(res.data, a),
        etag: res.etag,
      };
    },
  };
}

export function accountBasisRequest(
  a: AccountIdentity,
  from: string,
  to: string,
): CachedLedgerRequest<AnalysisBasis> {
  const path = `/accounts/${encodeURIComponent(a.id)}/analysis-basis${query({ from, to, include_changes: "0" })}`;
  return {
    key: `funded|${a.currency}|${path}`,
    read: async (signal) =>
      validateBasis(
        await request<AnalysisBasis>(path, { signal }),
        a,
        from,
        to,
      ),
    readConditional: async (signal, etag) => {
      const res = await requestConditional<AnalysisBasis>(path, {
        signal,
        etag,
      });
      if (res.notModified) return res;
      return {
        notModified: false,
        data: validateBasis(res.data, a, from, to),
        etag: res.etag,
      };
    },
  };
}

export function accountSummaryRequest(
  a: AccountIdentity,
): CachedLedgerRequest<EffectiveSummary> {
  const path = `/accounts/${encodeURIComponent(a.id)}/effective-summary`;
  return {
    key: `${todayShanghai()}|${a.currency}|${path}`,
    read: async (signal) => {
      const data = await request<EffectiveSummary>(path, { signal });
      if (!validSummary(data)) throw new LedgerError("invalid_response");
      return data;
    },
    readConditional: async (signal, etag) => {
      const res = await requestConditional<EffectiveSummary>(path, {
        signal,
        etag,
      });
      if (res.notModified) return res;
      if (!validSummary(res.data)) throw new LedgerError("invalid_response");
      return { notModified: false, data: res.data, etag: res.etag };
    },
  };
}

export function annualReturnsRequest(
  a: AccountIdentity,
  code: BenchmarkCode,
): CachedLedgerRequest<AnnualReturns> {
  const path = `/accounts/${encodeURIComponent(a.id)}/annual-returns${query({ benchmark: code })}`;
  const validate = (raw: AnnualReturns) => {
    try {
      return validateAnnualReturns(raw, a, code);
    } catch (error) {
      if (error instanceof LedgerError) throw error;
      throw new LedgerError("invalid_response");
    }
  };
  return {
    key: `funded|${todayShanghai()}|${a.currency}|${path}`,
    read: async (signal) =>
      validate(await request<AnnualReturns>(path, { signal })),
    readConditional: async (signal, etag) => {
      const res = await requestConditional<AnnualReturns>(path, {
        signal,
        etag,
      });
      if (res.notModified) return res;
      return {
        notModified: false,
        data: validate(res.data),
        etag: res.etag,
      };
    },
  };
}

// Use the requested coverage, not the first/last trading date (weekends differ).
const benchmarkKey = (code: BenchmarkCode, from: string, to: string) =>
  `${code}|${from}|${to}`;

export function peekBenchmark(
  cache: LedgerReadCache,
  code: BenchmarkCode,
  from: string,
  to: string,
): Benchmark | undefined {
  const covering = cache.find<Benchmark>((key) => {
    const [c, first, last] = key.split("|");
    return c === code && !!first && !!last && first <= from && last >= to;
  });
  if (!covering) return;
  return sliceBenchmark(covering.value, from, to);
}

function sliceBenchmark(value: Benchmark, from: string, to: string): Benchmark {
  const selected = value.items.filter(
    (item) => item.date >= from && item.date <= to,
  );
  return {
    ...value,
    from: selected[0]?.date ?? from,
    to: selected.at(-1)?.date ?? to,
    items: selected.map((item) => ({
      ...item,
      return: benchmarkRate(item.close, selected[0]!.close),
    })),
  };
}

export async function readBenchmark(
  cache: LedgerReadCache,
  code: BenchmarkCode,
  from: string,
  to: string,
  signal: AbortSignal,
  force = false,
): Promise<Benchmark> {
  if (signal.aborted) throw new DOMException("Read canceled", "AbortError");
  if (!force) {
    const cached = peekBenchmark(cache, code, from, to);
    if (cached) return cached;
  }
  let first = from,
    last = to;
  if (!force) {
    const overlapping = cache.find<Benchmark>((key) => {
      const [c, start, end] = key.split("|");
      return c === code && !!start && !!end && start <= to && end >= from;
    });
    if (overlapping) {
      const [, start, end] = overlapping.key.split("|");
      const unionFrom = start! < from ? start! : from;
      const unionTo = end! > to ? end! : to;
      const limit = new Date(`${unionFrom}T00:00:00Z`);
      limit.setUTCFullYear(limit.getUTCFullYear() + 15);
      if (unionTo <= limit.toISOString().slice(0, 10)) {
        first = unionFrom;
        last = unionTo;
      }
    }
  }
  const value = await cache.fetchConditional(
    benchmarkKey(code, first, last),
    async (sharedSignal, etag) => {
      const res = await requestConditional<unknown>(
        `/benchmark${query({ code, from: first, to: last })}`,
        { signal: sharedSignal, etag },
      );
      if (res.notModified) return res;
      if (
        !validBenchmark(res.data, code, first, last) ||
        res.data.items.some((item) => item.date < first || item.date > last)
      )
        throw new LedgerError("invalid_response");
      return { notModified: false, data: res.data, etag: res.etag };
    },
    signal,
    force,
  );
  return sliceBenchmark(value, from, to);
}

// One idle account at a time, with requests serialized. Only existing read APIs
// are used; importing/saving data or triggering source collection is impossible.
export async function prefetchAccount(
  account: AccountIdentity,
  accounts: LedgerReadCache,
  benchmarks: LedgerReadCache,
  signal: AbortSignal,
  options?: { holdingsOnly?: boolean },
) {
  const stock = stockBookRequest(account);
  await accounts.fetchConditional(
    stock.key,
    stock.readConditional!,
    signal,
    false,
  );
  if (options?.holdingsOnly || signal.aborted) return;
  const basisRequest = accountBasisRequest(account, "", todayShanghai());
  const basis = await accounts.fetchConditional(
    basisRequest.key,
    basisRequest.readConditional!,
    signal,
    false,
  );
  const summary = accountSummaryRequest(account);
  await accounts.fetchConditional(
    summary.key,
    summary.readConditional!,
    signal,
    false,
  );
  const annual = annualReturnsRequest(account, "H00300");
  await accounts.fetchConditional(
    annual.key,
    annual.readConditional!,
    signal,
    false,
  );
  const { effective_from: from, effective_to: to } = basis.returns;
  if (!from || !to || signal.aborted) return;
  for (const code of defaultBenchmarks) {
    if (signal.aborted) return;
    await readBenchmark(
      benchmarks,
      code,
      benchmarkLookbackFrom(from),
      to,
      signal,
    );
  }
}
