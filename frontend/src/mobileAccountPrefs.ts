// Mobile-only local preferences and pure account switcher organization.
// Only opaque account/portfolio IDs and UI enum modes are stored locally,
// never account names or monetary values.
import type { Account, AccountListSummary, Currency } from "./ledger";
import type { Portfolio } from "./ledgerPortfolios";
import { accountKey } from "./siteAccount";

export type SwitcherGroupMode = "group" | "assets" | "currency";
export type MobileAppScope = "portfolios" | "account";

export interface MobileLastContext {
  scope: MobileAppScope;
  accountId?: string;
  portfolioId?: string;
}

export interface SwitcherSection {
  id: string;
  title: string;
  kind: "pinned" | "portfolio" | "other" | "assets" | "currency";
  accounts: Account[];
}

const PINNED_KEY = "ledger.mobile.pinned-accounts.v1";
const MODE_KEY = "ledger.mobile.switcher-mode.v1";
const CONTEXT_KEY = "ledger.mobile.last-context.v1";
const CURRENCY_ORDER: readonly Currency[] = ["CNY", "HKD", "USD"];

function safeStorage(): Storage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}

export function loadPinnedAccounts(
  storage: Pick<Storage, "getItem"> | undefined = safeStorage(),
): string[] {
  if (!storage) return [];
  try {
    const raw = storage.getItem(accountKey(PINNED_KEY));
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const id of parsed) {
      if (typeof id === "string" && id && !seen.has(id)) {
        seen.add(id);
        out.push(id);
      }
    }
    return out;
  } catch {
    return [];
  }
}

export function savePinnedAccounts(
  ids: string[],
  storage: Pick<Storage, "setItem"> | undefined = safeStorage(),
): void {
  if (!storage) return;
  try {
    storage.setItem(accountKey(PINNED_KEY), JSON.stringify(ids));
  } catch {
    // Ignore storage quota or privacy-mode failures.
  }
}

export function togglePinnedAccount(
  ids: string[],
  accountId: string,
): string[] {
  if (!accountId) return ids;
  return ids.includes(accountId)
    ? ids.filter((id) => id !== accountId)
    : [...ids, accountId];
}

export function loadSwitcherMode(
  storage: Pick<Storage, "getItem"> | undefined = safeStorage(),
): SwitcherGroupMode {
  if (!storage) return "group";
  try {
    const raw = storage.getItem(accountKey(MODE_KEY));
    if (raw === "group" || raw === "assets" || raw === "currency") return raw;
    return "group";
  } catch {
    return "group";
  }
}

export function saveSwitcherMode(
  mode: SwitcherGroupMode,
  storage: Pick<Storage, "setItem"> | undefined = safeStorage(),
): void {
  if (!storage) return;
  try {
    storage.setItem(accountKey(MODE_KEY), mode);
  } catch {
    // Ignore storage errors.
  }
}

export function loadMobileContext(
  storage: Pick<Storage, "getItem"> | undefined = safeStorage(),
): MobileLastContext | null {
  if (!storage) return null;
  try {
    const raw = storage.getItem(accountKey(CONTEXT_KEY));
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return null;
    const obj = parsed as Record<string, unknown>;
    if (obj.scope !== "portfolios" && obj.scope !== "account") return null;
    return {
      scope: obj.scope,
      accountId:
        typeof obj.accountId === "string" && obj.accountId
          ? obj.accountId
          : undefined,
      portfolioId:
        typeof obj.portfolioId === "string" && obj.portfolioId
          ? obj.portfolioId
          : undefined,
    };
  } catch {
    return null;
  }
}

export function saveMobileContext(
  ctx: MobileLastContext,
  storage: Pick<Storage, "setItem"> | undefined = safeStorage(),
): void {
  if (!storage) return;
  try {
    storage.setItem(accountKey(CONTEXT_KEY), JSON.stringify(ctx));
  } catch {
    // Ignore storage errors.
  }
}

export function decimalToCents(
  value: string | null | undefined,
): bigint | null {
  if (value == null) return null;
  const trimmed = value.trim();
  if (!/^-?\d+(?:\.\d+)?$/.test(trimmed)) return null;
  const neg = trimmed.startsWith("-");
  const [whole = "0", frac = ""] = (neg ? trimmed.slice(1) : trimmed).split(
    ".",
  );
  const cents =
    BigInt(whole || "0") * 100n + BigInt(frac.padEnd(2, "0").slice(0, 2));
  return neg ? -cents : cents;
}

