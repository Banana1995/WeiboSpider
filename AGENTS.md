# AGENTS.md

本项目工作指引。任何 agent 在此仓库工作时，先读本文件。

## 项目概述

- **项目**：微博管理器（WeiboSpider）
- **定位**：原微博/雪球内容管理服务，加上独立 Go 白酒行情后端和 Vue 单品趋势页；逐步演进为多数据源平台。
- **技术栈**：微博使用 Python 3.9 / Scrapy 2.5 / Flask 2.3 / Waitress / APScheduler / SQLite / Headless Chrome（PDF）；白酒使用 Go 1.26 / CGO SQLite / Vue 3 / TypeScript / Vite / ECharts / Nginx。
- **状态更新**：微博前端每 3s 普通轮询 `/api/crawl/status`（**不用 SSE 或长轮询**）；白酒页面仅在加载、手动刷新时读取同步状态，刷新不触发采集。
- **微博 Cookie（2026-10-29）**：续期由本机 `local.weibo-cookie.watch` 每小时检查、失效后从浏览器同步；间隔配置在本机 LaunchAgent（`--interval 3600`），不随服务器部署更新。服务器只提供有效性探测和 ALF 到期信息，已移除定时/手动 Set-Cookie 保活。前端收到 `cookie_expired=false` 后自动关闭旧弹窗，并恢复下一次失效提示。
- **微博评论**：定时增量按北京时间最近 24 小时筛选（覆盖夜间停调度后的补抓），已有 100 条一级评论才跳过（回复不计入额度）；与单条手动抓取一致，按游标翻页至 100 条一级评论或接口结束，不再固定两页。页面只显示本地已抓评论总数（不区分一级评论和回复），展开与手动抓取后均按热度排序，新增按 ID 去重统计。详见 [评论同步规则](docs/specs/2026-10-20-comment-sync.md)。
- **雪球同步（2026-11-03）**：启用定时抓取后，每天北京时间 21:00 先增量帖子再同步评论；手动“雪球增量”走同一流程。评论覆盖最近 48 小时所有类型帖子及持久化待补队列，按热度取前 100 条一级评论和回复、按 ID 更新且保留历史评论。全量帖子按 ID 更新，不重复新增；失败不推进增量检查点。帖子和评论使用显式北京时间，历史时区修复必须先核验旧库来源，使用带备份的显式工具，禁止未经核验给所有库统一加 8 小时。详见 [雪球每日同步](docs/specs/2026-11-03-xueqiu-daily-sync.md)。
- **PS 图分类**：非删除内容按正文含 `PS图` 或手动标记归类，微博卡片（含搜索、收藏与笔记）提供标记／取消入口。手动标记独立存入 `ps_marks`，重新抓取及回收站恢复后保留；取消仅移除手动标记，关键词命中仍自动归类。雪球 PS 图评论抓取使用同一分类规则。
- **License**：MIT
- **仓库**：https://github.com/Banana1995/WeiboSpider（公有仓库，master 分支）
- **前端**：原微博 `weibospider/static/index.html` 由 Flask 提供；新增 `frontend/` 由 Nginx 提供构建产物。暂未统一导航或迁移微博到 Vue。

## 全站账户（当前规则，取代下文历史匿名授权）

- 用户指定所有旧数据归初始账号 `gaomanyi`；不可自动认领或设默认密码。站主用可信终端签发的一次性链接自行初始化。
- 全站 HTTPS、应用会话和独立用户库。微博／雪球及其配置仅站主可访问。业务 REST、MCP 与旧 IP 端口不得成为匿名入口。旧共享税务读写密钥不能代替登录。见[站点账户指南](docs/guides/site-accounts.md)。

## 账本公开访问（历史规则，已由全站账户取代）

