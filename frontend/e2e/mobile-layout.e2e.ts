import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";

// 手机宽度下的账本回归：验证持仓、记录和「记一笔」在 390px 视口内
// 不横向溢出、关键信息可见。数据来自隔离后端，不会碰生产账本。
test.use({
  viewport: { width: 390, height: 844 },
  isMobile: true,
  hasTouch: true,
  deviceScaleFactor: 2,
});

const accounts = "/api/platform/ledger/accounts";
const write = () => ({ "Idempotency-Key": randomUUID() });

test("ledger stays usable at phone width", async ({ page, request }) => {
  const { link } = await (
    await request.post("http://127.0.0.1:17052/setup")
  ).json();
  const code = new URLSearchParams(link.split("#")[1]).get("setup");
  expect(
    (
      await page.request.post("/api/platform/auth/activate", {
        data: { username: "gaomanyi", password: randomUUID(), code },
      })
    ).status(),
  ).toBe(200);

  const accountID = randomUUID();
  expect(
    (
      await page.request.post(accounts, {
        headers: write(),
        data: {
          id: accountID,
          name: "测试证券账户",
          currency: "CNY",
          opening_date: "2024-01-02",
        },
      })
    ).status(),
  ).toBe(201);

  const book = `${accounts}/${accountID}/stock-book`;
  let version = "0";
  const addStock = async (
    market: string,
    code: string,
    name: string,
    quantity: string,
    price: string,
  ) => {
    const instrument = {
      id: randomUUID(),
      market,
      code,
      name,
      currency: "CNY",
    };
    const body = {
      action: "create",
      id: randomUUID(),
      expected_version: version,
      security: instrument,
      entry: {
        instrument_id: instrument.id,
        kind: "buy",
        date: "2026-01-05",
        quantity,
        price,
        fee: "5.00",
        amount: "0",
        fx: "1.00000000",
        note: "",
      },
    };
    const response = await page.request.post(book, {
      headers: write(),
      data: body,
    });
    const status = response.status();
    const payload = await response.text();
    if (status !== 200)
      console.log("stock write failed", status, payload, JSON.stringify(body));
    expect(status, payload).toBe(200);
    version = JSON.parse(payload).version;
  };
  await addStock("SH", "600519", "贵州茅台", "100.000000", "1500.000000");
  await addStock("SZ", "000858", "五粮液", "200.000000", "130.000000");

  expect(
    (
      await page.request.post(book, {
        headers: write(),
        data: { action: "cash", expected_version: version, cash: "20000.00" },
      })
    ).status(),
  ).toBe(200);

  expect(
    (
      await page.request.post(`${accounts}/${accountID}/records`, {
        headers: write(),
        data: {
          id: "manual-opening",
          entry: {
            date: "2024-01-02",
            kind: "cash_flow",
            flow: "300000.00",
            total_assets: "300000.00",
            note: "期初",
          },
        },
      })
    ).status(),
  ).toBe(201);

  await page.goto("/ledger");
  await expect(page.getByText("测试证券账户").first()).toBeVisible();
  await page.screenshot({
    path: "/tmp/ledger-mobile-full.png",
    fullPage: true,
  });
  await page.getByLabel("账户持仓").first().scrollIntoViewIfNeeded();
  await page.screenshot({
    path: "/tmp/ledger-mobile-holdings.png",
    fullPage: false,
  });
  await page.getByText("我的持仓").first().click();
  await page.waitForTimeout(600);
  await page.screenshot({
    path: "/tmp/ledger-mobile-positions.png",
    fullPage: false,
  });
  await expect(page.getByText("贵州茅台").first()).toBeVisible();

  const overflow = await page.evaluate(() => ({
    doc: document.documentElement.scrollWidth,
    docClient: document.documentElement.clientWidth,
    body: document.body.scrollWidth,
    bodyClient: document.body.clientWidth,
  }));
  console.log("overflow", JSON.stringify(overflow));
  expect(overflow.doc).toBeLessThanOrEqual(overflow.docClient + 1);
  expect(overflow.body).toBeLessThanOrEqual(overflow.bodyClient + 1);

  await page.screenshot({
    path: "../frontend/test-results/mobile-ledger-overview.png",
    fullPage: false,
  });

  const record = page.getByRole("button", { name: /记一笔/ });
  await record.scrollIntoViewIfNeeded();
  await record.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  const dialogBox = await dialog.boundingBox();
  console.log("dialog", JSON.stringify(dialogBox));
  expect(dialogBox?.x ?? 0).toBeGreaterThanOrEqual(0);
  expect((dialogBox?.x ?? 0) + (dialogBox?.width ?? 0)).toBeLessThanOrEqual(
    391,
  );

  await page.screenshot({
    path: "../frontend/test-results/mobile-ledger-record.png",
    fullPage: false,
  });

  // 安装包模式：只保留账本本身，持仓默认展开，且排在收益曲线之前。
  await page.goto("/ledger?app=1");
  await expect(page.getByText("个人投资账本")).toHaveCount(0);
  await expect(page.getByText("微博管理")).toHaveCount(0);
  await expect(page.getByText("管理账户")).toHaveCount(0);
  await expect(page.getByText("账户组合")).toHaveCount(0);
  await expect(page.getByText("贵州茅台").first()).toBeVisible();

  const holdingsBox = await page.locator(".lp-holdings").first().boundingBox();
  const incomeBox = await page.locator(".lp-income").first().boundingBox();
  expect(holdingsBox).not.toBeNull();
  expect(incomeBox).not.toBeNull();
  expect(holdingsBox!.y).toBeLessThan(incomeBox!.y);

  await page.screenshot({
    path: "/tmp/ledger-mobile-app.png",
    fullPage: false,
  });

  // 交易表单不预填手续费，避免把未知费用记成 0。
  const add = page.getByRole("button", { name: /添加持仓/ }).first();
  await add.scrollIntoViewIfNeeded();
  await add.click();
  const tradeDialog = page.getByRole("dialog");
  await tradeDialog.getByPlaceholder("如 600519、茅台").fill("600519");
  const result = tradeDialog
    .locator("button")
    .filter({ hasText: "贵州茅台" })
    .first();
  await expect(result).toBeVisible();
  await result.click();
  await expect(tradeDialog.locator('input[name="fee"]')).toHaveValue("");
  await expect(tradeDialog.locator('input[name="fee"]')).toHaveAttribute(
    "placeholder",
    "无费用填 0",
  );
});
