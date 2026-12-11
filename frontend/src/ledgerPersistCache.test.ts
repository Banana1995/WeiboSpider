import { afterEach, describe, expect, it, vi } from "vitest";
import { LedgerReadCache } from "./ledgerReadCache";
import {
  __resetPersistMirrorForTest,
  clearAllPersisted,
  hydrateLedgerPersist,
  peekPersisted,
  putPersisted,
} from "./ledgerPersistCache";
import { notifySessionChange, siteUser } from "./siteAccount";
import {
  applyStockBookQuotes,
  type StockBook,
  type StockBookQuotes,
} from "./stockBook";

function fakeIndexedDB() {
  const store = new Map<string, unknown>();
  const makeReq = <T>(fn: () => T) => {
    const req: {
      result?: T;
      onsuccess?: () => void;
      onerror?: () => void;
      onupgradeneeded?: () => void;
      onblocked?: () => void;
    } = {};
    queueMicrotask(() => {
      req.result = fn();
      req.onsuccess?.();
    });
    return req;
  };
  const db = {
    objectStoreNames: { contains: () => true },
    createObjectStore: () => ({}),
    transaction: () => {
      const tx: {
        oncomplete?: () => void;
        onerror?: () => void;
        onabort?: () => void;
        objectStore: () => unknown;
      } = {
        objectStore: () => ({
          getAll: () => makeReq(() => [...store.values()]),
          put: (entry: { key: string }) => {
            store.set(entry.key, entry);
            queueMicrotask(() => tx.oncomplete?.());
          },
          delete: (key: string) => {
            store.delete(key);
            queueMicrotask(() => tx.oncomplete?.());
          },
          clear: () => {
            store.clear();
            queueMicrotask(() => tx.oncomplete?.());
          },
        }),
      };
      return tx;
    },
  };
  return {
    store,
    idb: {
      open: () => makeReq(() => db),
    },
  };
}

afterEach(() => {
  __resetPersistMirrorForTest();
  siteUser.value = undefined;
  vi.unstubAllGlobals();
});

