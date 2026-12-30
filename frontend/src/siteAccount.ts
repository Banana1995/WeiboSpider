import { ref, shallowRef } from "vue";

export interface SiteUser {
  id: string;
  username: string;
}
export const siteUser = shallowRef<SiteUser>();
export const sessionExpired = ref(false);
export const sessionSignal = "site.session.changed";
const sessionListeners = new Set<() => void>();
export function onSessionChange(listener: () => void) {
  sessionListeners.add(listener);
  return () => sessionListeners.delete(listener);
}
export function notifySessionChange() {
  for (const listener of sessionListeners) {
    try {
      listener();
    } catch {
      /* Ignore listener errors. */
    }
  }
  try {
    const token =
      typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
        ? crypto.randomUUID()
        : `${Date.now()}-${Math.random()}`;
    localStorage.setItem(sessionSignal, token);
  } catch {
    /* Storage is optional. */
  }
}
export function isLoginRequired(status: number, body: unknown): boolean {
  return (
    status === 401 &&
    typeof body === "object" &&
    body !== null &&
    (body as { code?: unknown }).code === "login_required"
  );
}
export function expireSession(): boolean {
  if (!siteUser.value) return false;
  siteUser.value = undefined;
  sessionExpired.value = true;
  notifySessionChange();
  return true;
}
export function accountKey(key: string) {
  const id = siteUser.value?.id;
  return !id || id === "site-owner-v1" ? key : `site:${id}:${key}`;
}

export async function accountRequest(
  action: string,
  body?: object,
): Promise<SiteUser | undefined> {
  const response = await fetch(`/api/platform/auth/${action}`, {
    cache: "no-store",
    credentials: "same-origin",
    ...(body
      ? {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        }
      : {}),
  });
  if (action === "me" && response.status === 401) return undefined;
  if (response.status === 204) return undefined;
  const result = await response.json().catch(() => null);
  if (!response.ok || !result)
    throw new Error(result?.message || "账户服务暂时不可用，请重试");
  return result;
}

const destinations = new Set([
  "/",
  "/liquor",
  "/ledger",
  "/tax",
  "/options",
  "/weibo/",
  "/account",
  "/ledger-prototype",
]);
export function afterLogin(search: string) {
  const target = new URLSearchParams(search).get("next") || "/";
  const path = target.split("?")[0]!;
  return destinations.has(path) ? target : "/";
}
