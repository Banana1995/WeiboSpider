// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import Dialog from "./LedgerRecordDialog.vue";
import {
  createLedgerWorkspace,
  ledgerWorkspaceKey,
} from "./useLedgerWorkspace";
import type { Account } from "./ledger";
import type { AccountRecord } from "./accountRecords";

const account: Account = {
  id: "a",
  name: "Synthetic account",
  currency: "CNY",
  opening_date: "2026-01-01",
  opening_cash: null,
  current_holdings_input: "manual_snapshot",
  version: "1",
};
const base: AccountRecord = {
  id: "r",
  account_id: "a",
  kind: "cash_flow",
  date: "2026-01-02",
  flow: "10.00",
  total_assets: null,
  note: "Synthetic note",
  sequence: "1",
  version: "1",
  origin: "manual",
  original: null,
  voided: false,
  created_at: "2026-01-02T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
};
let wrapper: VueWrapper;
let fetcher: ReturnType<typeof vi.fn>;
let workspace: ReturnType<typeof createLedgerWorkspace>;
const response = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), { status });
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  workspace = createLedgerWorkspace(() => {});
  fetcher = vi.fn(async (url: string, init: RequestInit = {}) => {
    if (url.includes("/channels?")) return response(channelContext(url));
    if (url.endsWith("/revisions?limit=30"))
      return response({
        items: [{ record: base, reason: "Synthetic revision" }],
      });
    if (!init.method) return response(base);
    const data = JSON.parse(init.body as string);
    return response({
      ...base,
      id: data.id || base.id,
      ...data.entry,
      version: "2",
      voided: init.method === "DELETE",
    });
  });
  vi.stubGlobal("fetch", fetcher);
});
afterEach(() => {
  wrapper?.unmount();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
async function start(mode: "create" | "detail" | "edit" = "detail") {
  wrapper = mount(Dialog, {
    props: {
      account,
      initialMode: mode,
      recordId: mode === "create" ? undefined : "r",
    },
    global: { provide: { [ledgerWorkspaceKey as symbol]: workspace } },
  });
  await flushPromises();
}
async function click(text: string) {
  const button = wrapper.findAll("button").find((b) => b.text() === text);
  expect(button, text).toBeTruthy();
  await button!.trigger("click");
  await flushPromises();
}
const writes = () => fetcher.mock.calls.filter(([, init]) => init.method);

function channelContext(
  url: string,
  items = [] as { name: string; amount: string }[],
) {
  return {
    account_id: account.id,
    as_of: new URL(url, "http://localhost").searchParams.get("to"),
    source_record_id: items.length ? "import-1" : "",
    source_date: items.length ? "2020-01-01" : "",
    items,
  };
}
function withChannels(
  items = [
    { name: "平台甲", amount: "120.10" },
    { name: "平台乙", amount: "80.20" },
    { name: "钱包", amount: "0.00" },
  ],
  names: string[] = [],
) {
  const original = fetcher.getMockImplementation()!;
  fetcher.mockImplementation(async (url: string, init: RequestInit = {}) =>
    url.includes("/channels?")
      ? response({ ...channelContext(url, items), names })
      : original(url, init),
  );
}
const assetInput = () =>
  wrapper.get<HTMLInputElement>('.lp-asset-fields input[inputmode="decimal"]');
async function save() {
  await wrapper.get("form").trigger("submit");
  await flushPromises();
}

it.each([false, true])(
  "records just a total without choosing a channel (prior snapshot: %s)",
  async (history) => {
    if (history) withChannels();
    await start("create");
    await click("更新总资产");
    expect(
      wrapper.get('[aria-label="资产渠道"] [aria-pressed="true"]').text(),
    ).toBe("不分渠道");
    expect(wrapper.find("output").exists()).toBe(false);
    await assetInput().setValue("123.45");
    await save();
    const entry = JSON.parse(writes()[0]![1].body).entry;
    expect(entry).toMatchObject({
      kind: "asset",
      total_assets: "123.45",
      flow: null,
    });
    expect(entry.channel_assets).toBeUndefined();
    expect(entry.flow_channel).toBeUndefined();
  },
);

it("defaults inflows to the first existing channel and lets outflows pick another chip", async () => {
  withChannels();
  await start("create");
  const chips = () => wrapper.findAll(".lp-chip-group button");
  expect(chips().map((chip) => chip.text())).toEqual([
    "平台甲",
    "平台乙",
    "钱包",
  ]);
  expect(chips()[0]!.attributes("aria-pressed")).toBe("true");
  await wrapper.get('input[inputmode="decimal"]').setValue("10.25");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    flow_channel: "平台甲",
    flow: "10.25",
    total_assets: null,
  });
  await click("转出");
  await chips()[1]!.trigger("click");
  expect(chips()[1]!.attributes("aria-pressed")).toBe("true");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(JSON.parse(writes()[1]![1].body).entry).toMatchObject({
    flow_channel: "平台乙",
    flow: "-10.25",
    total_assets: null,
  });
});

