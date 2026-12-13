// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import Ledger from "./Ledger.vue";
import ImportAccount from "./ImportAccount.vue";
import ImportedRecords from "./ImportedRecords.vue";
import { errorText, LedgerError, request, type Account } from "./ledger";
import type { ImportPreview } from "./ledgerImport";
import { emptyStockBook } from "./stockBook.testHelpers";

const holdings: Account = {
  current_holdings_input: "manual_snapshot",
  id: "holdings",
  name: "合成持仓账户",
  currency: "CNY",
  opening_cash: null,
  opening_date: "2026-01-01",
  version: "1",
};
const reported: Account = {
  ...holdings,
  id: "reported",
  name: "合成总资产账户",
  current_holdings_input: "manual_snapshot",
  opening_cash: null,
};
const preview: ImportPreview = {
  digest: "a".repeat(64),
  metadata: {
    name: "合成来源账户",
    goal: "合成目标",
    expected_return: "合成原文 4%",
    investment_horizon: "合成期限",
    currency: "CNY",
    money_bucket: "合成分类",
  },
  rows: Array.from({ length: 65 }, (_, i) => ({
    source_row: i + 5,
    kind: i === 0 ? "asset" : "cash_flow",
    date: "2026-01-02",
    flow: i === 0 ? "-1.01" : "2.02",
    total_assets: i === 0 ? "90071992547409.01" : null,
    note: "合成日志\n第二行",
    detail: "合成明细\n第二行",
    source_created_at: "2026-01-03T00:00:00+08:00",
    date_raw: "2026/1/2",
    created_raw: "2026/1/3 00:00:00",
  })),
  summary: {
    row_count: 65,
    asset_count: 1,
    flow_count: 65,
    from: "2026-01-02",
    to: "2026-01-02",
    total_in: "129.28",
    total_out: "1.01",
    latest_assets: "90071992547409.01",
    latest_asset_date: "2026-01-02",
  },
  warnings: [
    "reported_history_only",
    "creation_time_precision_nanoseconds_truncated",
  ],
};
const importedSummary = {
  batch_id: "1",
  metadata: preview.metadata,
  summary: preview.summary,
  imported_at: "2026-01-04T00:00:00Z",
};
const response = (data: unknown, status = 200) =>
  new Response(JSON.stringify(data), { status });
