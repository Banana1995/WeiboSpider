import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";

test("select a date in the modal, then delete a combined account record and restore its prior balance", async ({
  page,
  request,
}) => {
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

  const accounts = "/api/platform/ledger/accounts";
  const id = randomUUID();
  const headers = () => ({ "Idempotency-Key": randomUUID() });
  expect(
    (
      await page.request.post(accounts, {
        headers: headers(),
        data: {
          id,
          name: "Calendar fixture",
          currency: "CNY",
          opening_date: "2020-05-01",
        },
      })
    ).status(),
  ).toBe(201);
  const records = `${accounts}/${id}/records`;
  expect(
    (
      await page.request.post(records, {
        headers: headers(),
        data: {
          id: "manual-opening",
          entry: {
            date: "2020-05-01",
            kind: "cash_flow",
            flow: "1000.00",
            total_assets: "1010.00",
            note: "Opening",
          },
        },
      })
    ).status(),
  ).toBe(201);
  const basis = async () =>
    (await page.request.get(`${accounts}/${id}/analysis-basis`)).json();
  const before = await basis();

  await page.goto("/ledger");
  await page.getByRole("button", { name: /记一笔/ }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "转出", exact: true }).click();
  const date = dialog.locator("input.ld-input");
  await date.fill("2020-05-03");
  await date.click();
  // A visible popover outside showModal() cannot receive real pointer clicks.
  await page.getByRole("button", { name: "上个月" }).click();
  await page.getByRole("button", { name: "下个月" }).click();
  await page.getByRole("button", { name: "2020-05-08", exact: true }).click();
  await expect(date).toHaveValue("2020-05-08");
  await dialog.getByRole("button", { name: "打开日期选择" }).click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await expect(page.getByRole("button", { name: "上个月" })).toHaveCount(0);

  await dialog.getByLabel(/转出金额/).fill("20.00");
  await dialog.getByLabel("同时更新总资产").check();
  await dialog.getByLabel(/资金变动后的总资产/).fill("950.00");
  await dialog.getByRole("textbox", { name: /备注/ }).fill("Combined fixture");
  await dialog.getByRole("button", { name: "保存记录" }).click();
  await expect(dialog).toHaveCount(0);
  expect(await basis()).toMatchObject({
    net_flow: "980.00",
    closing: { date: "2020-05-08", assets: "950.00" },
  });

  const list = page.locator("details.lp-records");
  if (!(await list.evaluate((el: HTMLDetailsElement) => el.open)))
    await list.locator("summary").click();
  const row = list.getByRole("row").filter({ hasText: "Combined fixture" });
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  await expect(dialog.getByLabel("修改原因")).toHaveCount(0);
  await dialog.getByLabel(/转出金额/).fill("25.00");
  await dialog.getByRole("button", { name: "保存修改" }).click();
  await expect(dialog).toHaveCount(0);
  expect(await basis()).toMatchObject({ net_flow: "975.00" });
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  await dialog.getByRole("button", { name: "删除记录", exact: true }).click();
  await expect(dialog).toContainText("25.00 CNY");
  await expect(dialog).toContainText("950.00 CNY");
  await expect(dialog.getByLabel("删除原因")).toHaveCount(0);
  await dialog.getByRole("button", { name: "确认删除" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(row).toHaveCount(0);
  await expect(
    list.getByRole("row").filter({ hasText: "Opening" }),
  ).toBeVisible();
  const after = await basis();
  expect(after.net_flow).toBe(before.net_flow);
  expect(after.closing).toEqual(before.closing);
  expect(after.returns.profit).toEqual(before.returns.profit);
  expect(after.returns.curve).toEqual(before.returns.curve);
  await list.getByLabel("显示已作废").check();
  await list.getByRole("button", { name: "应用筛选" }).click();
  await expect(row).toContainText("已作废");
});
