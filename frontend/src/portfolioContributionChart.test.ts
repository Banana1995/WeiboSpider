import { describe, expect, it } from "vitest";
import type { PortfolioBasis, PortfolioContribution } from "./ledgerPortfolios";
import { buildPortfolioPieModel } from "./portfolioContributionChart";

function metric(value: string | null, percentage: string | null = null) {
  return value === null
    ? {
        status: "unavailable" as const,
        value: null,
        percentage: null,
        reason: "no_interval",
      }
    : {
        status: "available" as const,
        value,
        percentage,
        reason: "",
      };
}

function makeMember(
  overrides: Partial<PortfolioContribution> & {
    account_id: string;
    name: string;
  },
): PortfolioContribution {
  return {
    currency: "CNY",
    state: "active",
    first_date: "2024-01-02",
    initial_assets: "100000.00",
    source_date: "2025-12-31",
    from: "2024-01-02",
    to: "2025-12-31",
    assets: "100000.00",
    asset_share: metric("0.500000000000", "50.00"),
    profit: metric("10000.00"),
    modified_dietz: metric("0.100000000000", "10.00"),
    xirr: metric("0.100000000000", "10.00"),
    twr: metric("0.100000000000", "10.00"),
    twr_annualized: metric("0.100000000000", "10.00"),
    carried: false,
    ...overrides,
  };
}

function makeBasis(
  members: PortfolioContribution[],
  closingAssets: string,
  totalProfit: string | null,
): PortfolioBasis {
  return {
    account_id: "pf-1",
    currency: "CNY",
    timezone: "Asia/Shanghai",
    from: "2024-01-02",
    to: "2025-12-31",
    revision: "rev",
    change_revision: "1",
    status: "current",
    previous_basis_affected: false,
    opening: null,
    closing: {
      date: "2025-12-31",
      sequence: "1",
      record_id: "r1",
      version: "1",
      flow: null,
      assets: closingAssets,
      status: "reported",
      source_id: "r1",
      source_version: "1",
      source_date: "2025-12-31",
      selected: true,
    },
    points: [],
    net_flow: "0.00",
    changes: [],
    returns: {
      revision: "rev",
      requested_from: "",
      requested_to: "2025-12-31",
      start_mode: "baseline",
      effective_from: "2024-01-02",
      effective_to: "2025-12-31",
      days: 365,
      period_days: 366,
      opening: null,
      closing: null,
      net_flow: "0.00",
      denominator: "100000",
      profit: metric(totalProfit),
      modified_dietz: metric("0.100000000000", "10.00"),
      xirr: metric("0.100000000000", "10.00"),
      twr: metric("0.100000000000", "10.00"),
      twr_annualized: metric("0.100000000000", "10.00"),
      warnings: [],
      flows: [],
      investor_flows: [],
      curve: [],
    },
    fx: [],
    portfolio: {
      id: "pf-1",
      name: "核心总组合",
      currency: "CNY",
      account_ids: members.map((m) => m.account_id),
      version: "1",
      created_at: "2024-01-02T00:00:00Z",
      updated_at: "2024-01-02T00:00:00Z",
    },
    members,
    entries: [],
    carried: false,
  };
}

describe("buildPortfolioPieModel", () => {
  it("tracks zero-asset archived members in assets mode and surfaces their profit in profit mode", () => {
    const basis = makeBasis(
      [
        makeMember({
          account_id: "a1",
          name: "活跃主户",
          assets: "300000.00",
          asset_share: metric("1.000000000000", "100.00"),
          profit: metric("60000.00"),
        }),
        makeMember({
          account_id: "a2",
          name: "清仓历史户",
          archived: true,
          assets: "0.00",
          asset_share: metric("0.000000000000", "0.00"),
          profit: metric("40000.00"),
        }),
      ],
      "300000.00",
      "100000.00",
    );

    const assetsModel = buildPortfolioPieModel(basis, "assets");
    expect(assetsModel.kind).toBe("assets");
    expect(assetsModel.slices).toHaveLength(1);
    expect(assetsModel.slices[0]!.accountId).toBe("a1");
    expect(assetsModel.zeroAssetCount).toBe(1);
    expect(assetsModel.zeroAssetArchivedCount).toBe(1);
    expect(assetsModel.shareByAccount.get("a2")?.label).toBe("0.00%");

    const profitModel = buildPortfolioPieModel(basis, "profit");
    expect(profitModel.kind).toBe("gains");
    expect(profitModel.slices).toHaveLength(2);
    expect(profitModel.slices[0]!.percent).toBe("60.00%");
    expect(profitModel.slices[1]!.accountId).toBe("a2");
    expect(profitModel.slices[1]!.archived).toBe(true);
    expect(profitModel.slices[1]!.percent).toBe("40.00%");
    expect(profitModel.negativeItems).toHaveLength(0);
  });

  it("separates losing members into negativeItems when gains and losses coexist", () => {
    const basis = makeBasis(
      [
        makeMember({
          account_id: "a1",
          name: "A股主户",
          profit: metric("90000.00"),
        }),
        makeMember({
          account_id: "a2",
          name: "定投户",
          profit: metric("30000.00"),
        }),
        makeMember({
          account_id: "a3",
          name: "港股副户",
          archived: true,
          profit: metric("-20000.00"),
        }),
      ],
      "300000.00",
      "100000.00",
    );

    const model = buildPortfolioPieModel(basis, "profit");
    expect(model.kind).toBe("gains");
    expect(model.slices.map((s) => [s.accountId, s.percent])).toEqual([
      ["a1", "75.00%"],
      ["a2", "25.00%"],
    ]);
    expect(model.negativeItems).toHaveLength(1);
    expect(model.negativeItems[0]!.accountId).toBe("a3");
    expect(model.negativeItems[0]!.amount).toBe("-20000.00");
    expect(model.centerLabel).toBe("盈利成员合计");
    expect(model.centerAmount).toBe("120000.00");
    expect(model.netProfit).toBe("100000.00");
    expect(model.shareByAccount.get("a3")).toEqual({
      label: "负贡献",
      width: "0%",
      negative: true,
    });
  });

  it("switches cleanly to loss distribution when every member is negative", () => {
    const basis = makeBasis(
      [
        makeMember({
          account_id: "a1",
          name: "账户一",
          profit: metric("-30000.00"),
        }),
        makeMember({
          account_id: "a2",
          name: "账户二",
          profit: metric("-10000.00"),
        }),
      ],
      "160000.00",
      "-40000.00",
    );

    const model = buildPortfolioPieModel(basis, "profit");
    expect(model.kind).toBe("losses");
    expect(model.centerLabel).toBe("区间总亏损");
    expect(model.centerAmount).toBe("-40000.00");
    expect(model.negativeItems).toHaveLength(0);
    expect(model.slices.map((s) => [s.accountId, s.percent])).toEqual([
      ["a1", "75.00%"],
      ["a2", "25.00%"],
    ]);
  });

  it("handles all-zero assets as an empty ring", () => {
    const basis = makeBasis(
      [
        makeMember({
          account_id: "a1",
          name: "清仓户",
          archived: true,
          assets: "0.00",
          asset_share: metric(null),
          profit: metric("50000.00"),
        }),
      ],
      "0.00",
      "50000.00",
    );

    const assetsModel = buildPortfolioPieModel(basis, "assets");
    expect(assetsModel.kind).toBe("empty");
    expect(assetsModel.slices).toHaveLength(0);
    expect(assetsModel.zeroAssetArchivedCount).toBe(1);
  });
});