function formEntries(form: FormData) {
  const entries: [string, FormDataEntryValue][] = [];
  form.forEach((value, key) => entries.push([key, value]));
  return entries;
}
let wrapper: VueWrapper;
let accounts: Account[];
let fetcher: ReturnType<typeof vi.fn>;
let readFailure: boolean;
let uncertain: boolean;
let summary404: boolean;
let committed: boolean;
let commits: { path: string; body: FormData; key: string | null }[];
beforeEach(() => {
  const stored = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => stored.get(k) ?? null,
    setItem: (k: string, v: string) => stored.set(k, v),
    removeItem: (k: string) => stored.delete(k),
  });
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  accounts = [holdings, reported];
  readFailure = false;
  uncertain = false;
  summary404 = false;
  committed = false;
  commits = [];
  fetcher = vi.fn(async (url: string, init: RequestInit = {}) => {
    const u = new URL(url, "http://localhost");
    const path = u.pathname.replace("/api/platform/ledger", "");
    if (path === "/imports/youzhiyouxing/preview") return response(preview);
    if (path.endsWith("/imports/youzhiyouxing")) {
      const body = init.body as FormData;
      const id = path.split("/")[2]!;
      commits.push({
        path,
        body,
        key: new Headers(init.headers).get("Idempotency-Key"),
      });
      if (
        body.get("create_account") === "true" &&
        !accounts.some((a) => a.id === id)
      )
        accounts.push({ ...reported, id, name: preview.metadata.name });
      const duplicate = committed;
      committed = true;
      if (uncertain) {
        uncertain = false;
        throw new TypeError("synthetic network failure");
      }
      return response({
        account_id: id,
        batch_id: "1",
        imported_count: 65,
        duplicate,
      });
    }
    if (readFailure) return response({ code: "storage_busy" }, 503);
    if (path === "/accounts") return response({ items: accounts });
    if (path.endsWith("/stock-book"))
      return response(emptyStockBook(path.split("/")[2]));
    if (path.endsWith("/current-holdings"))
      return response({
        account_id: path.split("/")[2],
        audit_id: "",
        snapshot: null,
      });
    if (path.endsWith("/holdings"))
      return response({
        account_id: path.split("/")[2],
        currency: "CNY",
        source: "manual_snapshot",
        as_of: "2026-09-06",
        ledger_at: "2026-09-06T00:00:00Z",
        revision: "a".repeat(64),
        manual_version: "0",
        configured: false,
        cash: null,
        complete: false,
        total_assets: null,
        items: [],
      });
    if (path.endsWith("/records")) return response({ items: [] });
    if (path.endsWith("/import-summary"))
      return summary404
        ? response({ code: "not_found" }, 404)
        : response(importedSummary);
    if (path.endsWith("/imported-records"))
      return response({
        items: preview.rows
          .slice(0, 30)
          .map((r) => ({ ...r, id: String(r.source_row) })),
        next_cursor: u.searchParams.has("cursor") ? undefined : "2026-01-02:5",
      });
    if (
      path.endsWith("/positions") ||
      path.endsWith("/valuations") ||
      path === "/operations" ||
      path === "/instruments"
    )
      return response({ items: [] });
    if (path.endsWith("/valuation"))
      return response({
        account_id: path.split("/")[2],
        currency: "CNY",
        cash: "10.00",
        known_positions_value: "0.00",
        positions_value: "0.00",
        total_assets: "10.00",
        complete: true,
        items: [],
        as_of: "2026-01-02",
        ledger_at: "2026-01-02T00:00:00Z",
        calculated_at: "2026-01-02T00:00:00Z",
        ledger_revision: "a".repeat(64),
      });
    const account = accounts.find((a) => path === `/accounts/${a.id}`);
    if (account)
      return response({
        ...account,
        cash: null,
      });
    return response({ code: "not_found" }, 404);
  });
  vi.stubGlobal("fetch", fetcher);
});
afterEach(() => {
  wrapper?.unmount();
  vi.unstubAllGlobals();
});
async function upload(file = new File(["synthetic"], "synthetic.xlsx")) {
  const input = wrapper.get('[data-test="import-file"]');
  Object.defineProperty(input.element, "files", {
    configurable: true,
    value: [file],
  });
  await input.trigger("change");
  return file;
}
async function importFile() {
  const file = await upload();
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  return file;
}
function dataTransfer(files: File[] = [], types = ["Files"]) {
  return { types, files, dropEffect: "" };
}
async function dropFile(file: File) {
  const zone = wrapper.get('[data-test="import-dropzone"]');
  await zone.trigger("dragenter", { dataTransfer: dataTransfer() });
  await zone.trigger("dragover", { dataTransfer: dataTransfer([file]) });
  await zone.trigger("drop", { dataTransfer: dataTransfer([file]) });
  await flushPromises();
  return file;
}
async function start(
  component: typeof ImportAccount | typeof Ledger = ImportAccount,
  openImport = true,
) {
  wrapper =
    component === Ledger
      ? mount(Ledger)
      : mount(ImportAccount, { props: { accounts, disabled: false } });
  await flushPromises();
  if (component === Ledger && openImport) {
    await click("管理账户");
    await click("导入 Excel 账本");
  }
}
async function click(text: string) {
  const button = wrapper.findAll("button").find((b) => b.text() === text);
  expect(button, text).toBeTruthy();
  await button!.trigger("click");
  await flushPromises();
}