- 用户明确授权账本公网匿名共享全部读写，不设登录或用户权限；入口 <http://43.130.247.183:5052/ledger>。任何人均可读取、导入、修改全部账本数据，不应上传私人财务信息。
- Compose 设置 `LEDGER_ENABLED=true`、`LEDGER_WEEKLY_ENABLED=false`；Go 5051 仍仅内部开放，`platform-data` 中 `ledger.db` 与 `liquor.db` 独立。不得删除数据卷或重置数据库。
- 仅精确 `/api/platform/ledger` 及其子路径免服务令牌；保留同源写保护、请求限制、校验、幂等和审计。Nginx 账本代理清除 Authorization；白酒仍仅公开 GET/HEAD，并使用内部服务令牌。
- 此授权取代历史文档的账本仅限本机、等待开放条件，不代表提供私人数据保护或已完成完整功能验收。上线验收使用读取和无效请求校验；E2E、测试数据和附件导入验证在隔离库进行，不为验收触发生产采集。
- 生产账本的数据维护可以由代理执行。删除前必须取得用户对生产环境、目标账户和具体记录范围的明确确认；用户在当前任务中明确要求删除已列明的记录，即为确认，由代理执行，不重复询问。删除前做 SQLite 一致性备份并校验目标记录和保留项；在一个事务中写入删除审计、删除指定记录并核对结果，提交后从账本读回。若目标、版本或范围与确认时不符，停止并重新核对。

## 投资账本 MCP（2026-11-06）

- Go platform 内置二十六个账本工具（服务版本 1.16.0），入口 `/api/platform/ledger/mcp`，官方 Go MCP SDK v1.8.0，无状态 Streamable HTTP/JSON。`LEDGER_MCP_ENABLED` 本地默认 false，开启要求 `LEDGER_ENABLED=true`；Compose 配置为 true，发布状态以实际部署为准。
- 只读对账：`ledger_list_accounts(include_summary:true)` 分页读取含归档账户及各户报表，`ledger_get_account` 查单户区间收益及资产来源，`ledger_list_account_records` 查资产、资金流和日志。用 `ledger_list_portfolios` 查已保存组合，再以 `portfolio_id` 调 `ledger_get_portfolio`，直接使用组合 `summary`、成员原币 `native_assets`、折算 `assets` 与 `fx`，不跨币种直接加总。详见[查询说明](docs/specs/2026-10-25-ledger-mcp.md)。
- `ledger_edit_account_cash_flow` 的 `action:set_note` 只改备注。用 `post_flow_assets` 单改流水后的总资产：先读原记录，传该行版本、理由、原币、新估值及范围。首次补空值时省略 `expected_amount`；已有估值须用 `action:replace` 且 `post_flow_assets.expected_amount` 匹配刚读到的原金额（含零）。有分渠道资产明细时不能只改合计。独立的周末观察值仍用 `ledger_record_asset_snapshot` 按日期查重后写入。
- 证券流水只改文字时，用 `ledger_edit_entry` 的 `action:set_note`、准确流水 ID、持仓版本和新 `note`。不重填金融字段。导入券商流水时，备注写证券名称和实际交易，凭证引用、时间、原单显示价格保存在创建审计中。
- 历史总资产：先用 `ledger_get_asset_snapshot` 核对账户、日期和当天已记的观察值，再用 `ledger_record_asset_snapshot` 写用户确认金额，明确 `positions_only`（仅持仓市值）或 `positions_and_cash`（含现金）。有同日观察值则停止核对；成功后查当日记录或用原 `request_id` 查询回执。该操作无资金流，不改变券商现金余额。
- `ledger_change_currency` 只改展示本位币。转入、转出、总资产保留原币金额；异币种的 `reporting` 单列该记录日期的参考汇率、实际报价日和折算金额。无可靠参考价整笔拒绝。结算凭证与券商原币现金不随展示币种改写。
- 对旧版切换的证券结算字段，先按原切换 `request_id` 调 `ledger_preview_settlement_repair`，将切换前审计、来源凭证及当前版本逐笔比对；再用已核准的 `plan_digest` 和 `stock_version` 调 `ledger_restore_settlement_evidence`，查原回执并读回。只接受可完整证明的旧版汇率标记变动，有后续编辑或其他受影响金额时停止。
- `ledger_create_account` 只创建投资账户，先核对同名、确认本位币和开始日期。可原子导入完整券商历史；截止日前的已付分红以原始流水为准。支持目录内 ETF/LOF，申购保留实际扣款和显示净值。同一请求断线后原样重试。
- 账户转入/转出使用 `ledger_list_account_cash_flows`、`ledger_record_account_cash_flow`、`ledger_edit_account_cash_flow`。账户流水按单条记录版本更正，复用网页的账户记录事务，不影响持仓。Excel 断线后可在原账户普通重导，按原始来源行及出现次数比较。详见[导入设计及维护](docs/specs/ledger-excel-import-design.md)。
- 写入必须校验完整金融事实，缺失、null、空串、错误精度及业务冲突拒绝整笔。费用未知不补零，日期未知不补今天。字段 Schema、`ledger_get_write_contract` 和错误提示共享定义；拒绝返回 `missing_fields`、`invalid_fields`、`requirements`、`questions`。`question_tool=question` 要求 AI 用客户端 question 工具向用户补问具体数据，明确后才重提；内部 ID/版本先通过读取工具获取。
- REST 与 MCP 共用 `applyStockCommandTx`。MCP 业务键按账户/request_id 稳定派生，回执先于外部证券解析和版本检查。现金余额按券商渠道和币种保存；确认当前余额时无需汇率，不产生资金流水或历史总资产记录。分渠道模式用 `ledger_set_cash_balance.balances`，未提交的组合保留；`ledger_get_stock_book.cash_balances` 可读回原币明细。仅估值时换汇。
- 2026-11-08 新增 `ledger_set_opening_positions`：空账户只知道股数时先写期初持仓（不含成本），后续 `complete_opening` 补真实成交。服务版本 1.2.0。
- 2026-11-08 新增 `ledger_record_dividend_tax`：股息红利税按现金扣除记账（kind=`tax`），税前分红不变、税额计入 `metrics.tax`，不改持仓与成本；前端 `stockBook.ts` 增加红利税类型与标签。服务版本 1.3.0。
- 2026-11-08 炒股流水支持 `channel`（券商账户/渠道）：交易、分红、红利税和期初持仓都可标注渠道，持仓接口返回 `channels[]` 分渠道股数，卖出只扣该渠道；页面在持仓详情展示渠道分布。服务版本 1.4.0。
- 迁移 008 追加 `mcp_stock_command` 回执类型，保留旧回执。恢复结果来自冻结证据，not_found 不证明请求未提交。审计 source 保持 human/system，以 metadata.transport=mcp 区分入口。
- 查询默认不依赖行情；流水游标绑定账户、持仓版本、业务日和筛选。升级后关闭开关需继续使用认识 008 的程序，旧 007 程序不能直接打开升级后的库。
- 日常投资记账优先加载用户全局 Skill `investment-ledger-bookkeeping`（已安装时），默认通过 `investment-ledger` MCP 办理。个人历史、对账案例和操作说明由该 Skill 单文件维护。未安装时可通过服务端 `tools/list` 和 `ledger_get_write_contract` 查公开工具契约。
- 实现规格：[设计与路线图](docs/specs/2026-10-25-ledger-mcp.md)、[严格字段契约](docs/specs/2026-11-06-ledger-mcp-strict.md)；[初版验收](docs/validation/2026-10-25-ledger-mcp.md)、[本轮验收](docs/validation/2026-11-06-ledger-mcp.md)。