describe("conditional cache revalidation and IndexedDB persistence", () => {
  it("reuses cached data on 304 Not Modified without re-downloading payload", async () => {
    const cache = new LedgerReadCache();
    const signal = new AbortController().signal;
    const reader = vi
      .fn()
      .mockResolvedValueOnce({
        notModified: false as const,
        data: { v: 1 },
        etag: '"abc"',
      })
      .mockResolvedValueOnce({
        notModified: true as const,
        etag: '"abc"',
      });

    const first = await cache.fetchConditional("k", reader, signal, true);
    expect(first).toEqual({ v: 1 });
    expect(reader).toHaveBeenNthCalledWith(1, expect.any(AbortSignal), "");

    const second = await cache.fetchConditional("k", reader, signal, true);
    expect(second).toEqual({ v: 1 });
    expect(reader).toHaveBeenNthCalledWith(2, expect.any(AbortSignal), '"abc"');
  });

  it("isolates persisted cache by siteUser and clears on session change", async () => {
    const { store, idb } = fakeIndexedDB();
    vi.stubGlobal("indexedDB", idb);
    siteUser.value = { id: "user-1", username: "alice" };
    await hydrateLedgerPersist("user-1");
    putPersisted("list:accounts", [{ id: "a" }], '"e1"');
    await new Promise((r) => setTimeout(r, 0));
    expect(peekPersisted("list:accounts")?.value).toEqual([{ id: "a" }]);
    expect(store.size).toBe(1);

    // Switch user: must not expose user-1 data.
    siteUser.value = { id: "user-2", username: "bob" };
    await hydrateLedgerPersist("user-2");
    expect(peekPersisted("list:accounts")).toBeUndefined();

    // Logout / session change clears persisted store completely.
    siteUser.value = { id: "user-1", username: "alice" };
    await hydrateLedgerPersist("user-1");
    expect(peekPersisted("list:accounts")?.value).toEqual([{ id: "a" }]);
    notifySessionChange();
    await new Promise((r) => setTimeout(r, 0));
    expect(peekPersisted("list:accounts")).toBeUndefined();
    expect(store.size).toBe(0);
    await clearAllPersisted();
  });

  it("merges lightweight live stock quotes into cached book and rejects version drift", () => {
    const baseBook: StockBook = {
      account_id: "acct-1",
      currency: "CNY",
      version: "7",
      cash: "1000.00",
      cash_date: "2026-12-10",
      as_of: "2026-12-11",
      positions_value: "2000.00",
      total_assets: "3000.00",
      complete: true,
      items: [
        {
          instrument: {
            id: "sh-600519",
            market: "SH",
            code: "600519",
            name: "贵州茅台",
            currency: "CNY",
          },
          quantity: "10.000000",
          price: "200.000000",
          market_value: "2000.00",
          account_market_value: "2000.00",
          weight: "66.67",
          quote_status: "current",
          quote: {
            symbol: "sh600519",
            price: "200.000000",
            currency: "CNY",
            source: "tencent",
            date: "2026-12-11",
            quoted_at: "2026-12-11T02:00:00Z",
            fetched_at: "2026-12-11T02:00:01Z",
          },
          fx: null,
          opening: false,
          metrics: {
            cost: "150.000000",
            diluted_cost: "150.000000",
            profit: "500.00",
            profit_rate: "33.33",
            total_profit: "500.00",
            total_rate: "33.33",
            dividends: "0.00",
            fees: "0.00",
            tax: "0.00",
            pending_dividend: "0.00",
          },
          channels: [{ channel: "华泰", quantity: "10.000000" }],
        },
      ],
      entries: [],
      closed: [],
      sync_checked_at: "2026-12-11T02:00:00Z",
      sync_message: "",
    };

    const nextQuotes: StockBookQuotes = {
      account_id: "acct-1",
      currency: "CNY",
      version: "7",
      as_of: "2026-12-11",
      cash: "1000.00",
      cash_date: "2026-12-10",
      positions_value: "2200.00",
      total_assets: "3200.00",
      complete: true,
      items: [
        {
          instrument_id: "sh-600519",
          quantity: "10.000000",
          price: "220.000000",
          market_value: "2200.00",
          account_market_value: "2200.00",
          weight: "68.75",
          quote_status: "current",
          quote: {
            symbol: "sh600519",
            price: "220.000000",
            currency: "CNY",
            source: "tencent",
            date: "2026-12-11",
            quoted_at: "2026-12-11T02:20:00Z",
            fetched_at: "2026-12-11T02:20:01Z",
          },
          fx: null,
          metrics: {
            cost: "150.000000",
            diluted_cost: "150.000000",
            profit: "700.00",
            profit_rate: "46.67",
            total_profit: "700.00",
            total_rate: "46.67",
            dividends: "0.00",
            fees: "0.00",
            tax: "0.00",
            pending_dividend: "0.00",
          },
        },
      ],
      sync_checked_at: "2026-12-11T02:20:00Z",
      sync_message: "",
    };

    const merged = applyStockBookQuotes(baseBook, nextQuotes, {
      id: "acct-1",
      currency: "CNY",
    });
    expect(merged).not.toBeNull();
    expect(merged!.total_assets).toBe("3200.00");
    expect(merged!.items[0]!.price).toBe("220.000000");
    expect(merged!.items[0]!.metrics.profit).toBe("700.00");
    expect(merged!.items[0]!.channels).toEqual([
      { channel: "华泰", quantity: "10.000000" },
    ]);

    // Version change must return null so caller performs a full stock-book read.
    const drifted = applyStockBookQuotes(
      baseBook,
      { ...nextQuotes, version: "8" },
      { id: "acct-1", currency: "CNY" },
    );
    expect(drifted).toBeNull();
  });
});
