import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";

// 移动端 App 完整 E2E 回归（390×844 触控视口，连接真实隔离 Go 后端，不碰生产账本）：
// 覆盖普通手机网页、App 模式纯 3 Tab 壳层、多账户左右滑动切换与顶部账户条、
// 防手势误触（纵向滚动 / 渠道横滚 / 曲线拖拽）、横向渠道分布条与渠道详情抽屉、
// 多币种持仓、排序/筛选、极简个股详情抽屉、已清仓详情、真实多点收益曲线、
// 移动端年度对比、记录列表与筛选、个人主页（/account）与登录页（/login）、隐私遮罩及全页零横向溢出。
test.use({
  viewport: { width: 390, height: 844 },
  isMobile: true,
  hasTouch: true,
  deviceScaleFactor: 2,
});

const accountsAPI = "/api/platform/ledger/accounts";
const writeHeaders = () => ({ "Idempotency-Key": randomUUID() });

async function dispatchTouchSwipe(
  page: Page,
  selector: string,
  fromX: number,
  fromY: number,
  toX: number,
  toY: number,
  steps = 6,
) {
  await page.evaluate(
    ({ sel, x0, y0, x1, y1, n }) => {
      const el = document.querySelector(sel);
      if (!el) throw new Error(`Swipe target not found: ${sel}`);
      const makeTouch = (x: number, y: number) =>
        new Touch({
          identifier: 1,
          target: el,
          clientX: x,
          clientY: y,
          pageX: x,
          pageY: y,
        });
      const fire = (type: string, x: number, y: number, active: boolean) => {
        const touch = makeTouch(x, y);
        const event = new TouchEvent(type, {
          bubbles: true,
          cancelable: true,
          touches: active ? [touch] : [],
          targetTouches: active ? [touch] : [],
          changedTouches: [touch],
        });
        el.dispatchEvent(event);
      };
      fire("touchstart", x0, y0, true);
      for (let i = 1; i <= n; i++) {
        const t = i / n;
        fire("touchmove", x0 + (x1 - x0) * t, y0 + (y1 - y0) * t, true);
      }
      fire("touchend", x1, y1, false);
    },
    { sel: selector, x0: fromX, y0: fromY, x1: toX, y1: toY, n: steps },
  );
}

async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => ({
    doc: document.documentElement.scrollWidth,
    docClient: document.documentElement.clientWidth,
    body: document.body.scrollWidth,
    bodyClient: document.body.clientWidth,
  }));
  expect(overflow.doc).toBeLessThanOrEqual(overflow.docClient + 1);
  expect(overflow.body).toBeLessThanOrEqual(overflow.bodyClient + 1);
}

const password = randomUUID();
let cnAccountID = "";
let hkAccountID = "";
let emptyAccountID = "";