function compareByAssetsDesc(
  summaries: Record<string, AccountListSummary>,
  orderIndex: Map<string, number>,
) {
  return (a: Account, b: Account): number => {
    const left = decimalToCents(summaries[a.id]?.latest_assets);
    const right = decimalToCents(summaries[b.id]?.latest_assets);
    if (left === null && right === null) {
      return (orderIndex.get(a.id) ?? 0) - (orderIndex.get(b.id) ?? 0);
    }
    if (left === null) return 1;
    if (right === null) return -1;
    if (left !== right) return left > right ? -1 : 1;
    return (orderIndex.get(a.id) ?? 0) - (orderIndex.get(b.id) ?? 0);
  };
}

export function matchesAccountQuery(account: Account, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return (
    account.name.toLowerCase().includes(q) ||
    account.currency.toLowerCase().includes(q)
  );
}

export function buildSwitcherSections(options: {
  accounts: Account[];
  summaries: Record<string, AccountListSummary>;
  portfolios: Portfolio[];
  pinnedIds: string[];
  mode: SwitcherGroupMode;
  query: string;
}): SwitcherSection[] {
  const { summaries, portfolios, pinnedIds, mode, query } = options;
  const active = options.accounts.filter(
    (a) => !a.archived && matchesAccountQuery(a, query),
  );
  if (!active.length) return [];

  const orderIndex = new Map(active.map((a, idx) => [a.id, idx]));
  const sortByAssets = compareByAssetsDesc(summaries, orderIndex);

  if (mode === "assets") {
    return [
      {
        id: "assets-desc",
        title: "按资产规模降序",
        kind: "assets",
        accounts: [...active].sort(sortByAssets),
      },
    ];
  }

  if (mode === "currency") {
    const sections: SwitcherSection[] = [];
    for (const ccy of CURRENCY_ORDER) {
      const list = active.filter((a) => a.currency === ccy).sort(sortByAssets);
      if (list.length) {
        sections.push({
          id: `currency-${ccy}`,
          title: `${ccy} 账户`,
          kind: "currency",
          accounts: list,
        });
      }
    }
    return sections;
  }

  // Default "group" mode: Pinned -> Portfolio groups -> Other / All active.
  const sections: SwitcherSection[] = [];
  const used = new Set<string>();
  const activeById = new Map(active.map((a) => [a.id, a]));

  const pinned: Account[] = [];
  for (const id of pinnedIds) {
    const hit = activeById.get(id);
    if (hit && !used.has(id)) {
      pinned.push(hit);
      used.add(id);
    }
  }
  if (pinned.length) {
    sections.push({
      id: "pinned",
      title: "常用置顶",
      kind: "pinned",
      accounts: pinned,
    });
  }

  let hasPortfolioSection = false;
  for (const portfolio of portfolios) {
    const members = active
      .filter((a) => !used.has(a.id) && portfolio.account_ids.includes(a.id))
      .sort(sortByAssets);
    if (members.length) {
      hasPortfolioSection = true;
      for (const m of members) used.add(m.id);
      const hasPinnedInPortfolio = pinned.some((p) =>
        portfolio.account_ids.includes(p.id),
      );
      sections.push({
        id: `portfolio-${portfolio.id}`,
        title: hasPinnedInPortfolio
          ? `${portfolio.name} · 其余活跃`
          : portfolio.name,
        kind: "portfolio",
        accounts: members,
      });
    }
  }

  const remaining = active.filter((a) => !used.has(a.id)).sort(sortByAssets);
  if (remaining.length) {
    const anyPortfolioContainsActive =
      hasPortfolioSection ||
      portfolios.some((p) => active.some((a) => p.account_ids.includes(a.id)));
    sections.push({
      id: "other",
      title: anyPortfolioContainsActive
        ? "其他活跃账户"
        : pinned.length
          ? "其余活跃账户"
          : "全部活跃账户",
      kind: "other",
      accounts: remaining,
    });
  }

  return sections;
}

export function filterArchivedAccounts(
  accounts: Account[],
  query: string,
): Account[] {
  return accounts.filter(
    (a) => Boolean(a.archived) && matchesAccountQuery(a, query),
  );
}

export function prioritizePrefetchAccounts(
  activeAccounts: Account[],
  pinnedIds: string[],
): Account[] {
  if (!pinnedIds.length) return activeAccounts;
  const rank = new Map(pinnedIds.map((id, i) => [id, i]));
  return [...activeAccounts].sort((a, b) => {
    const ra = rank.get(a.id) ?? Number.MAX_SAFE_INTEGER;
    const rb = rank.get(b.id) ?? Number.MAX_SAFE_INTEGER;
    return ra - rb;
  });
}