it("imports with one click after selecting a file, validates internally and reports the count", async () => {
  await start();
  await upload();
  expect(fetcher).not.toHaveBeenCalled();
  expect(wrapper.find('[data-test="import-confirm"]').exists()).toBe(false);
  expect(wrapper.find('[data-test="import-preview"]').exists()).toBe(false);
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  expect(commits).toHaveLength(1);
  const init = fetcher.mock.calls[0]![1] as RequestInit;
  expect(formEntries(init.body as FormData).map(([key]) => key)).toEqual([
    "file",
  ]);
  expect(new Headers(init.headers).has("Content-Type")).toBe(false);
  expect(wrapper.findAll(".lp-import-preview li")).toHaveLength(0);
  expect(commits).toHaveLength(1);
  expect(commits[0]!.body.get("create_account")).toBe("true");
  expect(commits[0]!.body.get("preview_digest")).toBe(preview.digest);
  expect(commits[0]!.key).toBeTruthy();
  expect(wrapper.text()).toContain("本次新增 65 笔，跳过重复 0 笔");
  expect(
    wrapper.get('[data-test="import-submit"]').attributes("disabled"),
  ).toBeDefined();
  expect(wrapper.find('[data-test="import-confirm"]').exists()).toBe(false);
});

it("explains import scope without displaying implementation warnings", async () => {
  await start();
  await importFile();
  for (const code of preview.warnings)
    expect(wrapper.text()).not.toContain(code);
  expect(wrapper.text()).toContain("默认用文件中的名称新建账本");
  expect(wrapper.text()).toContain("不改变当前持仓");
  expect(wrapper.text()).not.toContain("申报");
});

it.each([
  ["synthetic_future_warning", "synthetic_future_warning"],
  ["synthetic cell value: 123.45", "unknown_warning"],
])("never echoes internal warning or cell content for %s", async (warning) => {
  fetcher.mockResolvedValueOnce(response({ ...preview, warnings: [warning] }));
  await start();
  await importFile();
  expect(wrapper.text()).not.toContain(warning);
  expect(commits).toHaveLength(1);
});

it("imports into existing holdings without rewriting its name or creating an account, and blocks currency mismatch", async () => {
  accounts.push({ ...holdings, id: "usd", currency: "USD" });
  await start();
  await upload();
  await wrapper.get('[data-test="import-target"]').setValue("usd");
  await click("导入");
  expect(wrapper.text()).toContain("文件币种与目标账户不一致");
  expect(commits).toHaveLength(0);
  await wrapper.get('[data-test="import-target"]').setValue("holdings");
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  expect(commits[0]!.path).toBe("/accounts/holdings/imports/youzhiyouxing");
  expect(commits[0]!.body.get("create_account")).toBe("false");
  expect(accounts[0]).toEqual(holdings);
});

it("unlocks after disconnect and reopens an ordinary import with a fresh key but the same new-account ID", async () => {
  await start(Ledger);
  const file = await upload();
  uncertain = true;
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  expect(wrapper.getComponent(ImportAccount).emitted("locked")?.at(-1)).toEqual(
    [false],
  );
  expect(wrapper.find('[data-test="import-diff"]').exists()).toBe(false);
  const event = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(event);
  expect(event.defaultPrevented).toBe(false);
  expect(
    wrapper.get('[data-test="import-account"] fieldset').attributes(),
  ).not.toHaveProperty("disabled");
  await wrapper
    .findAll("dialog[open]")
    .at(-1)!
    .get('[aria-label="关闭弹窗"]')
    .trigger("click");
  expect(wrapper.find('[data-test="import-submit"]').exists()).toBe(false);
  wrapper.unmount();
  await start(Ledger);
  await upload(file);
  expect(
    wrapper.get('[data-test="import-submit"]').attributes("disabled"),
  ).toBeUndefined();
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  expect(wrapper.text()).toContain("已选回对应目标");
  expect(commits).toHaveLength(1);
  expect(
    wrapper.get<HTMLSelectElement>('[data-test="import-target"]').element.value,
  ).toBe(commits[0]!.path.split("/")[2]);
  await click("导入");
  expect(commits).toHaveLength(2);
  expect(commits[1]!.key).not.toBe(commits[0]!.key);
  expect(commits[1]!.path).toBe(commits[0]!.path);
  expect(commits[1]!.body.get("preview_digest")).toBe(preview.digest);
  expect(commits[1]!.body.get("file")).toBe(file);
  expect(wrapper.text()).toContain("本次新增 0 笔，跳过重复 65 笔");
  const diff = wrapper.get('dialog[data-test="import-diff"]');
  expect(diff.get('[aria-pressed="true"]').text()).toBe("跳过的重复记录");
  expect(diff.findAll("tr[data-source-row]")).toHaveLength(20);
  await click("完成");
  expect(wrapper.emitted("locked")?.at(-1)).toEqual([false]);
  expect(wrapper.get('[role="tab"][aria-selected="true"]').text()).toBe(
    "合成来源账户",
  );
  expect(
    wrapper.get('[data-test="account-records"]').attributes("open"),
  ).toBeDefined();
  expect(wrapper.find('[aria-label="账户管理"]').exists()).toBe(false);
  const id = commits[0]!.path.split("/")[2]!;
  expect(
    fetcher.mock.calls.some(([url]) =>
      new RegExp(`/accounts/${id}/(positions|valuation)`).test(url),
    ),
  ).toBe(false);
});