## 美股卖出期权工具（Put / Call，2026-11-16）

- Vue `/options`、Go `internal/modules/options`、独立 `options.db`；本地实现及验收已完成，生产发布状态以实际部署为准。
- 行情仅由用户明确点击“更新行情”发起。页面加载、自选添加／切换、筛选、收藏读取和服务启动不采集。状态查询只读；重启将运行任务标记中断，不自动补抓。名称搜索可按需查询静态证券目录，不取报价。
- 官方 OpenD／Python SDK 固定 10.12.7208，`services/option-quotes` 只使用 `OpenQuoteContext`。11111 与适配服务不公开映射；账户登录只在官方 OpenD 完成。
- 金额以十进制字符串传输，Go 精确有理数计算，排序和筛选采用未舍入值。未知费用不补零，0 Bid／缺失／非标准合约不伪造收益；到期日及年化天数按美东 civil day，采集及收藏时间按北京显示。
- 卖 Put 按现金担保、卖 Call 按每份100股备兑测算，都取 Bid 卖出参考价。Call 的收入率基数是股票参考市值，交股金额与含权利金卖出价单列；持股成本仅用于独立情景，未知时不计算备兑合计盈亏。计算版本 `option-premium-act365-v2`，旧收藏保留原版本。
- 迁移004按股票／PUT或CALL隔离目录、latest和每日摘要，原数据归入PUT但不改原始快照／收藏JSON；旧Put回执可重放，跨类型刷新不合并。切换类型只读缓存，每股条件与默认方案分别保存。列表按当前美东日期排除到期当日及更早合约，旧快照的年化仍沿用原估值日期。
- 收藏是独立冻结副本，保存行情、输入、结果、费用版本和估值日期；删除自选、合约到期、清理行情及重启不改写收藏。只按用户取消操作删除。
- 2026-11-17 用户明确不要求网页登录密码；审计后要求恢复推送部署，并明确选择现有 `http://43.130.247.183:5052/options`。已删除Basic Auth／htpasswd、独立`options-entry`、证书前置和原HTTP封锁，不得自行加回。其余自拟默认值已披露，本次发布不等于逐项确认全部默认值。Go内部服务令牌与网页登录密码不同。期权环境文件默认在仓库外 `/opt/weibospider-private/options/compose.env`（可用 `OPTIONS_ENV_FILE` 指定，兼容旧 `.env.options`）。
- 测试：Go `make check/test`，Python `services/option-quotes/tests`，前端 `npm run test:options-e2e`，入口 `python3 scripts/check-options-entry.py`。浏览器测试使用隔离 SQLite 与 SDK fixture；真实富途验证和生产验收分别记录。
- 指南：[期权工具](docs/guides/options.md)；验收：[首版本地验收](docs/validation/2026-11-13-options.md)、[卖Call验收](docs/validation/2026-11-16-options-call.md)。

