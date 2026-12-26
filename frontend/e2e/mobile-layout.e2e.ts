import { expect, test, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";

// 移动端 App 完整 E2E 回归（390×844 触控视口，连接真实隔离 Go 后端，不碰生产账本）：
// 覆盖普通手机网页、App 模式悬浮毛玻璃双岛底栏（[组合|账户] + [⇄ 切账户]）、
// 极简顶栏（身份锚点胶囊 + 右上角记录/隐私眼/头像）、下拉刷新、零横向切户误触、
// 全量切换抽屉（L0 组合直达 + 星标置顶 + 按归属/按资产/按币种 + 已归档折叠）、
// 单账户一镜到底融合视图（统一资产收益 Hero + 紧凑走势 + 折叠/自适应年度对比 + 渠道分布 + 持仓 + 页底记录入口）、
// 账户组合视图（双视图环形图 + 成员钻取 + 返回胶囊 + 合并资金抽屉）、
// 底部抽屉全体验收（点击遮罩 / 正文下拉 / Android 返回键）与系统返回键栈导航、
// 记录抽屉与筛选、头像设置与归档恢复、304/轻量报价缓存及零横向溢出。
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
      note: "年中追加资金并同步核对三渠道存量券商现金明细（198,284.61 CNY + 66,904.92 HKD 折算）",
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

  async function openSwitcherAndPickAccount(page: Page, accountId: string) {
    await page.locator('[data-test="app-switcher-btn"]').click();
    const switcher = page.locator('[data-test="mobile-account-switcher"]');
    await expect(switcher).toBeVisible();
    await switcher
      .locator(`[data-test="switcher-account-${accountId}"]`)
      .click();
    await expect(switcher).toHaveCount(0);
  }

  test("record-only accounts show the dated balance and auto-expanded annual returns without empty holdings card", async ({
    page,
  }) => {
    await page.context().addCookies(setupCookies);
    await page.goto("/ledger?app=1");
    const hero = page.locator(".m-hero-card:visible").first();
    for (const viewport of [
      { width: 360, height: 800 },
      { width: 430, height: 932 },
    ]) {
      await page.setViewportSize(viewport);
      await openSwitcherAndPickAccount(page, fundAccountID);
      await expect(hero).toContainText("账本总资产");
      await expect(hero.locator(".m-hero-figure")).toHaveText("152,000.00");
      await expect(
        hero.locator('[data-test="asset-observation"]'),
      ).toContainText("2025-12-31");
      await expect(
        hero.locator('[data-test="hero-account-profit"]'),
      ).toContainText("+32,000");
      await expect(hero.locator(".m-hero-stat-val")).toHaveText([
        "120,000",
        "0",
        "2 条",
      ]);
      // 纯快照户不展示尴尬的「暂无股票持仓」空卡，并自动展开年度对比
      await expect(page.getByText("当前账户暂无股票持仓。")).toHaveCount(0);
      await expect(page.locator(".m-annual-card")).toBeVisible();
      await expectNoHorizontalOverflow(page);

      await openSwitcherAndPickAccount(page, emptyAccountID);
      await expect(hero).toContainText("暂无总资产记录");
      await expect(hero).not.toContainText("152,000");

      await openSwitcherAndPickAccount(page, cnAccountID);
      await expect(hero).toContainText("持仓市值");
      await expect(hero).toContainText("现金余额");
      await expect(hero).toContainText("当前仓位");
      await page.reload();
    }
    await openSwitcherAndPickAccount(page, fundAccountID);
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

  test("app mode uses floating dual-island dock, unified holdings+returns flow, and rich grouped switcher sheet", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    // 精简壳层：悬浮双岛底栏（[组合|账户] + [⇄ 切账户]），无旧 5 Tab、无顶栏滚条、无圆点、无原生 select
    await expect(page.getByText("个人投资账本")).toHaveCount(0);
    await expect(page.getByText("微博管理")).toHaveCount(0);
    await expect(page.getByText("管理账户")).toHaveCount(0);
    await expect(page.locator('[data-test="app-account-strip"]')).toHaveCount(
      0,
    );
    await expect(page.locator('[data-test="app-account-dots"]')).toHaveCount(0);
    await expect(page.locator("select:visible")).toHaveCount(0);

    const dock = page.locator('[data-test="app-tabbar"]');
    await expect(dock.locator("button")).toHaveCount(3);
    await expect(
      dock.locator('[data-test="dock-scope-account"]'),
    ).toHaveAttribute("aria-selected", "true");
    await expect(dock.locator('[data-test="app-switcher-btn"]')).toContainText(
      "4",
    );

    // 极简顶栏：左侧当前账户锚点 + 右侧记录/隐私眼/头像
    const anchor = page.locator('[data-test="app-account-anchor"]');
    await expect(anchor).toContainText("A股主账户");
    await expect(anchor).toContainText("CNY");
    await expect(page.locator('[data-test="app-open-records"]')).toBeVisible();
    await expect(
      page.locator('[data-test="app-privacy-toggle"]'),
    ).toBeVisible();
    await expect(
      page.locator('[data-test="app-profile-trigger"]'),
    ).toBeVisible();

    // 统一单账户 Hero 卡：总资金、累计收益、收益率、年化 + 持仓市值/现金余额/当前仓位
    const hero = page.locator(".m-unified-hero");
    await expect(hero.locator(".m-hero-figure strong")).toHaveText(
      /^\d{1,3}(,\d{3})*$/,
    );
    await expect(
      hero.locator('[data-test="hero-account-profit"] strong'),
    ).toHaveText(/^[+-]?\d{1,3}(,\d{3})*$/);
    const statVals = hero.locator(".m-hero-stat-val");
    await expect(statVals.nth(0)).toHaveText(/^\d{1,3}(,\d{3})*$/);
    await expect(statVals.nth(1)).toHaveText("20,000");
    await expect(statVals.nth(2)).toHaveText(/^\d+\.\d%$/);
    const clippedStats = await statVals.evaluateAll(
      (nodes) =>
        nodes.filter((el) => el.scrollWidth > el.clientWidth + 1).length,
    );
    expect(clippedStats).toBe(0);

    // 同一页自然呈现紧凑收益走势卡（含区间指标、转入节点与万级单位）+ 常驻年度对比 + 券商渠道 + 3列持仓表格 + 页底记录入口
    const returnsCard = page.locator(".m-returns-embedded");
    await expect(returnsCard).toBeVisible();
    await expect(returnsCard.locator(".m-interval-kpis")).toContainText(
      "+32.59%",
    );
    await expect(returnsCard.locator(".m-interval-kpis")).toContainText(
      "+11万",
    );
    await expect(page.locator(".lp-chart canvas").first()).toBeVisible();
    // 默认收益率模式转入/转出图例为未选中（不遮挡曲线），点击可叠加、再次点击可取消
    const toggleIn = returnsCard.locator('[data-test="legend-toggle-in"]');
    await expect(toggleIn).toBeVisible();
    await expect(toggleIn).toHaveAttribute("aria-pressed", "false");
    await expect(
      returnsCard.getByText("自动估值是保存时的参考报价"),
    ).toHaveCount(0);
    // 切换至累计收益模式，先截默认无点干净图，再点击「转入」叠加红点并验证再次点击取消
    await returnsCard.getByRole("button", { name: "累计收益" }).click();
    await expect(toggleIn).toHaveAttribute("aria-pressed", "false");
    await toggleIn.click();
    await expect(toggleIn).toHaveAttribute("aria-pressed", "true");
    await page.screenshot({
      path: "/tmp/ledger-v8-profit-chart-with-in.png",
      fullPage: false,
    });
    await toggleIn.click();
    await expect(toggleIn).toHaveAttribute("aria-pressed", "false");
    await returnsCard.getByRole("button", { name: "收益率" }).click();

    // 年度收益对比常驻展开，无折叠开关，且在 360px 窄屏下标题与「全部 ›」均单行不换行；持仓外层容器零双层边框
    await expect(
      page.locator('[data-test="embedded-annual-toggle"]'),
    ).toHaveCount(0);
    await expect(page.locator(".m-annual-card")).toBeVisible();
    await expect(page.locator(".m-annual-card")).toContainText("年度收益对比");
    const holdingsWrapperStyle = await page
      .locator('[data-test="account-holdings"]')
      .evaluate((el) => {
        const s = getComputedStyle(el);
        return { bg: s.backgroundColor, border: s.borderTopWidth };
      });
    expect(holdingsWrapperStyle).toEqual({
      bg: "rgba(0, 0, 0, 0)",
      border: "0px",
    });
    await page.setViewportSize({ width: 360, height: 800 });
    await page.locator(".m-annual-card").scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v8-annual-and-channel-360.png",
      fullPage: false,
    });
    const annualHeadWrapped = await page
      .locator(
        ".m-annual-card .m-annual-head h2, .m-annual-card .m-annual-more",
      )
      .evaluateAll((nodes) =>
        nodes.some((el) => el.getBoundingClientRect().height > 30),
      );
    expect(annualHeadWrapped).toBe(false);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.locator(".m-benchmark-trigger").first().click();
    const bmSheet = page.getByRole("dialog");
    await expect(bmSheet.getByText("选择对比指数")).toBeVisible();
    await bmSheet.getByRole("button", { name: /标普500/ }).click();
    await expect(page.locator(".m-benchmark-trigger").first()).toContainText(
      "标普500",
    );
    await page.getByRole("button", { name: "全部 ›" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.goBack();
    await expect(page.locator("dialog[open]")).toHaveCount(0);

    // 3 列专业持仓表格：名称/仓位 | 现价/成本 | 市值/盈亏（含显式 +/- 盈亏率胶囊与跨币种折算条）
    const holdingsPanel = page.locator(".m-holdings-panel");
    await expect(holdingsPanel).toContainText("现价 / 成本");
    const maotaiRow = page.getByRole("button", {
      name: "查看贵州茅台持仓详情",
    });
    await expect(maotaiRow).toBeVisible();
    await expect(maotaiRow.locator(".m-holding-val")).toHaveText(
      /^\d{1,3}(,\d{3})*$/,
    );
    await expect(maotaiRow.locator(".m-price-cost")).toContainText("1,500.05");
    await expect(maotaiRow.locator(".m-holding-rate-pill")).toHaveText(
      /^[+-]\d+\.\d+%$/,
    );
    await maotaiRow.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v7-holdings-and-channels.png",
      fullPage: false,
    });
    await page.locator(".m-annual-card").scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v7-annual-card.png",
      fullPage: false,
    });
    await expect(
      page.locator('[data-test="open-records-footer"]'),
    ).toBeVisible();
    await expectNoHorizontalOverflow(page);

    // 回到顶部截取首屏融合视图，再验证顶部下拉刷新
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: "/tmp/ledger-v8-unified-account.png",
      fullPage: false,
    });

    // 下拉刷新触发提示胶囊
    await dispatchTouchSwipe(page, ".m-hero-card", 195, 160, 195, 340, 8);
    await expect(page.locator(".m-ptr-indicator")).toBeVisible();
    await expect(page.locator(".m-ptr-indicator")).toContainText("正在刷新");

    // 取消主画布左右滑动切户：在 Hero / 走势图 / 渠道条上左滑均不会意外切走账户
    await dispatchTouchSwipe(page, ".m-unified-hero", 310, 200, 80, 204);
    await dispatchTouchSwipe(page, ".lp-chart", 280, 340, 100, 342);
    await dispatchTouchSwipe(page, ".m-ch-rail", 280, 520, 90, 522);
    await expect(anchor).toContainText("A股主账户");

    // 拇指区打开全量切换抽屉：验证组合直达、按归属分组、星标置顶、按资产降序、按币种与 2 步直达切换
    await dock.locator('[data-test="app-switcher-btn"]').click();
    const switcher = page.locator('[data-test="mobile-account-switcher"]');
    await expect(switcher).toBeVisible();
    await expect(
      switcher.locator('[data-test="switcher-portfolio-pf-1-core"]'),
    ).toBeVisible();
    await expect(
      switcher.locator(`[data-test="switcher-account-${cnAccountID}"]`),
    ).toContainText("460,000");

    // 点星标置顶「港美股账户」，顶部立即出现「常用置顶」分区
    await switcher.locator(`[data-test="switcher-pin-${hkAccountID}"]`).click();
    await expect(
      switcher.locator('[data-test="switcher-section-pinned"]'),
    ).toContainText("港美股账户");

    await page.screenshot({
      path: "/tmp/ledger-v7-switcher-sheet.png",
      fullPage: false,
    });

    // 切换「按资产降序」与「按币种」
    await switcher.locator('[data-test="switcher-mode-assets"]').click();
    await expect(
      switcher.locator('[data-test="switcher-section-assets"]'),
    ).toBeVisible();
    await switcher.locator('[data-test="switcher-mode-currency"]').click();
    await expect(
      switcher.locator('[data-test="switcher-section-currency"]'),
    ).toHaveCount(3);
    await switcher.locator('[data-test="switcher-mode-group"]').click();

    // 直接选择「港美股账户」：2 步直达，顶栏和内容同步切换
    await switcher
      .locator(`[data-test="switcher-account-${hkAccountID}"]`)
      .click();
    await expect(switcher).toHaveCount(0);
    await expect(anchor).toContainText("港美股账户");
    await expect(anchor).toContainText("HKD");
    await expect(page.getByText("美团-W").first()).toBeVisible();

    // 点顶栏锚点也可拉起切换抽屉并切回「A股主账户」
    await anchor.click();
    await expect(switcher).toBeVisible();
    await switcher
      .locator(`[data-test="switcher-account-${cnAccountID}"]`)
      .click();
    await expect(anchor).toContainText("A股主账户");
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
      path: "/tmp/ledger-v7-channel.png",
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
    await page.screenshot({
      path: "/tmp/ledger-v7-closed-detail.png",
      fullPage: false,
    });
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
      path: "/tmp/ledger-v7-stock-detail.png",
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

  test("portfolios scope supports switcher selection, 3 chart modes, pie chart, member drill-down, basis sheet, and back stack", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    const dock = page.locator('[data-test="app-tabbar"]');
    const anchor = page.locator('[data-test="app-account-anchor"]');
    await dock.locator('[data-test="dock-scope-portfolios"]').click();

    await expect(anchor).toContainText("核心总组合");
    await expect(anchor).toContainText("组合");
    await expect(page.locator(".m-portfolio-hero")).toBeVisible();
    await expect(page.locator(".m-portfolio-bar")).toBeVisible();
    await expect(
      page.locator('[data-test="portfolio-contributions"]'),
    ).toBeVisible();
    await expect(page.locator("select:visible")).toHaveCount(0);
    await expectNoHorizontalOverflow(page);

    await page.screenshot({
      path: "/tmp/ledger-v7-portfolios.png",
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

    // 展开成员贡献明细
    await contrib
      .getByRole("button", { name: /查看明细/ })
      .first()
      .click();
    await expect(contrib.getByText("统计区间").first()).toBeVisible();

    // 打开合并资金记录与计算说明抽屉，并点击遮罩收起
    await page.getByRole("button", { name: /合并资金记录与计算说明/ }).click();
    const basisSheet = page.getByRole("dialog");
    await expect(basisSheet).toBeVisible();
    await expect(basisSheet.getByText("Modified Dietz")).toBeVisible();
    await page
      .locator('[data-test="sheet-scrim"]')
      .click({ position: { x: 195, y: 40 } });
    await expect(page.locator("dialog[open]")).toHaveCount(0);

    // 通过切换抽屉切换到第二个组合「港股精选组合」，再切回「核心总组合」
    await anchor.click();
    const switcher = page.locator('[data-test="mobile-account-switcher"]');
    await switcher.locator('[data-test="switcher-portfolio-pf-2-hk"]').click();
    await expect(anchor).toContainText("港股精选组合");
    await anchor.click();
    await switcher
      .locator('[data-test="switcher-portfolio-pf-1-core"]')
      .click();
    await expect(anchor).toContainText("核心总组合");

    // 钻取进入成员「A股主账户」，验证返回胶囊与两级 Android 返回键栈
    await contrib.getByRole("button", { name: "查看A股主账户" }).click();
    await expect(
      page.getByRole("button", { name: /返回「核心总组合」/ }),
    ).toBeVisible();
    await expect(
      dock.locator('[data-test="dock-scope-account"]'),
    ).toHaveAttribute("aria-selected", "true");

    // 第一次返回键：从成员账户回到「组合」视角
    await page.goBack();
    await expect(
      dock.locator('[data-test="dock-scope-portfolios"]'),
    ).toHaveAttribute("aria-selected", "true");
    await expect(anchor).toContainText("核心总组合");

    // 第二次返回键：从「组合」回到根「账户」视角（不退出页面）
    await page.goBack();
    await expect(
      dock.locator('[data-test="dock-scope-account"]'),
    ).toHaveAttribute("aria-selected", "true");
    expect(page.url()).toContain("/ledger?app=1");
  });

  test("records sheet, topbar privacy toggle, profile sheet, archive lifecycle, mixed pie, and native login", async ({
    page,
  }) => {
    await loginPage(page);
    await page.goto("/ledger?app=1");

    const dock = page.locator('[data-test="app-tabbar"]');
    const anchor = page.locator('[data-test="app-account-anchor"]');

    // 顶栏「记录」按钮打开记录抽屉，验证长备注不撑破宽度、右侧金额与筛选按钮完整可见、筛选与清除正常
    await page.locator('[data-test="app-open-records"]').click();
    const recordsSheet = page.locator('[data-test="app-records-sheet"]');
    await expect(recordsSheet).toBeVisible();
    await expect(recordsSheet.getByText("年末盘点")).toBeVisible();
    await expect(recordsSheet.getByText("期初转入")).toBeVisible();
    await expect(recordsSheet.getByText("+50,000")).toBeVisible();
    await expect(recordsSheet.getByText("460,000")).toBeVisible();
    await expect(
      recordsSheet.getByRole("button", { name: /新增/ }),
    ).toHaveCount(0);
    const recordsOverflow = await page.evaluate(() => {
      const scroll = document.querySelector("dialog[open] .m-sheet-scroll");
      const primaries = Array.from(
        document.querySelectorAll(".m-record-primary"),
      );
      const filterBtn = document.querySelector(
        '[data-test="app-records-sheet"] .m-pill-btn',
      );
      return {
        sheetScrollDiff: scroll ? scroll.scrollWidth - scroll.clientWidth : 999,
        clippedPrimaries: primaries.filter(
          (el) => el.getBoundingClientRect().right > window.innerWidth,
        ).length,
        filterOut:
          !filterBtn ||
          filterBtn.getBoundingClientRect().right > window.innerWidth,
      };
    });
    expect(recordsOverflow.sheetScrollDiff).toBeLessThanOrEqual(1);
    expect(recordsOverflow.clippedPrimaries).toBe(0);
    expect(recordsOverflow.filterOut).toBe(false);
    await expectNoHorizontalOverflow(page);

    await page.screenshot({
      path: "/tmp/ledger-v8-records-sheet.png",
      fullPage: false,
    });

    await recordsSheet.getByRole("button", { name: "筛选" }).click();
    const filterForm = recordsSheet.locator(".m-filter-panel");
    await filterForm.locator("input.ld-input").first().fill("2025-01-01");
    await filterForm.getByRole("button", { name: "应用筛选" }).click();
    await expect(recordsSheet.getByText("年末盘点")).toBeVisible();
    await expect(recordsSheet.getByText("期初转入")).toHaveCount(0);
    await recordsSheet
      .locator(".m-active-filter")
      .getByRole("button", { name: "清除" })
      .click();
    await expect(recordsSheet.getByText("期初转入")).toBeVisible();
    await page.goBack();
    await expect(page.locator("dialog[open]")).toHaveCount(0);

    // 顶栏「隐私眼」一键遮罩，验证单户 Hero、切换抽屉和组合 Hero 同步生效
    const eyeBtn = page.locator('[data-test="app-privacy-toggle"]');
    await eyeBtn.click();
    await expect(page.locator(".m-hero-figure").first()).toContainText("••••");
    await dock.locator('[data-test="app-switcher-btn"]').click();
    await expect(
      page.locator('[data-test="mobile-account-switcher"]'),
    ).toContainText("••••");
    await page
      .locator('[data-test="mobile-account-switcher"]')
      .locator('[data-test="switcher-portfolio-pf-1-core"]')
      .click();
    await expect(
      page.locator(".m-portfolio-hero .m-hero-figure"),
    ).toContainText("••••");
    await eyeBtn.click();

    // 顶栏头像打开「我的与设置」抽屉，执行归档管理
    await page.locator('[data-test="app-profile-trigger"]').click();
    const profileSheet = page.locator('[data-test="app-profile-sheet"]');
    await expect(profileSheet).toBeVisible();
    await expectNoHorizontalOverflow(page);
    await page.screenshot({
      path: "/tmp/ledger-v6-profile-sheet.png",
      fullPage: false,
    });

    await profileSheet.locator('[data-test="profile-manage-accounts"]').click();
    await profileSheet
      .locator(".m-profile-account-row")
      .filter({ hasText: "稳健定投账户" })
      .click();
    await expect(
      page.locator('[data-test="archive-confirm-sheet"]'),
    ).toContainText("核心总组合");
    await page.locator('[data-test="confirm-archive-btn"]').click();
    await expect(
      profileSheet.locator('[data-test="profile-archived-entry"]'),
    ).toContainText("1 个");
    await page.goBack();
    await expect(page.locator("dialog[open]")).toHaveCount(0);

    // 底栏活跃数变为 3，切换抽屉活跃区隐藏「稳健定投账户」，并可在底部「已归档历史账户」折叠区展开直达
    await expect(dock.locator('[data-test="app-switcher-btn"]')).toContainText(
      "3",
    );
    await dock.locator('[data-test="app-switcher-btn"]').click();
    const switcher = page.locator('[data-test="mobile-account-switcher"]');
    await expect(
      switcher.locator(`[data-test="switcher-account-${fundAccountID}"]`),
    ).toHaveCount(0);
    await switcher.locator('[data-test="switcher-archived-toggle"]').click();
    await switcher
      .locator(`[data-test="switcher-archived-${fundAccountID}"]`)
      .click();
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("已归档");
    await expect(
      page.locator(".m-hero-card:visible .m-hero-figure"),
    ).toHaveText("152,000.00");
    // 归档查看态同样可一键打开历史记录抽屉
    await page.locator('[data-test="app-open-records"]').click();
    await expect(
      page.locator('[data-test="app-records-sheet"]').getByText("定投年末市值"),
    ).toBeVisible();
    await page.goBack();
    await expect(page.locator("dialog[open]")).toHaveCount(0);
    await page.goBack();
    await expect(page.locator('[data-test="app-archived-topbar"]')).toHaveCount(
      0,
    );

    // 组合页「核心总组合」收益完全不受影响，年度收益对比位于成员贡献之前，且已归档账户默认汇总折叠并支持展开钻取返回
    await dock.locator('[data-test="dock-scope-portfolios"]').click();
    await expect(
      page.locator(".m-portfolio-hero .m-hero-figure strong"),
    ).toHaveText("612,000");
    // 验证年度收益对比已位于成员贡献上方
    const annualBeforeContrib = await page.evaluate(() => {
      const annual = document.querySelector(".m-portfolio-annual-card");
      const contrib = document.querySelector(
        '[data-test="portfolio-contributions"]',
      );
      if (!annual || !contrib) return false;
      return Boolean(
        annual.compareDocumentPosition(contrib) &
        Node.DOCUMENT_POSITION_FOLLOWING,
      );
    });
    expect(annualBeforeContrib).toBe(true);
    const pfContrib = page.locator('[data-test="portfolio-contributions"]');
    const archToggle = pfContrib.locator(
      '[data-test="contrib-archived-toggle"]',
    );
    await expect(archToggle).toBeVisible();
    await expect(archToggle).toContainText("1 个");
    await expect(archToggle).toContainText("+32,000");
    await expect(
      pfContrib.locator(".m-contrib-item").filter({ hasText: "稳健定投账户" }),
    ).toHaveCount(0);
    await archToggle.click();
    const archivedCard = pfContrib
      .locator(".m-contrib-item")
      .filter({ hasText: "稳健定投账户" });
    await expect(archivedCard).toBeVisible();
    await expect(archivedCard.locator(".m-archived-chip")).toHaveText("已归档");
    await archivedCard.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: "/tmp/ledger-v9-portfolio-archived-expanded.png",
      fullPage: false,
    });
    await archivedCard
      .getByRole("button", { name: "查看稳健定投账户" })
      .click();
    await expect(
      page.locator('[data-test="app-archived-topbar"]'),
    ).toContainText("稳健定投账户");
    await page
      .locator('[data-test="app-archived-topbar"]')
      .getByRole("button", { name: /返回组合/ })
      .click();
    await expect(
      dock.locator('[data-test="dock-scope-portfolios"]'),
    ).toHaveAttribute("aria-selected", "true");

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
    await dock.locator('[data-test="app-switcher-btn"]').click();
    await page
      .locator('[data-test="mobile-account-switcher"]')
      .locator('[data-test="switcher-portfolio-pf-3-mixed"]')
      .click();
    await expect(anchor).toContainText("复合检验组合");
    const mixedContrib = page.locator('[data-test="portfolio-contributions"]');
    const mixedPie = mixedContrib.locator(
      '[data-test="portfolio-contrib-pie"]',
    );
    await expect(mixedPie).toContainText("含 1 个资产已清零成员（含归档）");
    // 默认按资产占比排序（A股主账户 46万 在亏损副账户 3.8万 之前），已归档清仓账户折叠在底部汇总行
    const activeNames = await mixedContrib
      .locator(".m-contrib-list .m-contrib-name")
      .allTextContents();
    expect(activeNames).toEqual(["A股主账户", "亏损副账户"]);
    await mixedContrib.locator('[data-test="contrib-archived-toggle"]').click();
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

    // 经右上角头像抽屉退出登录，检查毛玻璃登录页
    await page.locator('[data-test="app-profile-trigger"]').click();
    await page
      .locator('[data-test="app-profile-sheet"]')
      .getByRole("button", { name: "退出登录" })
      .click();
    await expect(page.locator(".m-auth-page")).toBeVisible();
    await expectNoHorizontalOverflow(page);
  });

  test("mobile revalidates cached reload via 304 and lightweight quotes and preserves user selection during in-flight /accounts", async ({
    page,
  }) => {
    await loginPage(page);
    const firstVisit: { url: string; status: number }[] = [];
    page.on("response", (res) => {
      firstVisit.push({ url: res.url(), status: res.status() });
    });

    await page.goto("/ledger?app=1");
    await expect(page.getByText("贵州茅台").first()).toBeVisible();
    await expect(page.locator(".m-returns-embedded")).toBeVisible();
    await page.waitForTimeout(300);

    // 单户融合页不请求全量证券目录 /instruments；常驻展开年度收益对比因此首屏即请求 /annual-returns
    expect(firstVisit.some((r) => r.url.includes("/instruments"))).toBe(false);
    expect(
      firstVisit.some(
        (r) => r.url.includes("/annual-returns") && r.status === 200,
      ),
    ).toBe(true);
    expect(
      firstVisit.some(
        (r) =>
          r.url.includes("/accounts?limit=100&include_summary=1") &&
          r.status === 200,
      ),
    ).toBe(true);
    expect(
      firstVisit.some((r) => r.url.endsWith("/stock-book") && r.status === 200),
    ).toBe(true);
    expect(
      firstVisit.some(
        (r) =>
          r.url.includes("/analysis-basis") &&
          r.url.includes("include_changes=0") &&
          r.status === 200,
      ),
    ).toBe(true);

    // Reload: IndexedDB cache renders immediately and background revalidation
    // uses 304 for /accounts?include_summary=1, /analysis-basis, and lightweight /stock-book/quotes.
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
            r.url.includes(
              "/api/platform/ledger/accounts?limit=100&include_summary=1",
            ) && r.status === 304,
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
    await expect
      .poll(() =>
        secondVisit.some(
          (r) =>
            r.url.includes("/analysis-basis") &&
            r.url.includes("include_changes=0") &&
            r.status === 304,
        ),
      )
      .toBe(true);
    expect(secondVisit.some((r) => r.url.endsWith("/stock-book"))).toBe(false);

    // Cold-start switching via switcher while background /accounts revalidation is in flight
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
    const anchor = page.locator('[data-test="app-account-anchor"]');
    await expect(anchor).toContainText("A股主账户");
    await openSwitcherAndPickAccount(page, hkAccountID);
    await expect(anchor).toContainText("港美股账户");

    releaseAccounts();
    await page.waitForTimeout(300);
    await expect(anchor).toContainText("港美股账户");
    await expect(page.getByText("美团-W").first()).toBeVisible();
  });
});