it("replaces the currency dropdown with 人民币/港币/美元 buttons", async () => {
  await start("create");
  const group = wrapper.get('[role="group"][aria-label="记录币种"]');
  expect(group.findAll("button").map((b) => b.text())).toEqual([
    "人民币",
    "港币",
    "美元",
  ]);
  expect(
    group.findAll("button").map((b) => b.attributes("aria-pressed")),
  ).toEqual(["true", "false", "false"]);
  await group.findAll("button")[1]!.trigger("click");
  await wrapper.get('input[inputmode="decimal"]').setValue("10.25");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(JSON.parse(writes()[0]![1].body)).toMatchObject({
    currency: "HKD",
    entry: { flow: "10.25" },
  });
});

it("keeps independent channel and total drafts when switching scopes", async () => {
  withChannels([], ["平台甲", "平台乙"]);
  await start("create");
  await click("更新总资产");
  await assetInput().setValue("123.45");
  await click("平台甲");
  expect(assetInput().element.value).toBe("123.45");
  await assetInput().setValue("90071992547409.01");
  await click("平台乙");
  expect(assetInput().element.value).toBe("");
  await assetInput().setValue("0.02");
  await click("平台甲");
  expect(assetInput().element.value).toBe("90071992547409.01");
  expect(wrapper.get("output").text()).toBe("90,071,992,547,409.03");
  await click("平台甲"); // Tap the active chip again, or choose 不分渠道.
  expect(assetInput().element.value).toBe("123.45");
  await save();
  expect(JSON.parse(writes()[0]![1].body).entry).not.toHaveProperty(
    "channel_assets",
  );
  expect(JSON.parse(writes()[0]![1].body).entry.total_assets).toBe("123.45");
  await click("平台乙");
  expect(assetInput().element.value).toBe("0.02");
  await save();
  expect(JSON.parse(writes()[1]![1].body).entry).toMatchObject({
    kind: "asset",
    flow: null,
    total_assets: "90071992547409.03",
    channel_assets: [
      { name: "平台甲", amount: "90071992547409.01" },
      { name: "平台乙", amount: "0.02" },
    ],
  });
});

it("does not count suggested names as balances; a selected blank is not zero", async () => {
  withChannels([], ["平台甲", "平台乙"]);
  await start("create");
  await click("更新总资产");
  await click("平台甲");
  expect(wrapper.text()).toContain("未记余额，不计入：平台乙");
  await save();
  expect(writes()).toHaveLength(0);
  await assetInput().setValue("0.00");
  await save();
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    kind: "asset",
    total_assets: "0.00",
    channel_assets: [{ name: "平台甲", amount: "0.00" }],
  });
});

