// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { defineComponent } from "vue";
import {
  onSessionChange,
  sessionSignal,
  siteUser,
  type SiteUser,
} from "./siteAccount";
import { request as ledgerRequest } from "./ledger";
import { request as marketRequest } from "./market";
import { taxRequest } from "./tax";
import { optionsRequest } from "./options";

vi.mock("./Ledger.vue", () => ({
  __esModule: true,
  default: defineComponent({
    template: '<div data-test="mock-ledger">账本主体</div>',
  }),
}));

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), {
    status,
    headers: { "content-type": "application/json" },
  });

const owner: SiteUser = { id: "site-owner-v1", username: "gaomanyi" };

function stubMemoryStorage() {
  const map = new Map<string, string>();
  const storage = {
    getItem: (k: string) => map.get(k) ?? null,
    setItem: (k: string, v: string) => {
      map.set(k, String(v));
    },
    removeItem: (k: string) => {
      map.delete(k);
    },
    clear: () => {
      map.clear();
    },
  };
  vi.stubGlobal("localStorage", storage);
  return storage;
}

describe("session expiry handling across API clients", () => {
  let storage: ReturnType<typeof stubMemoryStorage>;

  beforeEach(() => {
    siteUser.value = owner;
    storage = stubMemoryStorage();
  });

  afterEach(() => {
    siteUser.value = undefined;
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("expires session once on ledger 401 login_required and notifies listeners", async () => {
    const listener = vi.fn();
    const off = onSessionChange(listener);
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockImplementation(() =>
          Promise.resolve(
            json({ code: "login_required", message: "请先登录" }, 401),
          ),
        ),
    );
    try {
      await Promise.all([
        expect(ledgerRequest("/accounts")).rejects.toMatchObject({
          code: "login_required",
          status: 401,
        }),
        expect(ledgerRequest("/instruments")).rejects.toMatchObject({
          code: "login_required",
          status: 401,
        }),
      ]);
      expect(siteUser.value).toBeUndefined();
      expect(listener).toHaveBeenCalledTimes(1);
      expect(storage.getItem(sessionSignal)).toBeTruthy();
    } finally {
      off();
    }
  });

  it("does not expire session on non-login_required 401 from ledger", async () => {
    const listener = vi.fn();
    const off = onSessionChange(listener);
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          json(
            { code: "unauthorized", message: "valid bearer token required" },
            401,
          ),
        ),
    );
    try {
      await expect(ledgerRequest("/accounts")).rejects.toMatchObject({
        code: "unauthorized",
        status: 401,
      });
      expect(siteUser.value).toEqual(owner);
      expect(listener).not.toHaveBeenCalled();
    } finally {
      off();
    }
  });

  it("expires session on market 401 login_required without breaking generic 401 errors", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(
          json({ code: "login_required", message: "请先登录" }, 401),
        )
        .mockResolvedValueOnce(new Response("", { status: 401 })),
    );
    await expect(marketRequest("latest")).rejects.toThrow(
      "登录已过期，请重新登录",
    );
    expect(siteUser.value).toBeUndefined();

    siteUser.value = owner;
    await expect(marketRequest("latest")).rejects.toThrow("访问被拒绝");
    expect(siteUser.value).toEqual(owner);
  });

  it("expires session on tax 401 login_required while keeping tax admin 401 logged in", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(
          json({ code: "error", message: "管理密钥无效，无法导入或删除" }, 401),
        )
        .mockResolvedValueOnce(
          json({ code: "login_required", message: "请先登录" }, 401),
        ),
    );
    await expect(taxRequest("imports", { method: "POST" })).rejects.toThrow(
      "管理密钥无效，无法导入或删除",
    );
    expect(siteUser.value).toEqual(owner);

    await expect(taxRequest("state")).rejects.toThrow("登录已过期，请重新登录");
    expect(siteUser.value).toBeUndefined();
  });

  it("expires session on options 401 login_required", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockImplementation(() =>
          Promise.resolve(
            json({ code: "login_required", message: "请先登录" }, 401),
          ),
        ),
    );
    await expect(optionsRequest("/status")).rejects.toThrow(
      "登录已过期，请重新登录",
    );
    expect(siteUser.value).toBeUndefined();
  });
});

describe("Root session expiry transition", () => {
  let wrapper: VueWrapper | undefined;

  beforeEach(() => {
    stubMemoryStorage();
  });

  afterEach(() => {
    wrapper?.unmount();
    wrapper = undefined;
    document.body.innerHTML = "";
    window.history.replaceState({}, "", "/");
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    vi.resetModules();
  });

  async function mountRootAtLedger(
    fetchImpl: (input: RequestInfo | URL) => Promise<Response>,
  ) {
    window.history.replaceState({}, "", "/ledger");
    vi.resetModules();
    vi.stubGlobal("fetch", vi.fn(fetchImpl));
    const Root = (await import("./Root.vue")).default;
    const ledgerMod = await import("./ledger");
    wrapper = mount(Root, { attachTo: document.body });
    await vi.waitFor(() =>
      expect(wrapper!.find('[data-test="mock-ledger"]').exists()).toBe(true),
    );
    return { wrapper, ledgerRequest: ledgerMod.request };
  }

  it("switches immediately to login screen when an API call returns 401 login_required", async () => {
    const { wrapper: w, ledgerRequest: req } = await mountRootAtLedger(
      async (input) => {
        const url = String(input);
        if (url === "/api/platform/auth/me") return json(owner, 200);
        return json({ code: "login_required", message: "请先登录" }, 401);
      },
    );

    await expect(req("/accounts")).rejects.toMatchObject({
      code: "login_required",
      status: 401,
    });
    await flushPromises();

    expect(w.find('[data-test="mock-ledger"]').exists()).toBe(false);
    expect(w.find("form").exists()).toBe(true);
    expect(w.text()).toContain("登录已过期，请重新登录");
    expect(document.title).toBe("账户登录 · 观价");
  });

  it("switches to login screen on visibilitychange when session expired in background", async () => {
    let expired = false;
    const { wrapper: w } = await mountRootAtLedger(async () =>
      expired
        ? json({ code: "login_required", message: "请先登录" }, 401)
        : json(owner, 200),
    );

    expired = true;
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: "visible",
    });
    document.dispatchEvent(new Event("visibilitychange"));
    await flushPromises();

    expect(w.find('[data-test="mock-ledger"]').exists()).toBe(false);
    expect(w.find("form").exists()).toBe(true);
    expect(w.text()).toContain("登录已过期，请重新登录");
  });

  it("stays on current view when visibilitychange session check fails due to network or 503", async () => {
    let mode: "ok" | "offline" | "unavailable" = "ok";
    const { wrapper: w } = await mountRootAtLedger(async () => {
      if (mode === "offline") throw new TypeError("Failed to fetch");
      if (mode === "unavailable")
        return json(
          { code: "unavailable", message: "账户服务暂时不可用" },
          503,
        );
      return json(owner, 200);
    });

    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: "visible",
    });

    mode = "offline";
    document.dispatchEvent(new Event("visibilitychange"));
    await flushPromises();
    expect(w.find('[data-test="mock-ledger"]').exists()).toBe(true);

    mode = "unavailable";
    document.dispatchEvent(new Event("visibilitychange"));
    await flushPromises();
    expect(w.find('[data-test="mock-ledger"]').exists()).toBe(true);
  });
});
