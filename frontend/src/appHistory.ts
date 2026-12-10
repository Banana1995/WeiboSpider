// App 模式下的 Android 返回键（WebView History）栈管理。
// 每次打开抽屉或进入子层级时向 history 压入一条记录；
// 按系统返回键触发 popstate 时优先弹出栈顶处理器，退回根页后才交给系统退出 App。

interface BackEntry {
  id: number;
  onBack: () => void;
}

const stack: BackEntry[] = [];
let nextID = 1;
let installed = false;
let suppressPopCount = 0;
let pendingGoBack = 0;
let flushScheduled = false;

function handlePopState() {
  if (suppressPopCount > 0) {
    suppressPopCount--;
    return;
  }
  const top = stack.pop();
  if (top) {
    top.onBack();
  }
}

function flushGoBack() {
  flushScheduled = false;
  if (pendingGoBack <= 0) return;
  const steps = pendingGoBack;
  pendingGoBack = 0;
  suppressPopCount++;
  try {
    if (steps === 1) {
      window.history.back();
    } else {
      window.history.go(-steps);
    }
  } catch {
    suppressPopCount = Math.max(0, suppressPopCount - 1);
  }
}

function scheduleGoBack() {
  pendingGoBack++;
  if (flushScheduled) return;
  flushScheduled = true;
  queueMicrotask(flushGoBack);
}

function ensureListener() {
  if (installed || typeof window === "undefined") return;
  installed = true;
  window.addEventListener("popstate", handlePopState);
}

/**
 * 压入一个返回拦截处理器，返回释放函数（在手动关闭抽屉/主动离开时调用）。
 */
export function pushBackHandler(onBack: () => void): () => void {
  if (typeof window === "undefined") return () => {};
  ensureListener();
  const entry: BackEntry = { id: nextID++, onBack };
  stack.push(entry);
  try {
    const nextState = {
      ...(window.history.state ?? {}),
      __ledgerBack: entry.id,
    };
    if (pendingGoBack > 0) {
      // 同一微任务内先释放再压入，直接复用历史槽位，避免异步 back 与 pushState 竞争
      pendingGoBack--;
      window.history.replaceState(nextState, "");
    } else {
      window.history.pushState(nextState, "");
    }
  } catch {
    // 某些受限环境不支持 pushState 时静默降级
  }

  let released = false;
  return () => {
    if (released) return;
    released = true;
    const index = stack.findIndex((item) => item.id === entry.id);
    if (index === -1) {
      // 已经由系统返回键（popstate）弹出，无需再调用 history.back()
      return;
    }
    stack.splice(index, 1);
    scheduleGoBack();
  };
}

export function resetBackStackForTest() {
  stack.length = 0;
  suppressPopCount = 0;
  pendingGoBack = 0;
  flushScheduled = false;
}