it("appends to an explicitly selected account and reports added and skipped rows separately", async () => {
  await start(Ledger);
  await wrapper.get('[data-test="import-target"]').setValue("holdings");
  await upload();
  fetcher.mockResolvedValueOnce(response(preview));
  fetcher.mockResolvedValueOnce(
    response({
      account_id: "holdings",
      batch_id: "2",
      imported_count: 2,
      skipped_count: 63,
      added_source_rows: [5, 69],
      duplicate: false,
    }),
  );
  await click("导入");
  const diff = wrapper.get('dialog[data-test="import-diff"]');
  expect(diff.attributes("open")).toBeDefined();
  expect(diff.text()).toContain("本次新增 2 笔，跳过重复 63 笔");
  expect(diff.text()).toContain(holdings.name);
  const visibleRows = () =>
    diff
      .findAll("tr[data-source-row]")
      .map((r) => r.attributes("data-source-row"));
  expect(visibleRows()).toEqual(["5", "69"]);
  expect(diff.text()).toContain("90,071,992,547,409.01");
  await diff.get('[aria-label="Excel 第 5 行的原始记录"]').trigger("click");
  expect(diff.text()).toContain("合成明细");
  await click("跳过的重复记录");
  expect(visibleRows()).toHaveLength(20);
  expect(visibleRows()[0]).toBe("6");
  await diff
    .findAll("button")
    .find((b) => b.text() === "下一页")!
    .trigger("click");
  expect(visibleRows()[0]).toBe("26");
  await click("新增记录");
  expect(visibleRows()).toEqual(["5", "69"]);
  await click("完成");
  expect(wrapper.find('[data-test="import-diff"]').exists()).toBe(false);
  const write = fetcher.mock.calls.find(([url]) =>
    url.endsWith("/accounts/holdings/imports/youzhiyouxing"),
  );
  expect((write?.[1].body as FormData).get("create_account")).toBe("false");
});

it("keeps success final when account and import reads fail, and never retries the commit on refresh", async () => {
  await start(Ledger);
  await upload();
  readFailure = true;
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  const diff = wrapper.get('dialog[data-test="import-diff"]');
  expect(diff.text()).toContain("本次新增 65 笔，跳过重复 0 笔");
  expect(diff.get('[aria-pressed="true"]').text()).toBe("新增记录");
  expect(diff.findAll("tr[data-source-row]")).toHaveLength(20);
  expect(wrapper.text()).toContain("读取失败");
  expect(wrapper.find('[data-test="import-retry"]').exists()).toBe(false);
  expect(wrapper.find('[data-test="valuation"]').exists()).toBe(false);
  await click("完成");
  readFailure = false;
  await click("重新读取账户");
  await flushPromises();
  expect(commits).toHaveLength(1);
  expect(wrapper.get('[role="tab"][aria-selected="true"]').text()).toBe(
    "合成来源账户",
  );
  expect(
    wrapper.get('[data-test="account-records"]').attributes("open"),
  ).toBeDefined();
});