it("replaces just one channel, visibly carrying the other dated balances including zero", async () => {
  withChannels();
  await start("create");
  await click("更新总资产");
  await click("平台甲");
  await assetInput().setValue("110");
  await assetInput().setValue("");
  expect(wrapper.get("output").text()).toBe("待核对");
  await save();
  expect(writes()).toHaveLength(0);
  await click("恢复原金额");
  expect(assetInput().element.value).toBe("120.10");
  await assetInput().setValue("120.11");
  const lines = wrapper
    .get('[aria-label="本次渠道汇总"]')
    .findAll("li")
    .map((li) => li.text());
  expect(lines).toEqual([
    "平台甲本次填写120.11",
    "平台乙沿用 2020-01-0180.20",
    "钱包沿用 2020-01-010.00",
  ]);
  expect(wrapper.get("output").text()).toBe("200.31");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  const entry = JSON.parse(writes()[0]![1].body).entry;
  expect(entry).toMatchObject({
    kind: "asset",
    flow: null,
    total_assets: "200.31",
    channel_assets: [
      { name: "平台甲", amount: "120.11" },
      { name: "平台乙", amount: "80.20" },
      { name: "钱包", amount: "0.00" },
    ],
  });
  expect(entry.flow_channel).toBeUndefined();
});

it("keeps imported channel snapshots when editing a mixed flow and asset record", async () => {
  const imported = {
    ...base,
    origin: "import",
    total_assets: "200.30",
    channel_assets: [
      { name: "平台甲", amount: "120.10" },
      { name: "平台乙", amount: "80.20" },
    ],
  };
  fetcher.mockResolvedValueOnce(response(imported));
  withChannels();
  await start("edit");
  expect(wrapper.get('[aria-label="本次渠道汇总"]').findAll("li")).toHaveLength(
    2,
  );
  expect(assetInput().element.value).toBe("120.10");
  await wrapper.get("textarea").setValue("Updated note");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    total_assets: "200.30",
    channel_assets: imported.channel_assets,
  });
  expect(JSON.parse(writes()[0]![1].body).entry).not.toHaveProperty(
    "flow_channel",
  );
});

it("changes the cash flow and the full post-flow snapshot in one record", async () => {
  withChannels();
  await start("create");
  await click("转出");
  await wrapper.get('input[inputmode="decimal"]').setValue("1.23");
  await click("平台乙");
  await wrapper.get('input[type="checkbox"]').setValue(true);
  expect(assetInput().attributes("aria-label")).toBe("资金变动后的总资产");
  const chips = wrapper.get('[aria-label="资产渠道"]').findAll("button");
  await chips.find((chip) => chip.text() === "平台乙")!.trigger("click");
  await assetInput().setValue("78.97");
  await save();
  expect(writes()).toHaveLength(1);
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    kind: "cash_flow",
    flow: "-1.23",
    flow_channel: "平台乙",
    total_assets: "199.07",
    channel_assets: [
      { name: "平台甲", amount: "120.10" },
      { name: "平台乙", amount: "78.97" },
      { name: "钱包", amount: "0.00" },
    ],
  });
});

it("never submits account-currency references as foreign balances, and restores drafts when switching back", async () => {
  withChannels([
    { name: "平台甲", amount: "120.10" },
    { name: "平台乙", amount: "80.20" },
  ]);
  await start("create");
  await click("更新总资产");
  await click("平台甲");
  await assetInput().setValue("150");
  await click("港币");
  expect(assetInput().element.value).toBe("");
  expect(wrapper.text()).toContain("120.10 CNY");
  await assetInput().setValue("90");
  await save();
  expect(writes()).toHaveLength(0);
  await click("平台乙");
  await assetInput().setValue("0");
  await click("人民币");
  expect(wrapper.get("output").text()).toBe("230.20");
  await click("港币");
  expect(wrapper.get("output").text()).toBe("90.00");
  await save();
  expect(JSON.parse(writes()[0]![1].body)).toMatchObject({
    currency: "HKD",
    entry: {
      total_assets: "90.00",
      channel_assets: [
        { name: "平台甲", amount: "90" },
        { name: "平台乙", amount: "0" },
      ],
    },
  });
});

