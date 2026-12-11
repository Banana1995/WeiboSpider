# 投资账本：账户归档、全账户累计收益与组合贡献环形图

日期：2026-12-11

## 目标

1. **账户归档（类有知有行）**：支持将不再活跃或已清仓的账户归档；归档后从日常页面（移动端顶栏/滑动列表、桌面单账户标签栏）隐藏，可在移动端「我的 → 已归档账户」与网页端「管理账户」随时查看历史数据或取消归档恢复。
2. **组合收益零影响**：若已归档账户被纳入某个账户组合，归档仅隐藏日常单账户展示，不改变该账户在组合中的资产、收益、走势与年度对比计算，并在组合「成员贡献」中完整展示（带「已归档」标注）。
3. **组合「成员贡献」双视图环形图**：在组合页成员贡献模块顶部增加环形图，默认展示「资产占比」，一键切换「收益贡献」（含清零归档成员的历史盈利贡献，亏损成员单列负贡献提示），与下方成员卡片点击联动。
4. **账户总资金卡片全账户「累计收益」**：移动端「持仓」页账户总资金卡片第 3 项由持仓浮盈/持仓只数改为全账户绝对收益金额（`累计收益`），同时覆盖单币种与多币种账户并随实时行情同步更新。

---

## 一、后端设计

### 1. 数据库迁移：`014_account_archive.sql`
- 新增独立辅助表 `account_archives`（`STRICT, WITHOUT ROWID`，保持 `001` 原有 `accounts` 表列结构不变）：
  - `account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE`
  - `archived_at TEXT NOT NULL CHECK (length(trim(archived_at)) > 0)`
- 新增 `account_archives_no_update` 触发器禁止篡改归档时间戳；归档与取消归档通过增删 `account_archives` 行并同步递增 `accounts.version` 与写入 `audit_log`（复用 `accounts_no_update` 审计校验）。

### 2. 账户归档 API 与 MCP
- **扩展 `PATCH /api/platform/ledger/accounts/{id}`**：
  - 接受 `{ "archived": true | false, "expected_version": "..." }`（单次 PATCH 仅允许修改 `name`、`currency` 或 `archived` 之一，混传返回 `400`）。
  - 复用 `account_profile` 幂等回执命名空间（新增 `accountArchiveIntent`，在 `receipt_integrity.go` 校验版本与审计日志），校验 `expected_version`，写入 `audit_log`（`before/after` 完整 `accountJSON`），版本号 `+1`。
  - 归档状态与当前状态相同时拒绝冗余写（`ErrOperation`）。
- **读取模型**：
  - `accountJSON` 新增 `archived bool`（`json:"archived,omitempty"`）与 `archived_at string`（`json:"archived_at,omitempty"`），未归档账户保持与历史回执字节兼容。
  - `GET /accounts` 继续返回全部账户，单次响应支持活跃/归档分流、组合名称解析及 ETag/`304` 缓存。
  - `PortfolioContribution` 新增 `archived bool`（`json:"archived,omitempty"`），直接取自 `m.info.Archived`；组合计算逻辑不做任何归档过滤。
  - `MCPAccount` 暴露 `archived` / `archived_at`；归档账户仍允许在网页/MCP 按需补录历史纠偏。

### 3. 全账户累计收益（`account_profit`）
- `StockBook` 与轻量 `StockBookQuotes` 新增字段：`account_profit *Money`（`json:"account_profit"`）。
- 计算逻辑（复用于 `pricedStockBook` 与 `pricedStockBookQuotes`，内部读取已缓存在 `ledgerReadCache` 的 `analysisBasis(id, "", today, 0)`，零额外 HTTP 请求）：
  1. 在 `analysisBasis.Points` 中定位与 `returns.go` 完全一致的起点 `Opening`（首个 `Selected && Assets != nil` 点）。
  2. 计算 `netPrincipal = Opening.Assets + sum(p.Flow for p.Date > Opening.Date && p.Flow != nil)`（所有记录已按账户当前币种完成 `reporting_fx` 折算）。
  3. 当账户已启用股票持仓账本（`version != "0"` 或含非零现金/持仓）且 `StockBook.TotalAssets != nil` 时：`account_profit = StockBook.TotalAssets - netPrincipal`（随实时行情更新）。
  4. 否则若 `analysisBasis` 具备有效 `Closing.Assets`（如纯资金/定投账户）：`account_profit = Closing.Assets - netPrincipal`。
  5. 若账户尚无有效资金基线（`Opening == nil`），`account_profit = nil`。

