import { describe, expect, it } from "vitest";
import {
  formatMobileAxisMoney,
  formatMobileAxisPercent,
  formatMobileCompactMoney,
  formatMobileUnitHint,
  formatPositionWeight,
  marketBadgeClass,
  signedMetricPercent,
  signedRateText,
} from "./mobileFormat";

describe("mobileFormat", () => {
  it("formats mobile money Y-axis ticks into intuitive 万 / 亿 units without trailing zero spam", () => {
    expect(formatMobileAxisMoney(0)).toBe("0");
    expect(formatMobileAxisMoney(0.2)).toBe("0");
    expect(formatMobileAxisMoney(5000)).toBe("5,000");
    expect(formatMobileAxisMoney(-2500)).toBe("-2,500");
    expect(formatMobileAxisMoney(10000)).toBe("1万");
    expect(formatMobileAxisMoney(12500)).toBe("1.25万");
    expect(formatMobileAxisMoney(150000)).toBe("15万");
    expect(formatMobileAxisMoney(-130000)).toBe("-13万");
    expect(formatMobileAxisMoney(2810000)).toBe("281万");
    expect(formatMobileAxisMoney(99999999)).toBe("1亿");
    expect(formatMobileAxisMoney(125000000)).toBe("1.25亿");
    expect(formatMobileAxisMoney(-200000000)).toBe("-2亿");
  });

  it("formats mobile percentage Y-axis ticks cleanly without redundant .00", () => {
    expect(formatMobileAxisPercent(0)).toBe("0%");
    expect(formatMobileAxisPercent(0.05)).toBe("5%");
    expect(formatMobileAxisPercent(0.35)).toBe("35%");
    expect(formatMobileAxisPercent(0.025)).toBe("2.5%");
    expect(formatMobileAxisPercent(0.0125)).toBe("1.25%");
    expect(formatMobileAxisPercent(-0.15)).toBe("-15%");
  });

  it("formats exact decimal strings into compact 万 / 亿 strings via BigInt", () => {
    expect(formatMobileCompactMoney(null)).toBe("—");
    expect(formatMobileCompactMoney("0.00", true)).toBe("0");
    expect(formatMobileCompactMoney("3579.12", true)).toBe("+3,579");
    expect(formatMobileCompactMoney("-1955.40", true)).toBe("-1,955");
    expect(formatMobileCompactMoney("50000.00")).toBe("5万");
    expect(formatMobileCompactMoney("300000.00")).toBe("30万");
    expect(formatMobileCompactMoney("142000.00", true)).toBe("+14.2万");
    expect(formatMobileCompactMoney("-130318.00", true)).toBe("-13.03万");
    expect(formatMobileCompactMoney("2810609.45")).toBe("281.06万");
    expect(formatMobileCompactMoney("125000000.00", true)).toBe("+1.25亿");
  });

  it("emits secondary unit hint only for 6+ integer digits (>= 10万)", () => {
    expect(formatMobileUnitHint("99999.00")).toBe("");
    expect(formatMobileUnitHint("100000.00")).toBe("10万");
    expect(formatMobileUnitHint("2810609.00")).toBe("281.06万");
    expect(formatMobileUnitHint("-130318.00", true)).toBe("-13.03万");
  });

  it("enforces explicit + sign on positive percentages and preserves negative/zero", () => {
    expect(
      signedMetricPercent({
        value: "0.325900000000",
        percentage: "32.59",
        status: "available",
        reason: "",
      }),
    ).toBe("+32.59%");
    expect(
      signedMetricPercent({
        value: "-0.051400000000",
        percentage: "-5.14",
        status: "available",
        reason: "",
      }),
    ).toBe("-5.14%");
    expect(
      signedMetricPercent({
        value: "0.000000000000",
        percentage: "0.00",
        status: "available",
        reason: "",
      }),
    ).toBe("0.00%");
    expect(
      signedMetricPercent({
        value: null,
        percentage: null,
        status: "unavailable",
        reason: "no_interval",
      }),
    ).toBe("—");

    expect(signedRateText("2.39")).toBe("+2.39%");
    expect(signedRateText("+2.39%")).toBe("+2.39%");
    expect(signedRateText("-5.14")).toBe("-5.14%");
    expect(signedRateText("0.00")).toBe("0.00%");
    expect(signedRateText(null)).toBe("—");
  });

  it("normalizes position weights to 1 decimal place and computes progress widths", () => {
    expect(formatPositionWeight(null)).toEqual({ text: "—", barWidth: "0%" });
    expect(formatPositionWeight("69.91")).toEqual({
      text: "69.9%",
      barWidth: "70%",
    });
    expect(formatPositionWeight("14.02")).toEqual({
      text: "14.0%",
      barWidth: "14%",
    });
    expect(formatPositionWeight("0.04")).toEqual({
      text: "<0.1%",
      barWidth: "4%",
    });
    expect(formatPositionWeight("100.00")).toEqual({
      text: "100%",
      barWidth: "100%",
    });
    expect(marketBadgeClass("SH")).toBe("is-sh");
    expect(marketBadgeClass("HK")).toBe("is-hk");
    expect(marketBadgeClass("US")).toBe("is-us");
  });
});
