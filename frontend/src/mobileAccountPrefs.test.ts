import { describe, expect, it } from "vitest";
import type { Account, AccountListSummary } from "./ledger";
import type { Portfolio } from "./ledgerPortfolios";
import {
  buildSwitcherSections,
  decimalToCents,
  filterArchivedAccounts,
  loadMobileContext,
  loadPinnedAccounts,
  loadSwitcherMode,
  prioritizePrefetchAccounts,
  saveMobileContext,
  savePinnedAccounts,
  saveSwitcherMode,
  togglePinnedAccount,
} from "./mobileAccountPrefs";

function memoryStorage() {
  const map = new Map<string, string>();
  return {
    getItem: (key: string) => map.get(key) ?? null,
    setItem: (key: string, value: string) => {
      map.set(key, value);
    },
  };
}

function acct(
  id: string,
  name: string,
  currency: "CNY" | "HKD" | "USD",
  archived = false,
): Account {
  return {
    id,
    name,
    currency,
    opening_date: "2024-01-01",
    current_holdings_input: "manual_snapshot",
    opening_cash: "0.00",
    version: "1",
    archived: archived || undefined,
  };
}

function summary(
  latest: string | null,
  hasStockBook = true,
): AccountListSummary {
  return {
    row_count: latest ? 10 : 0,
    total_in: "1000.00",
    total_out: "0.00",
    latest_assets: latest,
    latest_asset_date: latest ? "2026-12-19" : null,
    profit: latest ? "100.00" : null,
    return_rate: latest ? "10.00" : null,
    has_stock_book: hasStockBook,
  };
}

describe("mobileAccountPrefs storage", () => {
  it("persists pinned accounts, switcher mode, and last context safely", () => {
    const storage = memoryStorage();
    expect(loadPinnedAccounts(storage)).toEqual([]);
    expect(loadSwitcherMode(storage)).toBe("group");
    expect(loadMobileContext(storage)).toBeNull();

    const pinned = togglePinnedAccount(togglePinnedAccount([], "a1"), "a2");
    savePinnedAccounts(pinned, storage);
    expect(loadPinnedAccounts(storage)).toEqual(["a1", "a2"]);
    expect(togglePinnedAccount(pinned, "a1")).toEqual(["a2"]);

    saveSwitcherMode("assets", storage);
    expect(loadSwitcherMode(storage)).toBe("assets");

    saveMobileContext(
      { scope: "account", accountId: "a2", portfolioId: "p1" },
      storage,
    );
    expect(loadMobileContext(storage)).toEqual({
      scope: "account",
      accountId: "a2",
      portfolioId: "p1",
    });
  });

  it("handles corrupt storage gracefully", () => {
    const broken = {
      getItem: () => "{not-json",
    };
    expect(loadPinnedAccounts(broken)).toEqual([]);
    expect(loadSwitcherMode(broken)).toBe("group");
    expect(loadMobileContext(broken)).toBeNull();
  });
});

describe("mobileAccountPrefs switcher grouping and sorting", () => {
  const accounts: Account[] = [
    acct("a-main", "21-25股票汇总", "CNY"),
    acct("a-gf-a", "高飞账户A股", "CNY"),
    acct("a-qm", "且慢", "CNY"),
    acct("a-gf-b", "高飞账户B股", "HKD"),
    acct("a-btc", "BTC", "USD"),
    acct("a-empty", "空账户", "CNY"),
    acct("a-arch", "思惠持仓", "CNY", true),
  ];
  const summaries: Record<string, AccountListSummary> = {
    "a-main": summary("2810608.61", true),
    "a-gf-a": summary("454554.53", true),
    "a-qm": summary("224434.00", false),
    "a-gf-b": summary("31385.17", true),
    "a-btc": summary("23851.69", false),
    "a-empty": summary(null, false),
    "a-arch": summary("0.00", false),
  };
  const portfolios: Portfolio[] = [
    {
      id: "pf-1",
      name: "家庭股票投资",
      currency: "CNY",
      account_ids: ["a-main", "a-qm", "a-btc", "a-arch"],
      version: "1",
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z",
    },
  ];

  it("groups by pinned, portfolio membership, and remaining accounts in group mode", () => {
    const sections = buildSwitcherSections({
      accounts,
      summaries,
      portfolios,
      pinnedIds: ["a-main", "a-gf-a"],
      mode: "group",
      query: "",
    });
    expect(
      sections.map((s) => [s.kind, s.title, s.accounts.map((a) => a.id)]),
    ).toEqual([
      ["pinned", "常用置顶", ["a-main", "a-gf-a"]],
      ["portfolio", "家庭股票投资 · 其余活跃", ["a-qm", "a-btc"]],
      ["other", "其他活跃账户", ["a-gf-b", "a-empty"]],
    ]);
  });

  it("sorts by latest assets descending with null assets last", () => {
    const sections = buildSwitcherSections({
      accounts,
      summaries,
      portfolios,
      pinnedIds: [],
      mode: "assets",
      query: "",
    });
    expect(sections).toHaveLength(1);
    expect(sections[0]!.accounts.map((a) => a.id)).toEqual([
      "a-main",
      "a-gf-a",
      "a-qm",
      "a-gf-b",
      "a-btc",
      "a-empty",
    ]);
  });

  it("groups by currency CNY -> HKD -> USD", () => {
    const sections = buildSwitcherSections({
      accounts,
      summaries,
      portfolios,
      pinnedIds: [],
      mode: "currency",
      query: "",
    });
    expect(sections.map((s) => [s.id, s.accounts.map((a) => a.id)])).toEqual([
      ["currency-CNY", ["a-main", "a-gf-a", "a-qm", "a-empty"]],
      ["currency-HKD", ["a-gf-b"]],
      ["currency-USD", ["a-btc"]],
    ]);
  });

  it("filters active and archived accounts by name or currency query", () => {
    const sections = buildSwitcherSections({
      accounts,
      summaries,
      portfolios,
      pinnedIds: ["a-main"],
      mode: "group",
      query: "hkd",
    });
    expect(sections.flatMap((s) => s.accounts.map((a) => a.id))).toEqual([
      "a-gf-b",
    ]);
    expect(filterArchivedAccounts(accounts, "思惠").map((a) => a.id)).toEqual([
      "a-arch",
    ]);
  });

  it("converts exact decimal strings to cents and prioritizes pinned prefetch", () => {
    expect(decimalToCents("2810608.61")).toBe(281060861n);
    expect(decimalToCents("-12.5")).toBe(-1250n);
    expect(decimalToCents(null)).toBeNull();
    expect(
      prioritizePrefetchAccounts(accounts.slice(0, 4), ["a-gf-b", "a-qm"]).map(
        (a) => a.id,
      ),
    ).toEqual(["a-gf-b", "a-qm", "a-main", "a-gf-a"]);
  });
});
