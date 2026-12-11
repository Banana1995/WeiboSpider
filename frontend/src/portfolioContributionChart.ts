import type { PortfolioBasis } from "./ledgerPortfolios";

export type PortfolioPieMode = "assets" | "profit";

export const PORTFOLIO_MEMBER_COLORS = [
  "#2b5ce6",
  "#12936f",
  "#d97706",
  "#7c5cff",
  "#d94452",
  "#0ea5e9",
] as const;

export function portfolioMemberColor(index: number): string {
  return PORTFOLIO_MEMBER_COLORS[index % PORTFOLIO_MEMBER_COLORS.length]!;
}

export interface PortfolioPieSlice {
  accountId: string;
  name: string;
  archived: boolean;
  color: string;
  /** Numeric magnitude for chart rendering only (display uses exact decimal strings). */
  chartValue: number;
  /** Exact signed/unsigned decimal amount string in portfolio currency. */
  amount: string;
  /** Formatted percentage string such as "75.16%". */
  percent: string;
}

export interface PortfolioNegativeItem {
  accountId: string;
  name: string;
  archived: boolean;
  color: string;
  amount: string;
}

export interface PortfolioMemberShareDisplay {
  label: string;
  width: string;
  negative?: boolean;
}

export interface PortfolioPieModel {
  mode: PortfolioPieMode;
  kind: "assets" | "gains" | "losses" | "empty";
  slices: PortfolioPieSlice[];
  negativeItems: PortfolioNegativeItem[];
  zeroAssetCount: number;
  zeroAssetArchivedCount: number;
  centerLabel: string;
  centerAmount: string;
  centerSigned: boolean;
  centerSub: string;
  positiveTotal: string | null;
  negativeTotal: string | null;
  netProfit: string | null;
  shareByAccount: Map<string, PortfolioMemberShareDisplay>;
}

function toCents(value: string): bigint {
  const negative = value.startsWith("-");
  const unsigned = negative ? value.slice(1) : value;
  const [whole = "0", fraction = ""] = unsigned.split(".");
  const total =
    BigInt(whole || "0") * 100n + BigInt(fraction.padEnd(2, "0").slice(0, 2));
  return negative ? -total : total;
}

function fromCents(value: bigint): string {
  const negative = value < 0n;
  const abs = negative ? -value : value;
  return `${negative ? "-" : ""}${abs / 100n}.${(abs % 100n).toString().padStart(2, "0")}`;
}

function percentText(
  part: bigint,
  total: bigint,
): {
  label: string;
  ratio: number;
} {
  if (total <= 0n || part <= 0n) return { label: "0.00%", ratio: 0 };
  // Round half away from zero to two decimal places (basis points).
  const bps = (part * 10000n + total / 2n) / total;
  const whole = bps / 100n;
  const frac = (bps % 100n).toString().padStart(2, "0");
  return {
    label: `${whole}.${frac}%`,
    ratio: Number(bps) / 100,
  };
}

function clampBarWidth(ratio: number): string {
  if (!Number.isFinite(ratio) || ratio <= 0) return "0%";
  return `${Math.max(4, Math.min(100, ratio))}%`;
}