---

## 二、前端设计

### 1. 账户归档体验（移动端 & 网页端同步）
- **活跃/归档分流**：
  - 顶栏账户切换条、圆点指示器、左右滑动切账户序列（`持仓 / 收益 / 记录`）及 `useLedgerPrefetch` 仅针对 `activeAccounts`（`!a.archived`）。
  - 所有账户均归档时，移动端首页展示「全部账户已归档」卡片并引导前往「我的 → 已归档账户」；桌面端同样引导至「管理账户」。
- **移动端「我的」（`MobileProfileView.vue`）**：
  - 用户信息卡展示活跃数与已归档数。
  - 「我的账户」支持点击右上角「管理」进入管理态，为活跃账户显示「归档」按钮并弹确认抽屉（说明隐藏后不影响组合收益、随时可恢复）。
  - 新增「已归档账户」入口与底部抽屉（展示归档日期、币种、所属组合标签），点击整行进入**归档查看态**，点右侧「恢复」一键取消归档。
- **移动端「归档查看态」**：
  - 从「我的 → 已归档账户」或「组合 → 成员贡献」进入已归档账户时，顶栏切换为专属返回栏（`‹ 返回` + 账户名 + `已归档` 徽标 + 可选 `恢复` 按钮），底栏可自由切换浏览该账户的 `持仓 / 收益 / 记录`；横向切账户手势暂停，点击返回或按 Android 返回键原路返回。
- **桌面网页端（`Ledger.vue` / `LedgerManagement.vue` / `LedgerPortfolioDialog.vue`）**：
  - 单账户标签栏只显示活跃账户；「管理账户」分区展示活跃与已归档账户并提供「归档 / 恢复 / 查看数据」操作；查看已归档账户时顶部显示提示条。
  - 组合编辑弹窗仍支持勾选已归档账户（明确标注「已归档」）。

### 2. 账户总资金卡片「累计收益」
- 移动端 `StockHoldings.vue` Hero 卡底部三项指标固定为：`持仓市值` | `现金余额` | `累计收益`。
- `累计收益` 使用后端 `account_profit`，以 `signedWholeMoney` 展示为红涨绿跌整数（缺失显示 `—`），支持隐私遮罩 `••••`。不再回退显示「当前持仓 X 只」。

### 3. 组合页「成员贡献」双视图环形图
- 新增纯数据分组模块 `portfolioContributionChart.ts`（`BigInt` 精确分位计算，零浮点误差）与共用图表组件 `LedgerPortfolioPieChart.vue`（复用 `ledgerEcharts.ts` 懒加载 ECharts，追加注册 `PieChart`）。
- **双视图切换**：`资产占比`（默认）| `收益贡献`
  - **资产占比**：扇区取各成员 `assets > 0` 的期末资产；中心显示组合总资产（移动端取整、网页端两位小数）；清零归档成员不占扇区但下方卡片完整保留，并附轻提示可切至「收益贡献」；全清零时展示空环与快捷切换按钮。
  - **收益贡献**：盈利成员（`profit > 0`）构成正比例圆环（清晰展现已归档清零账户的历史盈利贡献）；亏损成员（`profit < 0`）在圆环下方以紧凑负贡献带单列展示并标明净收益关系；若全部成员均亏损则自动切换为按亏损绝对值占比的「亏损构成」环图。
- **点击联动 & 色彩一致**：圆环颜色与下方成员卡片圆点/进度条、组合 Hero 构成条共享同一 6 色系；点击扇区或下方成员卡片互相高亮并在圆环中心切换展示该成员名称、金额与占比；隐私遮罩隐藏中心与卡片金额但保留占比结构。

---

## 三、测试验证范围

1. **Go 后端**：迁移 `014` 升级与触发器测试、`PATCH /accounts/{id}` 归档/恢复幂等与审计测试、归档账户在组合收益与 `PortfolioContribution.archived` 中保留的测试、`StockBook` 与 `StockBookQuotes` 的 `account_profit` 精确计算测试（含单币种/多币种/无基线/纯资金账户）。
2. **前端单元测试**：`portfolioContributionChart.test.ts` 覆盖双视图分组、清零归档、正负混合、全亏损、全零场景；更新相关账本测试。
3. **移动端 Playwright E2E**：覆盖账户总资金卡「累计收益」、归档确认与隐藏、已归档抽屉查看与钻取返回、组合页双视图环形图切换与扇区点击联动、一键恢复归档全流程。