it("reconciles against the new business date without reusing later balances or losing typed amounts", async () => {
  withChannels([
    { name: "平台甲", amount: "12.30" },
    { name: "平台乙", amount: "5.00" },
  ]);
  await start("create");
  await click("更新总资产");
  await click("平台甲");
  await assetInput().setValue("10.05");
  expect(wrapper.get("output").text()).toBe("15.05");
  fetcher.mockImplementationOnce(async (url: string) =>
    response(channelContext(url, [{ name: "平台乙", amount: "2.00" }])),
  );
  await wrapper.get("input.ld-input").setValue("2026-01-03");
  await flushPromises();
  expect(assetInput().element.value).toBe("10.05");
  expect(wrapper.get("output").text()).toBe("12.05");
  await save();
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    date: "2026-01-03",
    total_assets: "12.05",
    channel_assets: [
      { name: "平台乙", amount: "2.00" },
      { name: "平台甲", amount: "10.05" },
    ],
  });
});

it("only needs the channel read to succeed when the write depends on it", async () => {
  fetcher.mockResolvedValueOnce(response({ code: "storage_busy" }, 503));
  await start("create");
  await click("更新总资产");
  await assetInput().setValue("0");
  await save();
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    total_assets: "0",
    flow: null,
  });
  expect(JSON.parse(writes()[0]![1].body).entry).not.toHaveProperty(
    "channel_assets",
  );
});

it("rejects duplicate new channel names, and can remove the draft without changing the total", async () => {
  withChannels([{ name: "平台甲", amount: "25.00" }]);
  await start("create");
  await click("更新总资产");
  await assetInput().setValue("56.78");
  await wrapper.get('[aria-label="新增渠道"]').trigger("click");
  await wrapper.get('input[placeholder="填写渠道名称"]').setValue("平台甲");
  expect(wrapper.get("output").text()).toBe("待核对");
  await save();
  expect(writes()).toHaveLength(0);
  await click("移出本次记录");
  expect(assetInput().element.value).toBe("56.78");
  await save();
  expect(JSON.parse(writes()[0]![1].body).entry).not.toHaveProperty(
    "channel_assets",
  );
});

it("does not silently record without a default channel when the channel read fails", async () => {
  fetcher.mockResolvedValueOnce(response({ code: "storage_busy" }, 503));
  await start("create");
  await wrapper.get('input[inputmode="decimal"]').setValue("5.00");
  await wrapper.get("form").trigger("submit");
  expect(writes()).toHaveLength(0);
  await click("重新读取渠道");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(writes()).toHaveLength(1);
});

it("requires an asset amount when explicitly adding an asset update to a cash flow", async () => {
  await start("create");
  await wrapper.get('input[inputmode="decimal"]').setValue("5.00");
  await wrapper.get('input[type="checkbox"]').setValue(true);
  await wrapper.get("form").trigger("submit");
  expect(writes()).toHaveLength(0);
  expect(wrapper.text()).toContain("总资产请填写非负金额");
});

it("adds a first channel from the total-only editor without creating an extra cash flow", async () => {
  await start("create");
  await click("更新总资产");
  await wrapper.get('input[inputmode="decimal"]').setValue("123.45");
  await wrapper.get('[aria-label="新增渠道"]').trigger("click");
  await wrapper.get('input[placeholder="填写渠道名称"]').setValue("新平台");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(JSON.parse(writes()[0]![1].body).entry).toMatchObject({
    kind: "asset",
    flow: null,
    total_assets: "123.45",
    channel_assets: [{ name: "新平台", amount: "123.45" }],
  });
});

