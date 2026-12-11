// 判断当前是否运行在 Android 安装包里。
//
// 仅两种来源命中即视为 App（不再写入 localStorage，避免普通浏览器预览一次 ?app=1 后被锁死）：
// 1. URL 显式带 ?app=1（供预览与测试，仅对当前 URL 生效）；
// 2. Capacitor 追加的 User-Agent（android.appendUserAgent = "LedgerApp/1"）。
//
// URL 带 ?app=0 可强制回退网页版。
const legacyStorageKey = "ledger.mobile-app";

export function detectAppMode(
  search = typeof window !== "undefined" ? window.location.search : "",
  userAgent = typeof navigator !== "undefined"
    ? (navigator.userAgent ?? "")
    : "",
): boolean {
  if (typeof window === "undefined") return false;
  // 清理旧版本遗留的 localStorage 标记，让此前被锁在 App 模式的普通浏览器自动恢复网页版。
  try {
    localStorage.removeItem(legacyStorageKey);
  } catch {
    /* Storage is optional. */
  }
  const params = new URLSearchParams(search);
  if (params.get("app") === "0") return false;
  if (params.get("app") === "1") return true;
  return /LedgerApp/i.test(userAgent);
}

export const appMode = detectAppMode();

if (appMode && typeof document !== "undefined") {
  document.documentElement.dataset.ledgerApp = "1";
}