## 税务计算（2026-10-23）

- 与投资账本平级：Vue `/tax`、Go `/api/platform/tax/`、独立 `tax.db`，不读写账本资料。
- 当前计算版本 `fifo-cost-basis-v3`：FIFO 配对，开仓交易费计入持仓成本并随平仓按数量扣除，未平仓部分结转；实际发生费用与计入损益费用分列，不能再按发生年度全额扣除。其他费用单列，税前扣除资格需按项目核实。港元股息按用户确认的 CSV 入账金额 ×20%；美元股息按税前金额 ×20% 减同账户／年度／证券的实际预扣税，识别空原因的 `SHARES WITHHOLDING TAX`，超出普通美股10%预扣口径或未匹配的税款提示核对并暂不显示股息应补及总税额。利息收入独立按20%计税，不抵交易亏损。金额使用精确有理数，合计后舍入；前端多笔开仓小计使用十二位定点数汇总。支持证券、基金、债券、资金进出及 HKD/USD，不支持期权。
- 2026-11-26 起改为单一共享税务空间，等真实账户系统上线后再按账户隔离。查看公开：`state`、`report`、`names` 不再要求密钥，任何打开 `/tax` 的人都能读到全部已导入账单。导入和删除仍要求 `X-Tax-Admin`，值为服务器 `.env.platform` 的 `TAX_ADMIN_KEY`；未配置时写入返回 503。Nginx 的税务代理注入内部平台令牌并转发 `X-Tax-Admin`；账本式的公开写入豁免不适用于税务。
- 管理密钥只保存在服务器和填写它的浏览器，不进入仓库、前端构建产物、日志或聊天；密钥丢失时在服务器查看 `.env.platform`。真实账单、参考截图金额、管理密钥和私人截图不提交公开仓库。真实 CSV 浏览器验证使用仓库外私有临时目录及隔离本地数据库；生产验收只读，不导入用户附件。
- 规格与验证：`docs/specs/2026-10-23-tax-calculator.md`、`docs/validation/2026-10-23-tax-calculator.md`。可用 `TAX_REAL_CSV_DIR`、`TAX_REAL_BASELINE` 指定外部私有测试输入，运行 `go test -run TestPrivateAnnualCSVComparison ./internal/modules/tax`。
- 年度详情为宽屏原生弹窗：开仓批次在前、平仓在后，资金与交易行共用独立列，双方账户完整展示；本行利润／计费／股息分别与年度汇总核对，开仓行仅资本化费用，平仓行计入配对双边费用。主页面和弹窗充分使用视口宽度。行情名称通过税务 `/names` 接口批量获取，独立缓存，只对外发送公开证券代码。港股显示五位代码；逐个价格和金额注明币种。对账单无来源行号、日精度标签或导出入口；汇率只显示“年度／港币／美元”三列。

## 白酒历史状态（2026-09-05 验收快照）

