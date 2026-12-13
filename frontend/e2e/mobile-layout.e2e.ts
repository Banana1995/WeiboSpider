import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";

// 移动端 App 完整 E2E 回归（390×844 触控视口，连接真实隔离 Go 后端，不碰生产账本）：
// 覆盖普通手机网页、App 模式悬浮毛玻璃 5 Tab（组合/持仓/收益/记录/我的）、
// 顶部纯净全宽账户条（无眼睛/刷新按钮）、下拉刷新、多账户左右滑动切换与防误触、
// 账户组合视图（毛玻璃总览卡+占比条+三态走势+成员贡献展开+钻取持仓+返回组合胶囊+合并资金抽屉+组合左右滑动）、
// 底部抽屉全体验收（点击遮罩关闭 / 拖正文下拉关闭 / Android 返回键关闭）、
// 系统返回键栈导航（抽屉 → 组合钻取 → 非根 Tab → 持仓根页）、
// 横向渠道条、多币种持仓、排序/筛选抽屉、个股/清仓详情、收益曲线、年度对比、记录与个人中心隐私遮罩及零横向溢出。
test.use({
  viewport: { width: 390, height: 844 },
  isMobile: true,
  hasTouch: true,
  deviceScaleFactor: 2,
});

const accountsAPI = "/api/platform/ledger/accounts";
const portfoliosAPI = "/api/platform/ledger/portfolios";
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
let fundAccountID = "";
let setupCookies: Awaited<ReturnType<ReturnType<Page["context"]>["cookies"]>>;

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
    fundAccountID = await createAccount(
      "acc-4-fund",
      "稳健定投账户",
      "CNY",
      "2024-03-01",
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

    await addRecord(fundAccountID, "manual-fund-open", {
      date: "2024-03-01",
      kind: "cash_flow",
      flow: "120000.00",
      total_assets: "120000.00",
      note: "定投建仓",
    });
    await addRecord(fundAccountID, "manual-fund-year-end", {
      date: "2025-12-31",
      kind: "asset",
      total_assets: "152000.00",
      note: "定投年末市值",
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
    await addRecord(hkAccountID, "manual-hk-year-end", {
      date: "2025-12-31",
      kind: "asset",
      total_assets: "118000.00",
      note: "港股年末市值",
    });

    // 创建两个确定性的账户组合用于移动端组合视图测试（同币种不依赖外网汇率）
    const createPortfolio = async (
      id: string,
      name: string,
      currency: "CNY" | "HKD" | "USD",
      accountIDs: string[],
    ) => {
      const res = await request.post(portfoliosAPI, {
        headers: writeHeaders(),
        data: { id, name, currency, account_ids: accountIDs },
      });
      expect(res.status(), await res.text()).toBe(201);
    };
    await createPortfolio("pf-1-core", "核心总组合", "CNY", [
      cnAccountID,
      fundAccountID,
    ]);
    await createPortfolio("pf-2-hk", "港股精选组合", "HKD", [hkAccountID]);
    setupCookies = (await request.storageState()).cookies;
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

  test("web mobile viewport stays usable without horizontal overflow and defaults to web even after legacy flag", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");
    await page.evaluate(() => localStorage.setItem("ledger.mobile-app", "1"));
    await page.goto("/ledger");
    await expect(page.locator(".m-app-shell")).toHaveCount(0);
    await expect(page.getByText("个人投资账本").first()).toBeVisible();
    expect(
      await page.evaluate(() => localStorage.getItem("ledger.mobile-app")),
    ).toBeNull();
    await expect(page.getByText("A股主账户").first()).toBeVisible();
    await page.getByText("我的持仓").first().click();
    await expect(page.getByText("贵州茅台").first()).toBeVisible();
    await expectNoHorizontalOverflow(page);
  });

  test("record-only accounts show the dated balance instead of a zero stock projection after switching, reload and resume", async ({
    page,
  }) => {
    await page.context().addCookies(setupCookies);
    await page.goto("/ledger?app=1");
    const strip = page.locator('[data-test="app-account-strip"]');
    const hero = page.locator(".m-hero-card:visible").first();
    for (const viewport of [
      { width: 360, height: 800 },
      { width: 430, height: 932 },
    ]) {
      await page.setViewportSize(viewport);
      await strip.getByRole("tab", { name: /稳健定投账户/ }).click();
      await expect(hero).toContainText("账本总资产");
      await expect(hero.locator(".m-hero-figure")).toHaveText("152,000.00");
      await expect(
        hero.locator('[data-test="asset-observation"]'),
      ).toContainText("2025-12-31");
      await expect(hero.locator(".m-hero-stat-val")).toHaveText([
        "120,000",
        "0",
        "+32,000",
      ]);
      await expectNoHorizontalOverflow(page);
      await strip.getByRole("tab", { name: /空观察账户/ }).click();
      await expect(hero).toContainText("暂无总资产记录");
      await expect(hero).not.toContainText("152,000");
      await strip.getByRole("tab", { name: /A股主账户/ }).click();
      await expect(hero).toContainText("持仓市值");
      await expect(hero).toContainText("现金余额");
      await page.reload();
    }
    await strip.getByRole("tab", { name: /稳健定投账户/ }).click();
    await expect(hero).toContainText("152,000.00");
    const fetched = page.waitForResponse(
      (r) =>
        r.url().includes(`/accounts/${fundAccountID}/stock-book`) &&
        r.status() < 400,
    );
    await page.evaluate(() =>
      document.dispatchEvent(new Event("visibilitychange")),
    );
    await fetched;
    await expect(hero).toContainText("152,000.00");
  });

  test("app mode uses 5-tab glass dock, pure full-width topbar, pull-to-refresh, and swipe switching", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    // 精简壳层：悬浮毛玻璃 5 Tab（组合/持仓/收益/记录/我的），默认持仓，顶栏无眼睛/刷新按钮，无原生 select
    await expect(page.getByText("个人投资账本")).toHaveCount(0);
    await expect(page.getByText("微博管理")).toHaveCount(0);
    await expect(page.getByText("管理账户")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "隐藏金额" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "刷新行情" })).toHaveCount(0);
    const tabbar = page.locator('[data-test="app-tabbar"]');
    await expect(tabbar.locator("button")).toHaveCount(5);
    await expect(tabbar.getByRole("button", { name: "持仓" })).toHaveAttribute(
      "aria-current",
      "page",
    );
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

    // 卡片金额四舍五入为整数，账户总资金下方三列均匀分布不截断，第 3 列展示全账户累计收益
    await expect(page.locator(".m-hero-figure strong").first()).toHaveText(
      /^\d{1,3}(,\d{3})*$/,
    );
    const statVals = page.locator(".m-hero-card .m-hero-stat-val");
    await expect(statVals.nth(0)).toHaveText(/^\d{1,3}(,\d{3})*$/);
    await expect(statVals.nth(1)).toHaveText("20,000");
    await expect(
      page.locator('[data-test="hero-account-profit"] .m-hero-stat-label'),
    ).toHaveText("累计收益");
    await expect(statVals.nth(2)).toHaveText(/^[+-]?\d{1,3}(,\d{3})*$/);
    const clippedStats = await statVals.evaluateAll(
      (nodes) =>
        nodes.filter((el) => el.scrollWidth > el.clientWidth + 1).length,
    );
    expect(clippedStats).toBe(0);
    await expect(maotaiRow.locator(".m-holding-val")).toHaveText(
      /^\d{1,3}(,\d{3})*$/,
    );

    await page.screenshot({
      path: "/tmp/ledger-v4-holdings.png",
      fullPage: false,
    });

    // 下拉刷新触发提示胶囊
    await dispatchTouchSwipe(page, ".m-hero-card", 195, 160, 195, 340, 8);
    await expect(page.locator(".m-ptr-indicator")).toBeVisible();
    await expect(page.locator(".m-ptr-indicator")).toContainText("正在刷新");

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

    // 账户边界继续滑动切换底部 Tab：持仓(首账户)右滑 -> 组合(末组合) -> 左滑回持仓(首账户)
    await dispatchTouchSwipe(page, ".m-swipe-stage", 80, 200, 310, 204);
    await expect(tabbar.getByRole("button", { name: "组合" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(
      page
        .locator('[data-test="app-portfolio-strip"]')
        .getByRole("tab", { name: /港股精选组合/ }),
    ).toHaveAttribute("aria-selected", "true");

    await dispatchTouchSwipe(
      page,
      ".m-portfolios-screen .m-swipe-stage",
      310,
      200,
      80,
      204,
    );
    await expect(tabbar.getByRole("button", { name: "持仓" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(strip.getByRole("tab", { name: /A股主账户/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    // 切到末账户「稳健定投账户」后继续左滑 -> 收益(首账户) -> 右滑回持仓(末账户)
    await strip.getByRole("tab", { name: /稳健定投账户/ }).click();
    await expect(
      strip.getByRole("tab", { name: /稳健定投账户/ }),
    ).toHaveAttribute("aria-selected", "true");
    await dispatchTouchSwipe(page, ".m-swipe-stage", 310, 200, 80, 204);
    await expect(tabbar.getByRole("button", { name: "收益" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(strip.getByRole("tab", { name: /A股主账户/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await dispatchTouchSwipe(page, ".m-swipe-stage", 80, 200, 310, 204);
    await expect(tabbar.getByRole("button", { name: "持仓" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(
      strip.getByRole("tab", { name: /稳健定投账户/ }),
    ).toHaveAttribute("aria-selected", "true");

    // 记录(末账户)继续左滑 -> 我的 -> 右滑回记录(末账户)
    await tabbar.getByRole("button", { name: "记录" }).click();
    await expect(
      strip.getByRole("tab", { name: /稳健定投账户/ }),
    ).toHaveAttribute("aria-selected", "true");
    await dispatchTouchSwipe(page, ".m-swipe-stage", 310, 200, 80, 204);
    await expect(tabbar.getByRole("button", { name: "我的" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(page.locator(".m-profile-view")).toBeVisible();
    await dispatchTouchSwipe(page, ".m-swipe-stage", 80, 260, 310, 264);
    await expect(tabbar.getByRole("button", { name: "记录" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(
      strip.getByRole("tab", { name: /稳健定投账户/ }),
    ).toHaveAttribute("aria-selected", "true");
  });

  test("bottom sheets dismiss via scrim tap, body swipe-down, and Android back button", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");
    await expect(page.getByText("贵州茅台").first()).toBeVisible();

    // 1. 渠道详情抽屉：点击外部遮罩（scrim）直接收起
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
      path: "/tmp/ledger-v4-channel.png",
      fullPage: false,
    });
    await page
      .locator('[data-test="sheet-scrim"]')
      .click({ position: { x: 195, y: 40 } });
    await expect(page.locator("dialog[open]")).toHaveCount(0);

    // 2. 排序抽屉（无原生 select）
    await page.getByRole("button", { name: /持仓排序/ }).click();
    const sortSheet = page.getByRole("dialog");
    await expect(sortSheet.getByText("持仓排序")).toBeVisible();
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

    // 3. 已清仓详情抽屉：按系统返回键（history.back）收起，不退出页面
    await page
      .getByRole("group", { name: "持仓筛选" })
      .getByRole("button", { name: /清仓/ })
      .click();
    await expect(page.getByText("招商银行").first()).toBeVisible();
    await page.getByRole("button", { name: "查看招商银行已清仓详情" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.goBack();
    await expect(page.locator("dialog[open]")).toHaveCount(0);
    expect(page.url()).toContain("/ledger?app=1");

    // 4. 个股持仓详情抽屉：在正文区域（而非仅标题栏）直接下拉收起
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
    await expect(stockSheet.getByRole("button", { name: /加仓/ })).toHaveCount(
      0,
    );
    await page.screenshot({
      path: "/tmp/ledger-v4-stock-detail.png",
      fullPage: false,
    });
    await dispatchTouchSwipe(
      page,
      "dialog[open] .m-sheet-scroll",
      195,
      360,
      195,
      540,
      8,
    );
    await expect(page.locator("dialog[open]")).toHaveCount(0);
  });

  test("portfolios tab supports swipe switching, 3 chart modes, member drill-down, basis sheet, and back stack", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    const tabbar = page.locator('[data-test="app-tabbar"]');
    await tabbar.getByRole("button", { name: "组合" }).click();

    const pfStrip = page.locator('[data-test="app-portfolio-strip"]');
    await expect(pfStrip).toBeVisible();
    await expect(
      pfStrip.getByRole("tab", { name: /核心总组合/ }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(page.locator(".m-portfolio-hero")).toBeVisible();
    await expect(page.locator(".m-portfolio-bar")).toBeVisible();
    await expect(
      page.locator('[data-test="portfolio-contributions"]'),
    ).toBeVisible();
    await expect(page.locator("select:visible")).toHaveCount(0);
    await expectNoHorizontalOverflow(page);

    await page.screenshot({
      path: "/tmp/ledger-v4-portfolios.png",
      fullPage: false,
    });

    // 切换三种组合走势曲线（收益率 / 累计收益 / 资产）
    const chartCard = page.locator(".m-portfolio-chart-card");
    await chartCard.getByRole("button", { name: "累计收益" }).click();
    await expect(chartCard.getByText("转入")).toBeVisible();
    await chartCard.getByRole("button", { name: "资产" }).click();
    await expect(chartCard.getByText("成员未更新期间")).toBeVisible();
    await chartCard.getByRole("button", { name: "收益率" }).click();

    // 展开成员贡献双视图环形图（资产占比 / 收益贡献）与点击联动高亮
    const contrib = page.locator('[data-test="portfolio-contributions"]');
    const pie = contrib.locator('[data-test="portfolio-contrib-pie"]');
    await expect(pie).toBeVisible();
    await expect(pie.locator(".m-pie-center-name")).toHaveText("组合总资产");
    await expect(pie.locator(".m-pie-center-val")).toHaveText("612,000");
    await contrib.getByRole("button", { name: "收益贡献" }).click();
    await expect(pie.locator(".m-pie-center-name")).toHaveText("区间净收益");
    await expect(pie.locator(".m-pie-center-val")).toHaveText("+142,000");
    await contrib.locator(".m-contrib-tap").first().click();
    await expect(pie.locator(".m-pie-center-name")).toHaveText("A股主账户");
    await expect(pie.locator(".m-pie-center-sub")).toContainText("盈利贡献");
    await pie.locator(".m-pie-center").click();
    await expect(pie.locator(".m-pie-center-name")).toHaveText("区间净收益");
    await contrib.getByRole("button", { name: "资产占比" }).click();

    // 展开成员贡献明细并截屏检查成员卡片、年度对比与底部入口
    await contrib
      .getByRole("button", { name: /查看明细/ })
      .first()
      .click();
    await expect(contrib.getByText("统计区间").first()).toBeVisible();
    await contrib.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v4-portfolios-members.png",
      fullPage: false,
    });

    // 打开合并资金记录与计算说明抽屉，并点击遮罩收起
    await page.getByRole("button", { name: /合并资金记录与计算说明/ }).click();
    const basisSheet = page.getByRole("dialog");
    await expect(basisSheet).toBeVisible();
    await expect(basisSheet.getByText("Modified Dietz")).toBeVisible();
    await page.screenshot({
      path: "/tmp/ledger-v4-portfolio-basis.png",
      fullPage: false,
    });
    await page
      .locator('[data-test="sheet-scrim"]')
      .click({ position: { x: 195, y: 40 } });
    await expect(page.locator("dialog[open]")).toHaveCount(0);

    // 左滑切换到第二个组合「港股精选组合」，再右滑切回
    await dispatchTouchSwipe(
      page,
      ".m-portfolios-screen .m-swipe-stage",
      310,
      200,
      80,
      202,
    );
    await expect(
      pfStrip.getByRole("tab", { name: /港股精选组合/ }),
    ).toHaveAttribute("aria-selected", "true");
    await dispatchTouchSwipe(
      page,
      ".m-portfolios-screen .m-swipe-stage",
      80,
      200,
      310,
      202,
    );
    await expect(
      pfStrip.getByRole("tab", { name: /核心总组合/ }),
    ).toHaveAttribute("aria-selected", "true");

    // 钻取进入成员「A股主账户」持仓，验证返回胶囊与两级 Android 返回键栈
    await contrib.getByRole("button", { name: "查看A股主账户" }).click();
    await expect(
      page.getByRole("button", { name: /返回「核心总组合」/ }),
    ).toBeVisible();
    await expect(tabbar.getByRole("button", { name: "持仓" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: "/tmp/ledger-v4-drilldown.png",
      fullPage: false,
    });

    // 第一次返回键：从成员持仓回到「组合」Tab
    await page.goBack();
    await expect(tabbar.getByRole("button", { name: "组合" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(pfStrip).toBeVisible();

    // 第二次返回键：从「组合」Tab 回到根「持仓」Tab（不退出页面）
    await page.goBack();
    await expect(tabbar.getByRole("button", { name: "持仓" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(page.url()).toContain("/ledger?app=1");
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
      path: "/tmp/ledger-v4-returns.png",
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
    await expect(page.getByRole("dialog")).toBeVisible();
    // 按返回键先关闭年度抽屉，再按一次返回键回到持仓 Tab
    await page.goBack();
    await expect(page.locator("dialog[open]")).toHaveCount(0);
    await page.goBack();
    await expect(tabbar.getByRole("button", { name: "持仓" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expectNoHorizontalOverflow(page);
  });

  test("records tab, profile tab, privacy persistence across holdings & portfolios, and native login", async ({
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
      path: "/tmp/ledger-v4-records.png",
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
      path: "/tmp/ledger-v4-profile.png",
      fullPage: false,
    });

    // 在「我的」Tab 开启隐私遮罩，验证持仓与组合同步生效，再回到「我的」关闭
    await page.getByRole("switch", { name: "切换隐私遮罩模式" }).click();
    await page
      .locator(".m-profile-account-row")
      .filter({ hasText: "A股主账户" })
      .click();
    await expect(page.locator(".m-hero-figure").first()).toContainText("••••");
    await tabbar.getByRole("button", { name: "组合" }).click();
    await expect(
      page.locator(".m-portfolio-hero .m-hero-figure"),
    ).toContainText("••••");
    await tabbar.getByRole("button", { name: "我的" }).click();
    await page.getByRole("switch", { name: "切换隐私遮罩模式" }).click();

    // 账户归档全链路：在「我的」归档「稳健定投账户」，验证首页隐藏、组合收益不变且带「已归档」展示、可查看历史与恢复
    await page.locator('[data-test="profile-manage-accounts"]').click();
    await page
      .locator(".m-profile-account-row")
      .filter({ hasText: "稳健定投账户" })
      .click();
    await expect(
      page.locator('[data-test="archive-confirm-sheet"]'),
    ).toContainText("核心总组合");
    await page.locator('[data-test="confirm-archive-btn"]').click();
    await expect(
      page.locator('[data-test="profile-archived-entry"]'),
    ).toContainText("1 个");

    // 首页顶栏已隐藏「稳健定投账户」
    await tabbar.getByRole("button", { name: "持仓" }).click();
    const activeStrip = page.locator('[data-test="app-account-strip"]');
    await expect(
      activeStrip.getByRole("tab", { name: /稳健定投账户/ }),
    ).toHaveCount(0);

    // 组合页「核心总组合」收益完全不受影响，且成员贡献保留展示「已归档」并可切至收益贡献环形图
    await tabbar.getByRole("button", { name: "组合" }).click();
    await expect(
      page.locator(".m-portfolio-hero .m-hero-figure strong"),
    ).toHaveText("612,000");
    const pfContrib = page.locator('[data-test="portfolio-contributions"]');
    const archivedCard = pfContrib
      .locator(".m-contrib-item")
      .filter({ hasText: "稳健定投账户" });
    await expect(archivedCard).toBeVisible();
    await expect(archivedCard.locator(".m-archived-chip")).toHaveText("已归档");
    await pfContrib.getByRole("button", { name: "收益贡献" }).click();
    await pfContrib.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v5-portfolio-pie-archived.png",
      fullPage: false,
    });

    // 从组合页钻取查看已归档成员历史，再返回组合
    await archivedCard
      .getByRole("button", { name: "查看稳健定投账户" })
      .click();
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("已归档");
    await page
      .locator('[data-test="app-archived-topbar"]')
      .getByRole("button", { name: /返回组合/ })
      .click();
    await expect(tabbar.getByRole("button", { name: "组合" })).toHaveAttribute(
      "aria-current",
      "page",
    );

    // 从「我的 → 已归档账户」进入归档查看态，验证持仓/收益/记录跨页签保持归档顶栏且 Android 返回键回到「我的」
    await tabbar.getByRole("button", { name: "我的" }).click();
    await page.locator('[data-test="profile-archived-entry"]').click();
    const archivedSheet = page.locator('[data-test="archived-accounts-sheet"]');
    await expect(archivedSheet).toContainText("稳健定投账户");
    await expect(archivedSheet).toContainText("核心总组合");
    await page.screenshot({
      path: "/tmp/ledger-v5-archived-sheet.png",
      fullPage: false,
    });
    await archivedSheet
      .getByRole("button", { name: "查看已归档账户稳健定投账户" })
      .click();
    await expect(
      page.locator(".m-hero-card:visible .m-hero-figure"),
    ).toHaveText("152,000.00");
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await tabbar.getByRole("button", { name: "收益" }).click();
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await expect(page.locator(".m-returns-sub")).toContainText("+32,000");
    await tabbar.getByRole("button", { name: "记录" }).click();
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await expect(recordsSection.getByText("定投年末市值")).toBeVisible();
    await tabbar.getByRole("button", { name: "持仓" }).click();
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await page.goBack();
    await expect(tabbar.getByRole("button", { name: "我的" })).toHaveAttribute(
      "aria-current",
      "page",
    );

    // 验证网页端（!appMode）同步隐藏已归档账户、展示双视图环形图、支持查看已归档并恢复
    await page.goto("/ledger");
    await expect(
      page
        .locator(".lp-account-tabs")
        .getByRole("tab", { name: "稳健定投账户" }),
    ).toHaveCount(0);
    await page.getByRole("button", { name: "账户组合", exact: true }).click();
    await page.getByRole("button", { name: "账户贡献" }).click();
    const webContrib = page.locator('[data-test="portfolio-contributions"]');
    await expect(
      webContrib.locator('[data-test="portfolio-contrib-pie"]'),
    ).toBeVisible();
    await webContrib.getByRole("button", { name: "收益贡献" }).click();
    await expect(webContrib.locator(".lp-archived-badge")).toHaveText("已归档");
    await page.getByRole("button", { name: "管理账户" }).click();
    const mgrDialog = page.getByRole("dialog", { name: "管理账户" });
    await mgrDialog
      .getByRole("button", { name: /查看稳健定投账户账户资料/ })
      .click();
    await mgrDialog.getByRole("button", { name: "查看账户数据" }).click();
    await expect(page.locator(".lp-archived-banner")).toContainText(
      "稳健定投账户",
    );
    await page
      .locator(".lp-archived-banner")
      .getByRole("button", { name: "恢复到首页" })
      .click();
    await expect(page.locator(".lp-archived-banner")).toHaveCount(0);
    await expect(
      page
        .locator(".lp-account-tabs")
        .getByRole("tab", { name: "稳健定投账户" }),
    ).toBeVisible();

    // 验证复合边界场景：同一组合内同时含「活跃盈利 + 清零已归档盈利 + 亏损成员」
    const clearedID = "acc-5-cleared";
    const lossID = "acc-6-loss";
    const postWrite = async (url: string, data: unknown, method = "POST") => {
      const fn = method === "PATCH" ? page.request.patch : page.request.post;
      const res = await fn.call(page.request, url, {
        headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": randomUUID(),
        },
        data,
      });
      expect(res.status(), await res.text()).toBeLessThan(300);
    };
    await postWrite(accountsAPI, {
      id: clearedID,
      name: "历史清仓账户",
      currency: "CNY",
      opening_date: "2024-01-02",
    });
    await postWrite(`${accountsAPI}/${clearedID}/records`, {
      id: "manual-cleared-open",
      entry: {
        date: "2024-01-02",
        kind: "cash_flow",
        flow: "100000.00",
        total_assets: "100000.00",
        note: "期初转入",
      },
      reason: "e2e seed",
    });
    await postWrite(`${accountsAPI}/${clearedID}/records`, {
      id: "manual-cleared-out",
      entry: {
        date: "2025-06-30",
        kind: "cash_flow",
        flow: "-145000.00",
        total_assets: "0.00",
        note: "全部清仓转出",
      },
      reason: "e2e seed",
    });
    await postWrite(
      `${accountsAPI}/${clearedID}`,
      { archived: true, expected_version: "1" },
      "PATCH",
    );
    await postWrite(accountsAPI, {
      id: lossID,
      name: "亏损副账户",
      currency: "CNY",
      opening_date: "2024-01-02",
    });
    await postWrite(`${accountsAPI}/${lossID}/records`, {
      id: "manual-loss-open",
      entry: {
        date: "2024-01-02",
        kind: "cash_flow",
        flow: "50000.00",
        total_assets: "50000.00",
        note: "期初转入",
      },
      reason: "e2e seed",
    });
    await postWrite(`${accountsAPI}/${lossID}/records`, {
      id: "manual-loss-end",
      entry: {
        date: "2025-12-31",
        kind: "asset",
        total_assets: "38000.00",
        note: "年末市值",
      },
      reason: "e2e seed",
    });
    await postWrite(portfoliosAPI, {
      id: "pf-3-mixed",
      name: "复合检验组合",
      currency: "CNY",
      account_ids: [cnAccountID, clearedID, lossID],
    });

    await page.goto("/ledger?app=1");
    await tabbar.getByRole("button", { name: "组合" }).click();
    await page
      .locator('[data-test="app-portfolio-strip"]')
      .getByRole("tab", { name: "复合检验组合" })
      .click();
    const mixedContrib = page.locator('[data-test="portfolio-contributions"]');
    const mixedPie = mixedContrib.locator(
      '[data-test="portfolio-contrib-pie"]',
    );
    await expect(mixedPie).toContainText("含 1 个资产已清零成员（含归档）");
    // 点击资产已清零的归档成员卡片，环形中心应准确显示该成员而不是停留在总资产
    await mixedContrib
      .locator(".m-contrib-item")
      .filter({ hasText: "历史清仓账户" })
      .locator(".m-contrib-tap")
      .click();
    await expect(mixedPie.locator(".m-pie-center-name")).toHaveText(
      "历史清仓账户",
    );
    await expect(mixedPie.locator(".m-pie-center-arch")).toHaveText("已归档");
    await expect(mixedPie.locator(".m-pie-center-val")).toHaveText("0");
    await expect(mixedPie.locator(".m-pie-center-sub")).toContainText(
      "资产已清零",
    );
    // 经快捷链接切至「收益贡献」：历史清仓归档户成为盈利扇区，亏损副账户单列负贡献并支持点击联动
    await mixedPie
      .getByRole("button", { name: /切至「收益贡献」看历史盈利/ })
      .click();
    await expect(mixedPie.locator(".m-pie-center-name")).toHaveText(
      "盈利成员合计",
    );
    await expect(mixedPie.locator(".m-pie-center-val")).toHaveText("+155,000");
    const negBox = mixedPie.locator('[data-test="portfolio-pie-negatives"]');
    await expect(negBox).toContainText("亏损副账户");
    await expect(negBox).toContainText("-12,000");
    await negBox.getByRole("button", { name: /亏损副账户/ }).click();
    await expect(mixedPie.locator(".m-pie-center-name")).toHaveText(
      "亏损副账户",
    );
    await expect(mixedPie.locator(".m-pie-center-val")).toHaveText("-12,000");
    await expect(mixedPie.locator(".m-pie-center-sub")).toHaveText(
      "区间负贡献",
    );
    await mixedPie.locator(".m-pie-center").click();
    await expect(mixedPie.locator(".m-pie-center-name")).toHaveText(
      "盈利成员合计",
    );
    await mixedContrib.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v5-pie-mixed-archived.png",
      fullPage: false,
    });

    await tabbar.getByRole("button", { name: "我的" }).click();

    // 退出后检查毛玻璃登录页
    await page.getByRole("button", { name: "退出登录" }).click();
    await expect(page.locator(".m-auth-page")).toBeVisible();
    await expectNoHorizontalOverflow(page);
    await page.screenshot({
      path: "/tmp/ledger-v4-login.png",
      fullPage: false,
    });
  });

  test("mobile defers returns/charts on holdings landing and revalidates cached reload via 304 and lightweight quotes", async ({
    page,
  }) => {
    await loginPage(page);
    const firstVisit: { url: string; status: number }[] = [];
    page.on("response", (res) => {
      firstVisit.push({ url: res.url(), status: res.status() });
    });

    await page.goto("/ledger?app=1");
    await expect(page.getByText("贵州茅台").first()).toBeVisible();
    // Wait briefly for any eager requests to settle (must NOT fire returns/instruments).
    await page.waitForTimeout(300);

    expect(firstVisit.some((r) => r.url.includes("/analysis-basis"))).toBe(
      false,
    );
    expect(firstVisit.some((r) => r.url.includes("/annual-returns"))).toBe(
      false,
    );
    expect(firstVisit.some((r) => r.url.includes("/instruments"))).toBe(false);
    expect(
      firstVisit.some((r) => r.url.includes("installCanvasRenderer")),
    ).toBe(false);
    expect(
      firstVisit.some((r) => r.url.endsWith("/stock-book") && r.status === 200),
    ).toBe(true);

    // Reload: IndexedDB cache renders immediately and background revalidation
    // uses 304 for /accounts and lightweight /stock-book/quotes instead of full /stock-book.
    const secondVisit: { url: string; status: number }[] = [];
    const onSecond = (res: { url(): string; status(): number }) => {
      secondVisit.push({ url: res.url(), status: res.status() });
    };
    page.on("response", onSecond);
    await page.reload();
    await expect(page.getByText("贵州茅台").first()).toBeVisible();
    await expect
      .poll(() =>
        secondVisit.some(
          (r) =>
            r.url.includes("/api/platform/ledger/accounts?limit=100") &&
            r.status === 304,
        ),
      )
      .toBe(true);
    await expect
      .poll(() =>
        secondVisit.some(
          (r) =>
            r.url.includes("/stock-book/quotes") &&
            (r.status === 200 || r.status === 304),
        ),
      )
      .toBe(true);
    expect(secondVisit.some((r) => r.url.endsWith("/stock-book"))).toBe(false);

    // Opening returns tab lazily requests analysis-basis with include_changes=0.
    await page
      .locator('[data-test="app-tabbar"]')
      .getByRole("button", { name: "收益" })
      .click();
    await expect(page.locator(".m-returns-card")).toBeVisible();
    await expect
      .poll(() =>
        secondVisit.some(
          (r) =>
            r.url.includes("/analysis-basis") &&
            r.url.includes("include_changes=0") &&
            r.status === 200,
        ),
      )
      .toBe(true);

    // Third reload + switching to returns hits 304 Not Modified on analysis-basis.
    const thirdVisit: { url: string; status: number }[] = [];
    page.off("response", onSecond);
    page.on("response", (res) => {
      thirdVisit.push({ url: res.url(), status: res.status() });
    });
    await page.reload();
    await expect(page.getByText("贵州茅台").first()).toBeVisible();
    await page
      .locator('[data-test="app-tabbar"]')
      .getByRole("button", { name: "收益" })
      .click();
    await expect(page.locator(".m-returns-card")).toBeVisible();
    await expect
      .poll(() =>
        thirdVisit.some(
          (r) =>
            r.url.includes("/analysis-basis") &&
            r.url.includes("include_changes=0") &&
            r.status === 304,
        ),
      )
      .toBe(true);
    await expect
      .poll(() =>
        thirdVisit.some(
          (r) => r.url.includes("/stock-book/quotes") && r.status === 304,
        ),
      )
      .toBe(true);

    // Cold-start swipe while background /accounts revalidation is still in flight
    // must keep the user-selected account instead of snapping back to account #1.
    let releaseAccounts!: () => void;
    const accountsHeld = new Promise<void>((resolve) => {
      releaseAccounts = resolve;
    });
    let intercepted = false;
    await page.route("**/api/platform/ledger/accounts*", async (route) => {
      if (!intercepted) {
        intercepted = true;
        await accountsHeld;
      }
      await route.continue();
    });

    await page.reload();
    const strip = page.locator('[data-test="app-account-strip"]');
    await expect(strip.getByRole("tab", { name: /A股主账户/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await dispatchTouchSwipe(page, ".m-swipe-stage", 310, 200, 80, 204);
    await expect(
      strip.getByRole("tab", { name: /港美股账户/ }),
    ).toHaveAttribute("aria-selected", "true");

    releaseAccounts();
    await page.waitForTimeout(300);
    await expect(
      strip.getByRole("tab", { name: /港美股账户/ }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText("美团-W").first()).toBeVisible();
  });
});