it.each([{ coordinates: undefined }, { coordinates: [5, 999] }])(
  "keeps the committed counts without guessing rows if mixed diff coordinates are missing or invalid ($coordinates)",
  async ({ coordinates }) => {
    await start(Ledger);
    await wrapper.get('[data-test="import-target"]').setValue("holdings");
    await upload();
    fetcher.mockResolvedValueOnce(response(preview));
    fetcher.mockResolvedValueOnce(
      response({
        account_id: "holdings",
        batch_id: "2",
        imported_count: 2,
        skipped_count: 63,
        duplicate: false,
        added_source_rows: coordinates,
      }),
    );
    await click("导入");
    const diff = wrapper.get('dialog[data-test="import-diff"]');
    expect(diff.text()).toContain("本次新增 2 笔，跳过重复 63 笔");
    expect(diff.find("table").exists()).toBe(false);
    expect(diff.text()).toContain("仅显示已确认的笔数");
  },
);

it("accounts without stocks offer the stock notebook without saving account valuations", async () => {
  await start(Ledger, false);
  await wrapper.findAll('[role="tab"]')[1]!.trigger("click");
  await flushPromises();
  expect(wrapper.get('[data-test="stock-book"]').text()).toContain(
    "添加第一只股票",
  );
  expect(wrapper.find('[data-test="save-valuation"]').exists()).toBe(false);
  expect(wrapper.find('[name="to_account_id"]').exists()).toBe(false);
  expect(
    wrapper
      .findAll("button")
      .find((b) => b.text() === "＋ 添加持仓")!
      .attributes("disabled"),
  ).toBeUndefined();
  await wrapper.findAll('[role="tab"]')[0]!.trigger("click");
  await flushPromises();
  expect(wrapper.get('[data-test="stock-book"]').text()).toContain(
    "添加第一只股票",
  );
  expect(
    fetcher.mock.calls.some(([url]) =>
      /\/(positions|operations|valuation)(?:\?|$)/.test(url),
    ),
  ).toBe(false);
  expect(commits).toHaveLength(0);
});

it("sets stock cash on an imported account, locks navigation on uncertainty and retries the original command", async () => {
  const original = fetcher.getMockImplementation()!;
  let saved = false;
  let attempts = 0;
  fetcher.mockImplementation(async (url: string, init: RequestInit = {}) => {
    if (url.endsWith("/accounts/reported/stock-book")) {
      if (init.method === "POST") {
        const input = JSON.parse(init.body as string);
        saved = true;
        if (++attempts === 1) throw new TypeError("synthetic lost receipt");
        return response({
          account_id: "reported",
          version: "1",
          id: input.id,
          action: input.action,
        });
      }
      return response({
        ...emptyStockBook("reported"),
        version: saved ? "1" : "0",
        cash: saved ? "100.00" : "0.00",
      });
    }
    return original(url, init);
  });
  await start(Ledger, false);
  await wrapper.findAll('[role="tab"]')[1]!.trigger("click");
  await flushPromises();
  const panel = wrapper.get('[data-test="stock-book"]');
  expect(panel.text()).toContain("添加第一只股票");
  await panel.get(".stock-cash").trigger("click");
  await wrapper.get('[name="cash-channel"]').setValue("示例券商");
  await wrapper.get('[name="cash-amount"]').setValue("100.00");
  await wrapper.get(".stock-trade-form").trigger("submit");
  await flushPromises();
  expect(
    wrapper
      .findAll("button")
      .find((b) => b.text() === "刷新当前数据")!
      .attributes("disabled"),
  ).toBeDefined();
  expect(
    wrapper
      .findAll('[role="tab"]')
      .every((b) => b.attributes("disabled") !== undefined),
  ).toBe(true);
  expect(wrapper.emitted("locked")?.at(-1)).toEqual([true]);
  await click("按原请求重试确认");
  await flushPromises();
  expect(wrapper.find('[data-test="save-valuation"]').exists()).toBe(false);
  expect(
    fetcher.mock.calls.some(([url]) =>
      url.endsWith("/accounts/reported/valuation"),
    ),
  ).toBe(false);
  const writes = fetcher.mock.calls.filter(
    ([url, init]) => url.endsWith("/stock-book") && init.method === "POST",
  );
  expect(writes).toHaveLength(2);
  expect(writes[0]![1].body).toBe(writes[1]![1].body);
  expect(new Headers(writes[0]![1].headers).get("Idempotency-Key")).toBe(
    new Headers(writes[1]![1].headers).get("Idempotency-Key"),
  );
  expect(panel.get(".stock-cash").text()).toContain("100.00");
  expect(
    fetcher.mock.calls.some(([url]) =>
      /\/accounts\/reported\/(positions|operations)/.test(url),
    ),
  ).toBe(false);
});