账本持仓新增单股交易与自动现金分红（2026-09-25）：`/accounts/{id}/stock-book` 提供买卖、现金余额、单股成本收益与分红流水；新增迁移 005，保留旧数据。后台分红任务随账本服务运行，每分钟检查、市场数据缓存六小时，独立于 `LEDGER_WEEKLY_ENABLED=false`；GET/页面刷新仍只读。金额按公告口径，历史覆盖受来源限制，详见 [单股持仓说明](docs/specs/2026-09-25-stock-journal.md)。

持仓双币种展示（2026-11-14）：列表及持仓详情以证券原币市值为主，异币种下方显示后端 `account_market_value` 对应的账户币种估值；缺失时明确显示估值暂缺。列表参考汇率可点击、悬停或聚焦查看实际日期和来源；市值排序按账户币种市值，缺失项排在末尾。参考汇率仅用于当前市值展示。

- **版本**：白酒功能已合入远端 `master`，本次生产版本 `e2c5476`。工作前仍需检查实际分支、工作树和未提交修改，不把此快照当作实时状态。
- **部署**：根 Compose 统一管理 `weibospider`、`platform`、`market-entry` 三个独立容器；push `master` 触发共同部署和邮件通知，不是按模块独立发布。
- **入口**：原微博 `http://43.130.247.183:5050/`；白酒 `http://43.130.247.183:5052/liquor`；Go 的 5051 仅容器内部开放。
- **已验收**：白酒自动采集 11 款酒、341 条报价；公网浏览器列表、单品趋势、日期筛选、明细及移动视口验证通过。数据量是当日样本，不是固定约束。
- **未实现**：多品对比、归一化涨跌幅、微博 Vue 迁移、统一导航、完整登录、独立发布流水线。
- **HTTPS**：当前未配置，HTTP 和服务令牌不能视为完整用户认证。白酒仅开放行情读取；账本按上述授权公开共享，不承诺私人财务数据保密。
- **文档**：[当前架构](docs/specs/2026-09-05-multi-source-architecture.md)、[部署运维](docs/deploy-prep.md)、[生产验收记录](docs/validation/2026-09-05-liquor-production.md)。

历史数据快照（2026-08-14）：微博 4954 条（已删 2449）、评论 109083 条，当时已有定时抓取、热度评论、PDF、批量管理、图片代理及灯箱；不代表当前库的统计。

## 目录结构

```
weibospider/
├── app.py              # Flask Web 应用、API 路由、PDF 导出、图片代理
├── db.py               # SQLite 数据库操作 (TweetDB)
├── run.py              # 启动入口（--dev 热更新 / 生产 waitress）
├── scheduler.py        # 北京时间 [07:00,22:00)，微博62/评论47分钟 + 0至5分钟抖动
├── keepalive.py        # Cookie 有效性探测、ALF 到期信息（只读）
├── settings.py         # Scrapy 全局配置
├── pipelines.py        # Scrapy 数据管道（写 SQLite）
├── middlewares.py      # Scrapy 中间件（代理、UA）
├── spiders/
│   ├── tweet_by_user_id.py  # 微博抓取爬虫
│   ├── comment.py           # 评论抓取爬虫（热度排序 flow=0）
│   └── common.py            # 解析工具（parse_tweet_info 等）
├── static/index.html   # 前端 SPA 页面
├── start.sh / stop.sh  # 后台启停脚本
└── data.db             # 本地 SQLite（gitignore，不提交）
backend/                # Go 模块、独立库、API、采集；内部测试和 e2e/
frontend/               # Vue 单品行情、Vitest、Dockerfile、nginx.conf.template
tests/                  # 仓库根目录的 Python pytest 测试
docs/                   # 当前指南、架构、历史方案、验收记录
Dockerfile              # python:3.9-slim + chromium + Noto CJK 字体
docker-compose.yml      # 三服务：5050微博、5052白酒、5051内部；两份独立持久化
install.sh / update.sh  # 服务器一键部署/更新
.github/workflows/deploy.yml  # push master 自动部署
```

## 开发环境