it("creates an outflow with a negative transport amount and preserves missing assets", async () => {
  await start("create");
  await click("转出");
  await wrapper.get('input[inputmode="decimal"]').setValue("25.50");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(JSON.parse(writes()[0]![1].body)).toMatchObject({
    entry: { kind: "cash_flow", flow: "-25.50", total_assets: null },
  });
  expect(wrapper.emitted("close")).toHaveLength(1);
});
it.each(["0", "-1", "1.001"])(
  "rejects invalid cash flow %s without writing",
  async (value) => {
    await start("create");
    await wrapper.get('input[inputmode="decimal"]').setValue(value);
    await wrapper.get("form").trigger("submit");
    expect(wrapper.text()).toContain("转入、转出金额请填写大于零");
    expect(writes()).toHaveLength(0);
  },
);
it("closes an unsaved new record on cancel without writing or offering deletion", async () => {
  await start("create");
  expect(workspace.navigationLocked.value).toBe(true);
  expect(workspace.locked.value).toBe(false);
  await wrapper.get("textarea").setValue("Unsaved");
  expect(wrapper.text()).not.toContain("删除记录");
  await click("取消");
  expect(writes()).toHaveLength(0);
  expect(wrapper.emitted("close")).toHaveLength(1);
});
it("edits without a reason and retains the version and exact large amounts", async () => {
  await start("edit");
  await wrapper.get('input[inputmode="decimal"]').setValue("90071992547409.01");
  expect(wrapper.text()).not.toContain("修改原因");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(writes()).toHaveLength(1);
  const payload = JSON.parse(writes()[0]![1].body);
  expect(payload).not.toHaveProperty("reason");
  expect(payload).toMatchObject({
    expected_version: "1",
    entry: { flow: "90071992547409.01" },
  });
});
it("confirms a void without a reason and makes only one DELETE", async () => {
  await start();
  await click("删除记录");
  expect(wrapper.findAll("dialog")).toHaveLength(1);
  expect(writes()).toHaveLength(0);
  expect(wrapper.text()).not.toContain("删除原因");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(writes()).toHaveLength(1);
  expect(writes()[0]![1].method).toBe("DELETE");
  expect(wrapper.emitted("close")).toHaveLength(1);
});
it("confirms the saved amounts, preserves the edit draft on back and deletes only the loaded version", async () => {
  fetcher.mockResolvedValueOnce(
    response({ ...base, flow: "-25.50", total_assets: "130.75", version: "3" }),
  );
  await start("edit");
  await wrapper.get('input[inputmode="decimal"]').setValue("66.00");
  await click("删除记录");
  expect(wrapper.text()).toContain("25.50 CNY");
  expect(wrapper.text()).toContain("130.75 CNY");
  expect(wrapper.text()).not.toContain("66.00");
  expect(writes()).toHaveLength(0);
  await click("返回编辑");
  expect(
    (wrapper.get('input[inputmode="decimal"]').element as HTMLInputElement)
      .value,
  ).toBe("66.00");
  await click("删除记录");
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(writes()).toHaveLength(1);
  const [url, init] = writes()[0]!;
  expect(url).toMatch(/\/accounts\/a\/records\/r$/);
  expect(init.method).toBe("DELETE");
  expect(JSON.parse(init.body)).toEqual({ expected_version: "3" });
  expect(wrapper.emitted("close")).toHaveLength(1);
});
it("does not offer edits or voids for a voided record", async () => {
  fetcher.mockResolvedValueOnce(response({ ...base, voided: true }));
  await start();
  expect(wrapper.text()).toContain("已作废");
  expect(
    wrapper
      .findAll("button")
      .some((b) => ["编辑记录", "删除记录"].includes(b.text())),
  ).toBe(false);
});
it("retries a lost write using the same body and key while protecting the draft", async () => {
  await start("edit");
  await wrapper.get("textarea").setValue("Updated note");
  fetcher.mockRejectedValueOnce(new TypeError("Synthetic lost receipt"));
  await wrapper.get("form").trigger("submit");
  await flushPromises();
  expect(workspace.locked.value).toBe(true);
  await click("按原请求重试确认");
  expect(writes()).toHaveLength(2);
  expect(writes()[0]![1].body).toBe(writes()[1]![1].body);
  expect(writes()[0]![1].headers).toEqual(writes()[1]![1].headers);
  expect(wrapper.emitted("close")).toHaveLength(1);
});
it("offers a direct retry for a failed record read and failed revision read", async () => {
  fetcher.mockResolvedValueOnce(response({ code: "storage_busy" }, 503));
  await start();
  await click("重新读取记录");
  expect(wrapper.text()).toContain("Synthetic note");
  fetcher.mockResolvedValueOnce(response({ code: "storage_busy" }, 503));
  const details = wrapper.get("details");
  (details.element as HTMLDetailsElement).open = true;
  await details.trigger("toggle");
  await flushPromises();
  await click("重试读取修改历史");
  expect(wrapper.text()).toContain("Synthetic revision");
  expect(wrapper.text()).not.toContain("[storage_busy]");
});