it("treats an unimported summary 404 as normal and does not request rows", async () => {
  summary404 = true;
  wrapper = mount(ImportedRecords, {
    props: { accountId: "holdings", refreshKey: 0 },
  });
  await flushPromises();
  expect(wrapper.text()).toContain("此账户尚未导入");
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
  expect(
    fetcher.mock.calls.some(([url]) => url.includes("/imported-records")),
  ).toBe(false);
});

it("preserves inclusive date filters and limit 30 across first/next imported record pages", async () => {
  wrapper = mount(ImportedRecords, {
    props: { accountId: "reported", refreshKey: 0 },
  });
  await flushPromises();
  expect(
    fetcher.mock.calls.some(([url]) =>
      url.endsWith("/imported-records?limit=30"),
    ),
  ).toBe(true);
  await wrapper.get('[name="import_from"]').setValue("2026-01-01");
  await wrapper.get('[name="import_to"]').setValue("2026-01-03");
  await wrapper.get('[data-test="import-filters"]').trigger("submit");
  await flushPromises();
  await wrapper.get('[name="import_from"]').setValue("2026-01-02");
  await wrapper.get('[data-test="import-next"]').trigger("click");
  await flushPromises();
  const url = new URL(fetcher.mock.calls.at(-1)![0], "http://localhost");
  expect(Object.fromEntries(url.searchParams)).toEqual({
    from: "2026-01-01",
    to: "2026-01-03",
    limit: "30",
    cursor: "2026-01-02:5",
  });
  await wrapper
    .findAll("button")
    .find((b) => b.text() === "导入记录首页")!
    .trigger("click");
  await flushPromises();
  expect(fetcher.mock.calls.at(-1)![0]).toContain(
    "from=2026-01-01&to=2026-01-03&limit=30",
  );
});

it("locks file and target during internal validation and ignores replacement file events", async () => {
  let finish!: (value: Response) => void;
  fetcher.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  await start();
  const file = await upload();
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  const signal = fetcher.mock.calls[0]![1].signal as AbortSignal;
  expect(wrapper.get("fieldset").attributes("disabled")).toBeDefined();
  await upload(new File(["synthetic replacement"], "synthetic.xlsx"));
  expect(signal.aborted).toBe(false);
  finish(response(preview));
  await flushPromises();
  expect(wrapper.find('[data-test="import-confirm"]').exists()).toBe(false);
  expect(commits).toHaveLength(1);
  expect(commits[0]!.body.get("file")).toBe(file);
});

it("rejects oversized and empty files locally without uploads", async () => {
  await start();
  const large = new File(["synthetic"], "synthetic.xlsx");
  Object.defineProperty(large, "size", { value: 8 * 1024 * 1024 + 1 });
  await upload(large);
  expect(wrapper.text()).toContain("8 MiB 限制");
  await upload(new File([], "synthetic.xlsx"));
  expect(wrapper.text()).toContain("文件为空");
  expect(fetcher).not.toHaveBeenCalled();
});

it("shows Chinese malformed-file errors with coordinates but never echoes cell values, retaining typed detail_code", async () => {
  const error = {
    code: "invalid_import",
    detail_code: "invalid_money",
    row: 8,
    column: "B",
    message: "synthetic-cell-content",
  };
  fetcher.mockResolvedValue(response(error, 400));
  await start();
  await importFile();
  expect(wrapper.text()).toContain("导入文件格式或内容不合法");
  expect(wrapper.text()).toContain("第 8 行；列 B");
  expect(wrapper.text()).not.toContain("synthetic-cell-content");
  expect(wrapper.find('[data-test="import-confirm"]').exists()).toBe(false);
  fetcher.mockResolvedValue(response(error, 400));
  await expect(request("/imports/youzhiyouxing/preview")).rejects.toMatchObject(
    { detail_code: "invalid_money", row: 8, column: "B" },
  );
});