- **微博开发**：在 `weibospider/` 执行 `python run.py --dev --host 127.0.0.1`（默认端口 5050）；`--dev` 不改变默认端口。定时调度开启时才运行上述间隔任务，重启不立即抓取。
- **虚拟环境**：项目根目录 `venv/`（Python 3.9）
- **测试**：`source venv/bin/activate && python -m pytest tests/ -q`
- **已知旧环境问题**：曾在本机 `venv` 观察到 Werkzeug 缺少 `__version__`，导致 Flask test client fixture 报错；这是历史环境记录，不是当前测试数量或必然失败的承诺，需按实测判断。
- **白酒后端**：在 `backend/` 执行 `go run ./cmd/server`，默认回环 5051、本地自动采集关闭；验证用 `make check`、`make test`、`make test-e2e`，真实来源需显式 `make test-e2e-live`。生产 Compose 另设 `LIQUOR_AUTO_SYNC=true`。
- **白酒前端**：在 `frontend/` 执行 `npm ci`、`npm run dev`，访问回环 5173；`npm test`、`npm run build`、`npm run format:check`。不要把服务令牌放入 `VITE_*`。
- **默认发布流程（用户已授权）**：每修复一个缺陷或完成一个功能，运行与改动相关的测试和构建。验证通过后，自动提交本次改动并推送到 `origin/master`，由 GitHub Actions 触发部署，无需再等用户说“推送”。若用户明确要求本次暂不推送或部署，以该要求为准。
- **Git 约束**：提交前检查工作树和暂存区，只纳入本次任务的文件或改动片段。保留其他人的修改，不强制推送。

## 服务器与部署

### 服务器信息

| 项 | 值 |
|----|-----|
| 公网 IP | 43.130.247.183 |
| SSH 用户 | deploy |
| 部署目录 | /opt/weibospider |
| 服务端口 | 5050 微博；5052 白酒；5051 仅容器内部 |
| 微博数据 | /opt/weibospider/data/（绑定挂载，容器内 /app/weibospider/data） |
| 白酒数据 | Compose 卷 platform-data（当前实际名 weibospider_platform-data），容器内 /app/data/liquor.db |
| 服务配置 | /opt/weibospider/.env.platform（600，deploy 可读，禁止提交或打印令牌） |
| 容器 | weibospider、weibospider-platform-1、weibospider-market-entry-1（同一 Compose 项目） |
| 业务容器用户 | Python 和 Go 均 UID 1000（app），**deploy 用户 UID 是 1002** |

### 本机 SSH 连接（别名 `weibo`）

已在 `~/.ssh/config` 配置，本地直接：

```bash
ssh weibo                    # 登录服务器
ssh weibo 'docker compose --project-directory /opt/weibospider ps'
```

配置内容：HostName 43.130.247.183 / User deploy / IdentityFile ~/.ssh/weibospider_deploy

### 自动部署

- **触发**：push 到 master → GitHub Actions（deploy.yml）SSH 到服务器跑 `update.sh` → 快进拉取并重新执行新版脚本 → 初始化缺失的 `.env.platform` → 在服务器构建三个镜像并 `docker compose up -d --build` → 双入口健康检查 → 邮件通知。
- **结果确认**：推送后按提交 SHA 核对对应的 `deploy.yml` 运行，确认部署结果，并向用户报告版本和运行链接。若失败，说明失败环节；不要把推送成功当成已经上线。
- **发布边界**：镜像、依赖和数据独立，但流水线统一；镜像或配置变化会重建对应容器，本次发布曾重建微博容器。未实现 CI 预构建分发或按路径选择服务发布。
- **GitHub Secrets**（9 个，已配置）：SSH_HOST / SSH_USER / SSH_PORT / SSH_KEY / SMTP_HOST / SMTP_PORT / SMTP_USER / SMTP_PASS / MAIL_TO
- **服务器上 git 已设置**：`git branch --set-upstream-to=origin/master` 且 `pull.ff only`

### 服务器权限坑（重要）

- **数据目录属主**：必须 `chown -R 1000:1000 /opt/weibospider/data/`，否则容器内 UID 1000 无法写库，抓取报 `PermissionError: data.db.plock`。
- **deploy 无 sudo**：deploy 用户不在 sudoers。需要 root 权限时用 `sudo -u deploy` 反向（root 执行）或先 root 授权目录再 su deploy。
- **git 所有权**：目录属主须为 deploy，否则 `git pull` 报 `dubious ownership`。
- **白酒持久化**：命名卷挂载目录由 Go 镜像按 UID 1000 初始化；不要挂载微博数据，也不要执行 `docker compose down -v` 或删除生产卷。备份须使用 SQLite 一致性机制或经确认停写后复制，详见部署运维文档。