test.describe.serial("mobile ledger app end-to-end", () => {
  test.beforeAll(async ({ request }) => {
    const { link } = await (
      await request.post("http://127.0.0.1:17052/setup")
    ).json();
    const code = new URLSearchParams(link.split("#")[1]).get("setup");
    expect(
      (
        await request.post("/api/platform/auth/activate", {
          data: { username: "gaomanyi", password, code },
        })
      ).status(),
    ).toBe(200);

    const createAccount = async (
      id: string,
      name: string,
      currency: "CNY" | "HKD" | "USD",
      openingDate: string,
    ) => {
      const res = await request.post(accountsAPI, {
        headers: writeHeaders(),
        data: { id, name, currency, opening_date: openingDate },
      });
      expect(res.status(), await res.text()).toBe(201);
      return id;
    };

    cnAccountID = await createAccount(
      "acc-1-cn",
      "A股主账户",
      "CNY",
      "2024-01-02",
    );
    hkAccountID = await createAccount(
      "acc-2-hk",
      "港美股账户",
      "HKD",
      "2025-01-02",
    );
    emptyAccountID = await createAccount(
      "acc-3-empty",
      "空观察账户",
      "USD",
      "2026-01-02",
    );

    const cnBook = `${accountsAPI}/${cnAccountID}/stock-book`;
    let cnVersion = "0";
    const writeCnStock = async (
      security: {
        id: string;
        market: string;
        code: string;
        name: string;
        currency: "CNY" | "HKD" | "USD";
      },
      entry: {
        kind: "buy" | "sell";
        date: string;
        quantity: string;
        price: string;
        fee: string;
        fx: string;
        channel?: string;
      },
    ) => {
      const res = await request.post(cnBook, {
        headers: writeHeaders(),
        data: {
          action: "create",
          id: randomUUID(),
          expected_version: cnVersion,
          security,
          entry: {
            instrument_id: security.id,
            kind: entry.kind,
            date: entry.date,
            quantity: entry.quantity,
            price: entry.price,
            fee: entry.fee,
            amount: "0",
            fx: entry.fx,
            channel: entry.channel ?? "",
            note: "",
          },
        },
      });
      const payload = await res.text();
      expect(res.status(), payload).toBe(200);
      cnVersion = JSON.parse(payload).version;
    };

    const maotai = {
      id: randomUUID(),
      market: "SH",
      code: "600519",
      name: "贵州茅台",
      currency: "CNY" as const,
    };
    const wuliangye = {
      id: randomUUID(),
      market: "SZ",
      code: "000858",
      name: "五粮液",
      currency: "CNY" as const,
    };
    const tencent = {
      id: randomUUID(),
      market: "HK",
      code: "00700",
      name: "腾讯控股",
      currency: "HKD" as const,
    };
    const cmb = {
      id: randomUUID(),
      market: "SH",
      code: "600036",
      name: "招商银行",
      currency: "CNY" as const,
    };

    await writeCnStock(maotai, {
      kind: "buy",
      date: "2026-01-05",
      quantity: "100.000000",
      price: "1500.000000",
      fee: "5.00",
      fx: "1.00000000",
      channel: "华泰",
    });
    await writeCnStock(wuliangye, {
      kind: "buy",
      date: "2026-01-06",
      quantity: "200.000000",
      price: "130.000000",
      fee: "5.00",
      fx: "1.00000000",
      channel: "国金",
    });
    await writeCnStock(tencent, {
      kind: "buy",
      date: "2026-01-07",
      quantity: "100.000000",
      price: "380.000000",
      fee: "15.00",
      fx: "0.92000000",
      channel: "华泰",
    });
    await writeCnStock(cmb, {
      kind: "buy",
      date: "2025-02-10",
      quantity: "100.000000",
      price: "30.000000",
      fee: "5.00",
      fx: "1.00000000",
      channel: "华泰",
    });
    await writeCnStock(cmb, {
      kind: "sell",
      date: "2025-08-20",
      quantity: "100.000000",
      price: "36.000000",
      fee: "5.00",
      fx: "1.00000000",
      channel: "华泰",
    });

    const cashRes = await request.post(cnBook, {
      headers: writeHeaders(),
      data: {
        action: "cash",
        expected_version: cnVersion,
        cash: "20000.00",
      },
    });
    expect(cashRes.status(), await cashRes.text()).toBe(200);

    const addRecord = async (
      accountID: string,
      id: string,
      entry: Record<string, string>,
    ) => {
      const res = await request.post(`${accountsAPI}/${accountID}/records`, {
        headers: writeHeaders(),
        data: { id, entry },
      });
      expect(res.status(), await res.text()).toBe(201);
    };
    await addRecord(cnAccountID, "manual-cn-open", {
      date: "2024-01-02",
      kind: "cash_flow",
      flow: "300000.00",
      total_assets: "300000.00",
      note: "期初转入",
    });
    await addRecord(cnAccountID, "manual-cn-mid", {
      date: "2024-07-01",
      kind: "cash_flow",
      flow: "50000.00",
      total_assets: "380000.00",
      note: "年中追加",
    });
    await addRecord(cnAccountID, "manual-cn-year-end", {
      date: "2025-12-31",
      kind: "asset",
      total_assets: "460000.00",
      note: "年末盘点",
    });

    const hkBook = `${accountsAPI}/${hkAccountID}/stock-book`;
    const meituan = {
      id: randomUUID(),
      market: "HK",
      code: "03690",
      name: "美团-W",
      currency: "HKD" as const,
    };
    const hkTrade = await request.post(hkBook, {
      headers: writeHeaders(),
      data: {
        action: "create",
        id: randomUUID(),
        expected_version: "0",
        security: meituan,
        entry: {
          instrument_id: meituan.id,
          kind: "buy",
          date: "2026-01-10",
          quantity: "100.000000",
          price: "150.000000",
          fee: "10.00",
          amount: "0",
          fx: "1.00000000",
          note: "",
        },
      },
    });
    const hkPayload = await hkTrade.text();
    expect(hkTrade.status(), hkPayload).toBe(200);
    const hkVer = JSON.parse(hkPayload).version;
    expect(
      (
        await request.post(hkBook, {
          headers: writeHeaders(),
          data: { action: "cash", expected_version: hkVer, cash: "15000.00" },
        })
      ).status(),
    ).toBe(200);
    await addRecord(hkAccountID, "manual-hk-open", {
      date: "2025-01-02",
      kind: "cash_flow",
      flow: "100000.00",
      total_assets: "100000.00",
      note: "港股初始资金",
    });
  });

  async function loginPage(page: Page) {
    expect(
      (
        await page.request.post("/api/platform/auth/login", {
          data: { username: "gaomanyi", password },
        })
      ).status(),
    ).toBe(200);
  }

  test("web mobile viewport stays usable without horizontal overflow", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=0");
    await expect(page.getByText("A股主账户").first()).toBeVisible();
    await page.getByText("我的持仓").first().click();
    await expect(page.getByText("贵州茅台").first()).toBeVisible();
    await expectNoHorizontalOverflow(page);
  });

  test("app mode uses floating 4-tab glass dock, horizontal broker rail, and swipe account switching", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    // 精简壳层：隐藏网页元素，底部悬浮毛玻璃 4 Tab（持仓/收益/记录/我的），无原生 select 控件
    await expect(page.getByText("个人投资账本")).toHaveCount(0);
    await expect(page.getByText("微博管理")).toHaveCount(0);
    await expect(page.getByText("管理账户")).toHaveCount(0);
    await expect(page.getByText("账户组合")).toHaveCount(0);
    const tabbar = page.locator('[data-test="app-tabbar"]');
    await expect(tabbar.locator("button")).toHaveCount(4);
    await expect(tabbar.getByRole("button", { name: "记一笔" })).toHaveCount(0);
    await expect(page.locator("select:visible")).toHaveCount(0);

    // 首屏同时可见毛玻璃 Hero 卡、紧凑横向渠道分布条与持仓第一行
    const maotaiRow = page.getByRole("button", {
      name: "查看贵州茅台持仓详情",
    });
    await expect(maotaiRow).toBeVisible();
    const maotaiBox = await maotaiRow.boundingBox();
    expect(maotaiBox).not.toBeNull();
    expect(maotaiBox!.y).toBeLessThan(680);
    await expectNoHorizontalOverflow(page);

    await page.screenshot({
      path: "/tmp/ledger-v3-holdings.png",
      fullPage: false,
    });

    const strip = page.locator('[data-test="app-account-strip"]');
    // 在横向渠道条内部滑动不应误触账户切换
    await dispatchTouchSwipe(page, ".m-ch-rail", 280, 320, 90, 322);
    await expect(strip.getByRole("tab", { name: /A股主账户/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    // 主区域左滑切换到港美股账户 -> 空观察账户 -> 右滑切回
    await dispatchTouchSwipe(page, ".m-swipe-stage", 310, 200, 80, 204);
    await expect(
      strip.getByRole("tab", { name: /港美股账户/ }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText("美团-W").first()).toBeVisible();

    await dispatchTouchSwipe(page, ".m-swipe-stage", 310, 200, 80, 202);
    await expect(
      strip.getByRole("tab", { name: /空观察账户/ }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText("当前账户暂无股票持仓。")).toBeVisible();

    await dispatchTouchSwipe(page, ".m-swipe-stage", 80, 200, 310, 204);
    await expect(
      strip.getByRole("tab", { name: /港美股账户/ }),
    ).toHaveAttribute("aria-selected", "true");

    // 纵向滚动不误触
    await dispatchTouchSwipe(page, ".m-swipe-stage", 200, 480, 186, 220);
    await expect(
      strip.getByRole("tab", { name: /港美股账户/ }),
    ).toHaveAttribute("aria-selected", "true");

    // 顶部账户条直切回 A股主账户
    await strip.getByRole("tab", { name: /A股主账户/ }).click();
    await expect(strip.getByRole("tab", { name: /A股主账户/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  test("broker detail sheet, stock detail sheet, sorting, and closed holdings work cleanly", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");
    await expect(page.getByText("贵州茅台").first()).toBeVisible();

    // 点击渠道小卡打开渠道详情抽屉
    await page
      .locator(".m-ch-rail button")
      .filter({ hasText: "华泰" })
      .first()
      .click();
    const channelSheet = page.getByRole("dialog");
    await expect(channelSheet).toBeVisible();
    await expect(channelSheet.getByText("贵州茅台")).toBeVisible();
    await expect(channelSheet.getByText("腾讯控股")).toBeVisible();
    await page.screenshot({
      path: "/tmp/ledger-v3-channel.png",
      fullPage: false,
    });
    await channelSheet.getByRole("button", { name: "关闭弹窗" }).click();

    // 排序底部抽屉（无原生 select）：选按累计盈亏，再点一次切换升序
    await page.getByRole("button", { name: /持仓排序/ }).click();
    const sortSheet = page.getByRole("dialog");
    await expect(sortSheet.getByText("持仓排序")).toBeVisible();
    await page.screenshot({
      path: "/tmp/ledger-v3-sort.png",
      fullPage: false,
    });
    await sortSheet.getByRole("button", { name: /按累计盈亏/ }).click();
    await expect(page.locator(".m-list-head")).toContainText("累计盈亏");
    await page.getByRole("button", { name: /持仓排序/ }).click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: /按累计盈亏/ })
      .click();
    await expect(page.getByRole("button", { name: /持仓排序/ })).toContainText(
      "↑",
    );

    // 已清仓列表与详情抽屉
    await page
      .getByRole("group", { name: "持仓筛选" })
      .getByRole("button", { name: /清仓/ })
      .click();
    await expect(page.getByText("招商银行").first()).toBeVisible();
    await page.getByRole("button", { name: "查看招商银行已清仓详情" }).click();
    const closedSheet = page.getByRole("dialog");
    await expect(closedSheet).toBeVisible();
    await closedSheet.getByRole("button", { name: "关闭弹窗" }).click();

    // 切回持仓并打开贵州茅台原生个股详情抽屉，并验证下拉手势关闭抽屉
    await page
      .getByRole("group", { name: "持仓筛选" })
      .getByRole("button", { name: /^持仓/ })
      .click();
    await page.getByRole("button", { name: "查看贵州茅台持仓详情" }).click();
    const stockSheet = page.getByRole("dialog");
    await expect(stockSheet).toBeVisible();
    await expect(
      stockSheet.getByText("持仓成本", { exact: true }),
    ).toBeVisible();
    await expect(
      stockSheet.getByText("摊薄成本", { exact: true }),
    ).toBeVisible();
    await expect(stockSheet.getByRole("button", { name: /加仓/ })).toHaveCount(
      0,
    );
    await page.screenshot({
      path: "/tmp/ledger-v3-stock-detail.png",
      fullPage: false,
    });
    await dispatchTouchSwipe(
      page,
      "dialog[open] .lp-dialog-header",
      195,
      160,
      195,
      300,
    );
    await expect(page.locator("dialog[open]")).toHaveCount(0);
  });

  test("returns tab and annual comparison render natively without overflow or chart swipe conflict", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    const tabbar = page.locator('[data-test="app-tabbar"]');
    const strip = page.locator('[data-test="app-account-strip"]');
    await tabbar.getByRole("button", { name: "收益" }).click();

    await expect(page.locator(".m-returns-card")).toBeVisible();
    await expect(page.locator(".lp-chart canvas").first()).toBeVisible();
    await expect(page.locator(".m-annual-card")).toBeVisible();
    await expect(page.locator("select:visible")).toHaveCount(0);
    await expectNoHorizontalOverflow(page);

    await page.screenshot({
      path: "/tmp/ledger-v3-returns.png",
      fullPage: false,
    });

    // 拖动曲线画布不应切走账户
    await dispatchTouchSwipe(page, ".lp-chart", 280, 340, 100, 342);
    await expect(strip.getByRole("tab", { name: /A股主账户/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    // 指数对比选择器抽屉（无原生 select）
    await page.locator(".m-benchmark-trigger").first().click();
    const bmSheet = page.getByRole("dialog");
    await expect(bmSheet.getByText("选择对比指数")).toBeVisible();
    await bmSheet.getByRole("button", { name: /标普500/ }).click();
    await expect(page.locator(".m-benchmark-trigger").first()).toContainText(
      "标普500",
    );

    // 切换视角、指标和查看全部年度对比抽屉
    await page.getByRole("button", { name: "基金经理视角" }).click();
    await page.getByRole("button", { name: "累计收益" }).click();
    await page.getByRole("button", { name: "全部 ›" }).click();
    const annualSheet = page.getByRole("dialog");
    await expect(annualSheet).toBeVisible();
    await annualSheet.getByRole("button", { name: "关闭弹窗" }).click();
    await expectNoHorizontalOverflow(page);
  });

  test("records tab, native mobile profile (/account), privacy persistence, and native login (/login)", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    const tabbar = page.locator('[data-test="app-tabbar"]');
    await tabbar.getByRole("button", { name: "记录" }).click();
    const recordsSection = page.locator('[data-test="account-records"]');
    await expect(recordsSection.getByText("年末盘点")).toBeVisible();
    await expect(recordsSection.getByText("期初转入")).toBeVisible();
    await expect(
      recordsSection.getByRole("button", { name: /新增/ }),
    ).toHaveCount(0);
    await expectNoHorizontalOverflow(page);

    await page.screenshot({
      path: "/tmp/ledger-v3-records.png",
      fullPage: false,
    });

    // 筛选与清除
    await recordsSection.getByRole("button", { name: "筛选" }).click();
    const filterForm = recordsSection.locator(".m-filter-panel");
    await filterForm.locator("input.ld-input").first().fill("2025-01-01");
    await filterForm.getByRole("button", { name: "应用筛选" }).click();
    await expect(recordsSection.getByText("年末盘点")).toBeVisible();
    await expect(recordsSection.getByText("期初转入")).toHaveCount(0);
    await recordsSection
      .locator(".m-active-filter")
      .getByRole("button", { name: "清除" })
      .click();
    await expect(recordsSection.getByText("期初转入")).toBeVisible();

    // 在记录 Tab 下左滑切换账户，自动载入新账户流水
    await dispatchTouchSwipe(page, ".m-swipe-stage", 310, 320, 80, 324);
    await expect(recordsSection.getByText("港股初始资金")).toBeVisible();

    // 底部悬浮栏直接切换「我的」Tab（零页面重载）
    await tabbar.getByRole("button", { name: "我的" }).click();
    await expect(page.locator(".m-profile-view")).toBeVisible();
    await expect(
      page.getByRole("heading", { name: "我的", exact: true }),
    ).toBeVisible();
    await expectNoHorizontalOverflow(page);
    await page.screenshot({
      path: "/tmp/ledger-v3-profile.png",
      fullPage: false,
    });

    // 在「我的」Tab 开启隐私遮罩，再点选 A股主账户直达持仓并即时生效
    await page.getByRole("switch", { name: "切换隐私遮罩模式" }).click();
    await page
      .locator(".m-profile-account-row")
      .filter({ hasText: "A股主账户" })
      .click();
    await expect(page.locator(".m-hero-figure")).toContainText("••••");
    await page.getByRole("button", { name: "显示金额" }).click();
    await expect(page.locator(".m-hero-figure")).not.toContainText("••••");

    // 退出后检查毛玻璃登录页
    await tabbar.getByRole("button", { name: "我的" }).click();
    await page.getByRole("button", { name: "退出登录" }).click();
    await expect(page.locator(".m-auth-page")).toBeVisible();
    await expectNoHorizontalOverflow(page);
    await page.screenshot({
      path: "/tmp/ledger-v3-login.png",
      fullPage: false,
    });
  });
});