it.each([
  "preview_mismatch",
  "currency_mismatch",
  "initialization_requires_empty_account",
  "idempotency_conflict",
  "upload_too_large",
])(
  "handles definite %s rejection without treating it as success",
  async (code) => {
    await start();
    await upload();
    fetcher.mockResolvedValueOnce(response(preview));
    fetcher.mockResolvedValueOnce(
      response(
        { code },
        code === "upload_too_large"
          ? 413
          : code === "preview_mismatch"
            ? 400
            : 409,
      ),
    );
    await wrapper.get('[data-test="import-submit"]').trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain(errorText(new LedgerError(code).message));
    expect(wrapper.text()).not.toContain("导入已确认成功");
    const first = fetcher.mock.calls.at(-1)![1] as RequestInit;
    await click("导入");
    expect(commits[0]!.key).not.toBe(
      new Headers(first.headers).get("Idempotency-Key"),
    );
  },
);

it("storage_busy permits reselecting the file but cannot bypass disabled account reads", async () => {
  await start();
  const file = await upload();
  fetcher.mockResolvedValueOnce(response(preview));
  fetcher.mockResolvedValueOnce(response({ code: "storage_busy" }, 503));
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  const first = fetcher.mock.calls.at(-1)![1] as RequestInit;
  await wrapper.setProps({ disabled: true });
  expect(
    wrapper.get('[data-test="import-submit"]').attributes("disabled"),
  ).toBeDefined();
  expect(commits).toHaveLength(0);
  await wrapper.setProps({ disabled: false });
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  expect(commits[0]!.key).not.toBe(
    new Headers(first.headers).get("Idempotency-Key"),
  );
  expect(commits[0]!.body.get("file")).toBe(file);
});

it("ignores old account metadata and imported rows after switching to reported", async () => {
  let finishRows!: (value: Response) => void;
  let signal: AbortSignal | undefined;
  const normal = fetcher.getMockImplementation()!;
  fetcher.mockImplementation((url: string, init: RequestInit) => {
    if (url.includes("/accounts/holdings/imported-records"))
      return new Promise((resolve) => {
        signal = init.signal as AbortSignal;
        finishRows = resolve;
      });
    return normal(url, init);
  });
  wrapper = mount(ImportedRecords, {
    props: { accountId: "holdings", refreshKey: 0 },
  });
  await flushPromises();
  await wrapper.setProps({ accountId: "reported" });
  await flushPromises();
  expect(signal?.aborted).toBe(true);
  finishRows(
    response({
      items: [{ ...preview.rows[0], id: "old", note: "合成过时内容" }],
    }),
  );
  await flushPromises();
  expect(wrapper.text()).not.toContain("合成过时内容");
  expect(wrapper.get('[data-test="imported-records"]').text()).toContain(
    "合成来源账户",
  );
  expect(
    fetcher.mock.calls.some(([url]) =>
      /\/accounts\/reported\/(positions|valuation)/.test(url),
    ),
  ).toBe(false);
});

it("defaults to a new book even with an active account or open account details, and resets on reopen", async () => {
  await start(Ledger);
  const target = () =>
    wrapper.get<HTMLSelectElement>('[data-test="import-target"]');
  expect(target().element.selectedOptions[0]?.textContent).toBe("新建账本");
  await target().setValue("holdings");
  await upload();
  await wrapper
    .findAll("dialog[open]")
    .at(-1)!
    .get('[aria-label="关闭弹窗"]')
    .trigger("click");
  await flushPromises();
  expect(wrapper.find('[data-test="import-file"]').exists()).toBe(false);
  expect(commits).toHaveLength(0);
  await wrapper
    .get(`[aria-label="查看${reported.name}账户资料"]`)
    .trigger("click");
  await click("导入 Excel 账本");
  expect(target().element.value).toBe("");
  expect(
    wrapper.get('[data-test="import-submit"]').attributes("disabled"),
  ).toBeDefined();
  await importFile();
  expect(commits[0]!.body.get("create_account")).toBe("true");
  expect([holdings.id, reported.id]).not.toContain(
    commits[0]!.path.split("/")[2],
  );
});