## 已踩过的坑（排查经验）

### 1. 图片不显示（已修复）——新浪图床防盗链 + ORB 拦截

**现象**：本地开发图片正常，部署到线上（IP:5050）图片全部不显示。

**根因**：新浪图床 `wx1.sinaimg.cn` 防盗链规则按组合生效：

| User-Agent | Referer | 结果 |
|------------|---------|------|
| 浏览器 UA | weibo.com | 200 |
| 浏览器 UA | 无（no-referrer） | **403** |
| 浏览器 UA | 非微博域名（如服务器 IP） | **403** |
| 非浏览器 UA（curl 默认） | 无 | 200 |

浏览器把图片当 img 加载时，若新浪返回 403 HTML 错误页，浏览器还会触发 `net::ERR_BLOCKED_BY_ORB` 拦截（Opaque Response Blocking）。

**曾走弯路**：第一版修复用 `<meta name="referrer" content="no-referrer">` + `<img referrerpolicy="no-referrer">`，反而让浏览器不带 Referer → 403，**无效且更糟**。

**正确修复（当前方案）**：
1. 后端 `app.py` 新增 `/api/img?url=...` 代理接口：服务端用 `User-Agent: Mozilla/5.0` + `Referer: https://weibo.com/` 抓图，内存缓存（最多 200 条），只允许 sinaimg.cn 域名。
2. 前端 `index.html` 新增 `proxyImg(u)` 函数：sinaimg.cn 的 URL 一律替换为 `/api/img?url=...`。
3. 两处图片渲染（`renderCard` 和 `renderRetweet`）都用 `proxyImg` 包一层。

**排查方法**（同类问题复用）：
```bash
# 对比 UA 和 Referer 组合
UA='Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/151.0.0.0 Safari/537.36'
curl -s -o /dev/null -w "%{http_code}\n" -A "$UA" -H "Referer: https://weibo.com/" "<图片URL>"
# 浏览器端看 Network：ERR_BLOCKED_BY_ORB / 403 都指向防盗链
```

### 2. 历史泄露的 Cookie 已清理（勿再提交敏感文件）

仓库历史曾包含真实微博 Cookie（`weibospider/cookie.txt`、`.github/cookie.png`），已用 `git filter-branch` 重写历史并 force push。**后续严禁提交任何 Cookie / 密钥 / data.db**。不要假定所有敏感路径均已忽略：提交前检查实际文件清单和忽略规则，特别是截图、备份及服务器残留未跟踪文件。

### 3. 服务器首次部署流程

```bash
# 服务器（root）
sudo useradd -m -s /bin/bash deploy
sudo mkdir -p /opt/weibospider && sudo chown deploy:deploy /opt/weibospider
curl -fsSL https://raw.githubusercontent.com/Banana1995/WeiboSpider/master/install.sh | sudo bash
sudo chown -R 1000:1000 /opt/weibospider/data/   # 容器写库权限
# 服务器 git 上游（重建 git 后必须做）
su - deploy -c 'cd /opt/weibospider && git branch --set-upstream-to=origin/master master'
```

### 4. 服务器日常排查命令

```bash
ssh weibo
cd /opt/weibospider
docker compose ps                 # 容器状态
docker compose logs -f            # 实时日志
docker compose logs --tail 100    # 最近 100 行
docker compose up -d --build      # 手动重建
# 查数据库（服务器无 sqlite3，用 python）
python3 -c "import sqlite3; c=sqlite3.connect('data/data.db'); print(c.execute('SELECT COUNT(*) FROM tweets').fetchone())"
```

### 5. GitHub Actions 排查

```bash
gh run list -R Banana1995/WeiboSpider --limit 5        # 最近运行
gh run view <run_id> -R Banana1995/WeiboSpider --log   # 完整日志
```
- 邮件通知步骤失败会导致整体标红，但**部署本身可能已成功**（看 Deploy via SSH 步骤是否 `✓ 更新成功`）。
- Secrets 在 push 之前才配置时，本次运行会因拿不到值失败，重新 push 即可。

### 6. 图片灯箱（已实现）——点击缩略图看大图