export function buildPortfolioPieModel(
  basis: PortfolioBasis,
  mode: PortfolioPieMode,
): PortfolioPieModel {
  const members = basis.members;
  const shareByAccount = new Map<string, PortfolioMemberShareDisplay>();

  if (mode === "assets") {
    let totalCents = 0n;
    let zeroAssetCount = 0;
    let zeroAssetArchivedCount = 0;
    const positive: {
      index: number;
      cents: bigint;
      amount: string;
    }[] = [];

    for (let i = 0; i < members.length; i++) {
      const m = members[i]!;
      const c = toCents(m.assets);
      if (c > 0n) {
        totalCents += c;
        positive.push({ index: i, cents: c, amount: m.assets });
      } else {
        zeroAssetCount++;
        if (m.archived) zeroAssetArchivedCount++;
        shareByAccount.set(m.account_id, { label: "0.00%", width: "0%" });
      }
    }

    const slices: PortfolioPieSlice[] = positive.map((item) => {
      const m = members[item.index]!;
      const computed = percentText(item.cents, totalCents);
      const label =
        m.asset_share.percentage !== null
          ? `${m.asset_share.percentage}%`
          : computed.label;
      const ratio =
        m.asset_share.percentage !== null
          ? Number(m.asset_share.percentage)
          : computed.ratio;
      shareByAccount.set(m.account_id, {
        label,
        width: clampBarWidth(ratio),
      });
      return {
        accountId: m.account_id,
        name: m.name,
        archived: Boolean(m.archived),
        color: portfolioMemberColor(item.index),
        chartValue: Number(item.cents) / 100,
        amount: item.amount,
        percent: label,
      };
    });

    const totalAmount = basis.closing?.assets ?? fromCents(totalCents);
    return {
      mode,
      kind: slices.length ? "assets" : "empty",
      slices,
      negativeItems: [],
      zeroAssetCount,
      zeroAssetArchivedCount,
      centerLabel: "组合总资产",
      centerAmount: totalAmount,
      centerSigned: false,
      centerSub: `${basis.currency} · ${members.length} 个成员`,
      positiveTotal: null,
      negativeTotal: null,
      netProfit: basis.returns.profit.value,
      shareByAccount,
    };
  }

  // Profit contribution mode.
  const gains: { index: number; cents: bigint; amount: string }[] = [];
  const losses: { index: number; cents: bigint; amount: string }[] = [];
  let gainTotal = 0n;
  let lossAbsTotal = 0n;

  for (let i = 0; i < members.length; i++) {
    const m = members[i]!;
    if (m.profit.value === null) {
      shareByAccount.set(m.account_id, { label: "—", width: "0%" });
      continue;
    }
    const c = toCents(m.profit.value);
    if (c > 0n) {
      gainTotal += c;
      gains.push({ index: i, cents: c, amount: m.profit.value });
    } else if (c < 0n) {
      lossAbsTotal += -c;
      losses.push({ index: i, cents: c, amount: m.profit.value });
    } else {
      shareByAccount.set(m.account_id, { label: "0.00%", width: "0%" });
    }
  }

  if (gains.length > 0) {
    const slices: PortfolioPieSlice[] = gains.map((item) => {
      const m = members[item.index]!;
      const pct = percentText(item.cents, gainTotal);
      shareByAccount.set(m.account_id, {
        label: pct.label,
        width: clampBarWidth(pct.ratio),
      });
      return {
        accountId: m.account_id,
        name: m.name,
        archived: Boolean(m.archived),
        color: portfolioMemberColor(item.index),
        chartValue: Number(item.cents) / 100,
        amount: item.amount,
        percent: pct.label,
      };
    });

    const negativeItems: PortfolioNegativeItem[] = [...losses]
      .sort((a, b) => (a.cents < b.cents ? -1 : a.cents > b.cents ? 1 : 0))
      .map((item) => {
        const m = members[item.index]!;
        shareByAccount.set(m.account_id, {
          label: "负贡献",
          width: "0%",
          negative: true,
        });
        return {
          accountId: m.account_id,
          name: m.name,
          archived: Boolean(m.archived),
          color: portfolioMemberColor(item.index),
          amount: item.amount,
        };
      });

    const hasLosses = negativeItems.length > 0;
    const netAmount =
      basis.returns.profit.value ?? fromCents(gainTotal - lossAbsTotal);
    return {
      mode,
      kind: "gains",
      slices,
      negativeItems,
      zeroAssetCount: 0,
      zeroAssetArchivedCount: 0,
      centerLabel: hasLosses ? "盈利成员合计" : "区间净收益",
      centerAmount: hasLosses ? fromCents(gainTotal) : netAmount,
      centerSigned: true,
      centerSub: hasLosses
        ? `${basis.currency} · 另含 ${negativeItems.length} 项负贡献`
        : `${basis.currency} · 盈利贡献占比`,
      positiveTotal: fromCents(gainTotal),
      negativeTotal: hasLosses ? fromCents(-lossAbsTotal) : null,
      netProfit: netAmount,
      shareByAccount,
    };
  }

  if (losses.length > 0) {
    const slices: PortfolioPieSlice[] = losses.map((item) => {
      const m = members[item.index]!;
      const absCents = -item.cents;
      const pct = percentText(absCents, lossAbsTotal);
      shareByAccount.set(m.account_id, {
        label: `亏损 ${pct.label}`,
        width: clampBarWidth(pct.ratio),
        negative: true,
      });
      return {
        accountId: m.account_id,
        name: m.name,
        archived: Boolean(m.archived),
        color: portfolioMemberColor(item.index),
        chartValue: Number(absCents) / 100,
        amount: item.amount,
        percent: pct.label,
      };
    });

    const netAmount = basis.returns.profit.value ?? fromCents(-lossAbsTotal);
    return {
      mode,
      kind: "losses",
      slices,
      negativeItems: [],
      zeroAssetCount: 0,
      zeroAssetArchivedCount: 0,
      centerLabel: "区间总亏损",
      centerAmount: netAmount,
      centerSigned: true,
      centerSub: `${basis.currency} · 按亏损占比分布`,
      positiveTotal: null,
      negativeTotal: fromCents(-lossAbsTotal),
      netProfit: netAmount,
      shareByAccount,
    };
  }

  return {
    mode,
    kind: "empty",
    slices: [],
    negativeItems: [],
    zeroAssetCount: 0,
    zeroAssetArchivedCount: 0,
    centerLabel: "区间收益",
    centerAmount: basis.returns.profit.value ?? "0.00",
    centerSigned: true,
    centerSub: `${basis.currency} · 暂无收益分布`,
    positiveTotal: null,
    negativeTotal: null,
    netProfit: basis.returns.profit.value,
    shareByAccount,
  };
}