it.each([
  null,
  { digest: "bad" },
  { ...preview, rows: [{ ...preview.rows[0], total_assets: "not money" }] },
])(
  "never writes after an invalid internal validation response",
  async (invalid) => {
    await start();
    fetcher.mockResolvedValueOnce(response(invalid));
    await importFile();
    expect(commits).toHaveLength(0);
    expect(wrapper.text()).toContain("服务返回的数据格式无法识别");
    expect(
      wrapper.get('[data-test="import-submit"]').attributes("disabled"),
    ).toBeUndefined();
  },
);

it("runs a new comparison after an invalid receipt instead of replaying the old result", async () => {
  await start();
  await upload();
  fetcher.mockResolvedValueOnce(response(preview));
  fetcher.mockResolvedValueOnce(
    response({
      account_id: "wrong",
      batch_id: "1",
      imported_count: "3",
      duplicate: false,
    }),
  );
  await click("导入");
  const first = fetcher.mock.calls.at(-1)![1] as RequestInit;
  expect(wrapper.text()).toContain("导入结果暂未确认");
  await click("导入");
  expect(commits[0]!.key).not.toBe(
    new Headers(first.headers).get("Idempotency-Key"),
  );
  expect(commits[0]!.body.get("file")).toBe(
    (first.body as FormData).get("file"),
  );
  expect(wrapper.text()).toContain("本次新增 65 笔，跳过重复 0 笔");
});

it("imports a file dropped onto the page without using the file picker", async () => {
  await start();
  const file = await dropFile(new File(["synthetic"], "dropped.xlsx"));
  expect(wrapper.get('[data-test="import-file-name"]').text()).toBe(
    "dropped.xlsx",
  );
  expect(fetcher).not.toHaveBeenCalled();
  await wrapper.get('[data-test="import-submit"]').trigger("click");
  await flushPromises();
  expect(commits).toHaveLength(1);
  expect(commits[0]!.body.get("file")).toBe(file);
  expect(wrapper.text()).toContain("本次新增 65 笔，跳过重复 0 笔");
});

it("highlights the drop zone only while dragging files", async () => {
  await start();
  const zone = wrapper.get('[data-test="import-dropzone"]');
  await zone.trigger("dragover", { dataTransfer: dataTransfer() });
  expect(zone.classes()).toContain("lp-dropzone-active");
  await zone.trigger("dragleave", { relatedTarget: null });
  expect(zone.classes()).not.toContain("lp-dropzone-active");
  await zone.trigger("dragover", {
    dataTransfer: dataTransfer([], ["text/plain"]),
  });
  expect(zone.classes()).not.toContain("lp-dropzone-active");
});

it("rejects dropped non-xlsx and oversized files locally without uploading", async () => {
  await start();
  await dropFile(new File(["synthetic"], "dropped.csv"));
  expect(wrapper.text()).toContain("仅支持 .xlsx 文件");
  const large = new File(["synthetic"], "dropped.xlsx");
  Object.defineProperty(large, "size", { value: 8 * 1024 * 1024 + 1 });
  await dropFile(large);
  expect(wrapper.text()).toContain("8 MiB 限制");
  expect(fetcher).not.toHaveBeenCalled();
});

it("ignores dropped files while the import is disabled", async () => {
  await start();
  await wrapper.setProps({ disabled: true });
  const zone = wrapper.get('[data-test="import-dropzone"]');
  await zone.trigger("dragover", { dataTransfer: dataTransfer() });
  expect(zone.classes()).not.toContain("lp-dropzone-active");
  await zone.trigger("drop", {
    dataTransfer: dataTransfer([new File(["synthetic"], "dropped.xlsx")]),
  });
  await flushPromises();
  expect(wrapper.find('[data-test="import-file-name"]').exists()).toBe(false);
  expect(fetcher).not.toHaveBeenCalled();
});