纯前端功能，位于 `weibospider/static/index.html`：

- **CSS**：`.lightbox` 全屏遮罩（`rgba(0,0,0,0.9)`，z-index 10000），`.lb-close` 关闭按钮，`.lb-loading` 加载提示。
- **HTML**：`<div id="lightbox">` 内含 `#lightbox-img` 和 `#lightbox-loading`，位于页面底部（toast 之后）。
- **JS 函数**：
  - `toFullSize(u)`：把 sinaimg URL 的尺寸后缀 `orj960/wap720/mw690/bmiddle/thumbnail` 替换为 `large`（原图，清晰度更高）。
  - `openLightbox(thumbUrl)`：先加载 `large` 原图（经 `proxyImg` 代理），失败自动回退到缩略图，成功则隐藏 loading。
  - `closeLightbox()`：移除 `show` class 并清空 `img src`。
  - 事件：`document` 委托 click（`e.target.closest('.card-images img')`）打开灯箱，从 `src` 中解析 `url=` 参数还原原始图片 URL；keydown Esc 关闭。
- **注意**：缩略图 `src` 是代理地址（`/api/img?url=...`），打开灯箱时必须用 `decodeURIComponent` 从 `url=` 参数还原真实 sinaimg URL 再传给 `openLightbox`。

### 7. 页面"加载中"排查（经验）

**现象**：页面能打开但卡在"加载中"，列表不渲染。

**排查流程**（区分服务端 vs 浏览器端）：
1. 先验证服务端：`curl -s -o /dev/null -w "%{http_code}" http://43.130.247.183:5050/api/tweets` — 200 说明后端正常。
2. 看容器日志：`ssh weibo 'docker compose --project-directory /opt/weibospider logs --tail 50 weibospider'` — 确认抓取/调度正常。
3. 用浏览器 DevTools 检查：Network 里 `/api/tweets` 是否 200；Console 是否有 JS 异常。
4. **常见误判**：`favicon.ico` 的 404 是正常的，与崩溃无关；"加载中"可能只是瞬间状态或浏览器缓存，先强刷（Cmd/Ctrl+Shift+R）再判断。

### 8. 标签页"喔唷，崩溃啦"（已修复）——SSE 全量日志重灌 + O(n²) 前端拼接

**现象**：页面长时间开着后 Chrome 标签页直接崩溃（Aw, Snap），刷新/重开标签页又能用。

**根因**（2026-08-15 修复）：
1. `crawl.log` 无限增长（线上曾达 2.4MB+/2.8 万行；只有手动"全量抓取"会清空，定时增量抓取只追加）。
2. 旧 SSE 端点 `/api/crawl/events` 每次连接/重连都从 `last_log_pos=0` 把**整个文件**重推给浏览器。
3. 前端 `log` 事件处理用 `body.textContent += e.data` 逐行追加 —— **O(n²)** 字符串重建 + 每行强制 reflow，行数越多主线程卡得越久，最终 renderer OOM 崩溃。

**修复方案**：
1. **SSE 改轮询（根治）**：删除 `/api/crawl/events`，前端 `setInterval(pollCrawlStatus, 3000)` 每 3s 轮询 `/api/crawl/status`（该接口返回 `SCHEDULER.status` + `logs` 尾部 200 行）。**不用 SSE 也避免 waitress 线程被长连接占满**（waitress 是同步服务器，每条 SSE 长连接永久占一个 worker 线程，`threads=8` 下开几个标签页就耗尽）。
2. `_make_log_helpers` 每次抓取开始时清空 `crawl.log`，防止无限增长。
3. 前端日志面板用 `body.textContent = data.logs.join('\n')` 整体替换（只在内容变化时写），不再逐行 `+=`。

**排查方法**（同类问题复用）：`curl -N http://IP:5050/api/crawl/events` 数一次连接收到多少字节——旧版会立刻灌入全部历史日志（几 MB），说明连接级日志回放有问题。

## 安全约定

- 永不提交 Cookie / 密码 / 密钥 / 数据库文件。
- 私有信息仅放已核验被忽略且受权限保护的数据目录、服务器 `.env.platform`、环境变量或 GitHub Secrets；不要打印令牌或把它带入浏览器构建。
- 改公开仓库前，先确认 git 历史无敏感内容（`git log --all -p | grep <敏感词>`）。
