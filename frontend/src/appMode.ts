// 判断当前是否运行在 Android 安装包里。
//
// 三种来源，任一命中即视为 App：
// 1. Capacitor 追加的 User-Agent（android.appendUserAgent）；
// 2. 首次进入时带的 ?app=1，登录跳转后仍能记住；
// 3. 之前已经记住的标记。
//
// 桌面浏览器访问 ?app=0 可以清掉标记，恢复正常布局。
const storageKey = "ledger.mobile-app";

function storage(action: "get" | "set" | "clear"): string | null {
  try {
    if (action === "set") {
      localStorage.setItem(storageKey, "1");
      return "1";
    }
    if (action === "clear") {
      localStorage.removeItem(storageKey);
      return null;
    }
    return localStorage.getItem(storageKey);
  } catch {
    return null;
  }
}

function detect(): boolean {
  if (typeof window === "undefined") return false;
  const params = new URLSearchParams(window.location.search);
  if (params.get("app") === "0") {
    storage("clear");
    return false;
  }
  if (params.get("app") === "1") {
    storage("set");
    return true;
  }
  if (/LedgerApp/i.test(navigator.userAgent ?? "")) return true;
  return storage("get") === "1";
}

export const appMode = detect();

if (appMode && typeof document !== "undefined") {
  document.documentElement.dataset.ledgerApp = "1";
}
