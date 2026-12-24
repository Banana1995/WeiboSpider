import { returnPercent, type ReturnMetric } from "./ledgerReturns";
import { signedWholeMoney, wholeMoney } from "./ledgerView";

function trimDecimalZeros(fixed: string): string {
  return fixed.replace(/\.?0+$/, "");
}

/**
 * 移动端图表金额纵轴格式化（万 / 亿紧凑刻度，消除一串 0 的视觉负担）。
 * 仅在 appMode 图表纵轴调用，桌面端保持原样。
 */
export function formatMobileAxisMoney(value: number): string {
  if (!Number.isFinite(value)) return "";
  if (Math.abs(value) < 0.5) return "0";
  const sign = value < 0 ? "-" : "";
  const abs = Math.abs(value);
  if (abs >= 1e8) {
    return `${sign}${trimDecimalZeros((abs / 1e8).toFixed(2))}亿`;
  }
  if (abs >= 1e4) {
    const wan = Number((abs / 1e4).toFixed(2));
    if (wan >= 1e4) {
      return `${sign}${trimDecimalZeros((abs / 1e8).toFixed(2))}亿`;
    }
    return `${sign}${trimDecimalZeros(wan.toFixed(2))}万`;
  }
  return (
    sign +
    Math.round(abs)
      .toString()
      .replace(/\B(?=(\d{3})+(?!\d))/g, ",")
  );
}

/**
 * 移动端图表收益率纵轴格式化（裁掉冗余 .00，保留必要的 1~2 位有效小数）。
 */
export function formatMobileAxisPercent(value: number): string {
  if (!Number.isFinite(value)) return "";
  const pct = value * 100;
  if (Math.abs(pct) < 0.005) return "0%";
  const sign = pct < 0 ? "-" : "";
  return `${sign}${trimDecimalZeros(Math.abs(pct).toFixed(2))}%`;
}

function parseExactCents(
  value: string | null | undefined,
): { negative: boolean; cents: bigint } | null {
  if (value == null) return null;
  const trimmed = value.trim();
  if (!trimmed || !/^-?\d+(\.\d+)?$/.test(trimmed)) return null;
  const negative = trimmed.startsWith("-");
  const unsigned = negative ? trimmed.slice(1) : trimmed;
  const [whole = "0", fraction = ""] = unsigned.split(".");
  const padded = fraction.padEnd(3, "0");
  let cents = BigInt(whole || "0") * 100n + BigInt(padded.slice(0, 2) || "0");
  if ((padded[2] ?? "0") >= "5") cents += 1n;
  return { negative: negative && cents !== 0n, cents };
}

function formatScaledUnit(
  cents: bigint,
  unitCents: bigint,
  unitLabel: string,
): { text: string; overflow: boolean } {
  const scaled = (cents * 100n + unitCents / 2n) / unitCents;
  if (unitLabel === "万" && scaled >= 1_000_000n) {
    return { text: "", overflow: true };
  }
  const intPart = (scaled / 100n)
    .toString()
    .replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  const decPart = String(scaled % 100n).padStart(2, "0");
  const trimmedDec = decPart.replace(/0+$/, "");
  return {
    text: trimmedDec
      ? `${intPart}.${trimmedDec}${unitLabel}`
      : `${intPart}${unitLabel}`,
    overflow: false,
  };
}

/**
 * 精确十进制金额转移动端中文万/亿紧凑文本（纯 BigInt，不经过浮点，供移动端图表 Tooltip 等使用）。
 */
export function formatMobileCompactMoney(
  value: string | null | undefined,
  signed = false,
): string {
  const parsed = parseExactCents(value);
  if (!parsed) return "—";
  const { negative, cents } = parsed;
  if (cents === 0n) return "0";
  const prefix = negative ? "-" : signed ? "+" : "";
  const yiUnit = 10_000_000_000n; // 1 亿 = 10^8 * 100 分
  const wanUnit = 1_000_000n; // 1 万 = 10^4 * 100 分
  if (cents >= yiUnit) {
    return `${prefix}${formatScaledUnit(cents, yiUnit, "亿").text}`;
  }
  if (cents >= wanUnit) {
    const wan = formatScaledUnit(cents, wanUnit, "万");
    if (wan.overflow) {
      return `${prefix}${formatScaledUnit(cents, yiUnit, "亿").text}`;
    }
    return `${prefix}${wan.text}`;
  }
  return signed ? signedWholeMoney(value) : wholeMoney(value);
}

/**
 * 当金额达到 10 万（6 位整数）及以上时，提供克制的「约 XX.XX万 / 亿」辅助读数提示；低于 10 万返回空串。
 */
export function formatMobileUnitHint(
  value: string | null | undefined,
  signed = false,
): string {
  const parsed = parseExactCents(value);
  if (!parsed || parsed.cents < 10_000_000n) return "";
  return formatMobileCompactMoney(value, signed);
}

/**
 * 移动端统一有符号收益率展示：正数显式带 +，负数带 -，0.00% 不加正负号。
 */
export function signedMetricPercent(
  metric: ReturnMetric | null | undefined,
): string {
  if (!metric || metric.value === null) return "—";
  const base = returnPercent(metric.value, metric.percentage);
  if (base === "不可用") return "—";
  if (base.startsWith("-") || !/[1-9]/.test(base)) return base;
  return `+${base}`;
}

/**
 * 已是百分比数值字符串（如 "2.39"、"-5.14"、"0.00"）的移动端显式正负号格式化。
 */
export function signedRateText(rate: string | null | undefined): string {
  if (rate == null) return "—";
  const clean = rate.trim().replace(/^\+/, "").replace(/%$/, "");
  if (!clean) return "—";
  if (clean.startsWith("-")) return `${clean}%`;
  if (!/[1-9]/.test(clean)) return `${clean}%`;
  return `+${clean}%`;
}

/**
 * 移动端持仓仓位格式化（统一 1 位小数 + 微型进度条宽度）。
 */
export function formatPositionWeight(weight: string | null | undefined): {
  text: string;
  barWidth: string;
} {
  if (weight == null || weight.trim() === "") {
    return { text: "—", barWidth: "0%" };
  }
  const parsed = parseExactCents(weight);
  if (!parsed) return { text: `${weight}%`, barWidth: "0%" };
  if (parsed.cents === 0n && /[1-9]/.test(weight)) {
    return { text: "<0.1%", barWidth: "4%" };
  }
  const tenths = (parsed.cents + 5n) / 10n;
  if (tenths === 0n && /[1-9]/.test(weight)) {
    return { text: "<0.1%", barWidth: "4%" };
  }
  const whole = tenths / 10n;
  const dec = tenths % 10n;
  const text = whole >= 100n ? "100%" : `${whole}.${dec}%`;
  const numeric = Math.max(0, Math.min(100, Number(tenths) / 10));
  const barWidth = numeric <= 0 ? "0%" : `${Math.max(4, Math.round(numeric))}%`;
  return { text, barWidth };
}

export function marketBadgeClass(market: string | null | undefined): string {
  switch ((market ?? "").toUpperCase()) {
    case "SH":
      return "is-sh";
    case "SZ":
      return "is-sz";
    case "HK":
      return "is-hk";
    case "US":
      return "is-us";
    default:
      return "";
  }
}
