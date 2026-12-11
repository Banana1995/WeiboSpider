# 雪球多博主采集与配置区重构设计

日期：2026-12-11

## 背景与目标

1. 目前雪球采集只支持单个 `xq_user_id`（默认 `8790885129`），前端“雪球”标签页也未开放按博主筛选。
2. 当前配置抽屉将微博配置（Cookie、时间范围、监控博主）、雪球配置（Cookie + 单用户 ID）以及跨平台通用配置（定时调度、阿里云 OSS）平铺穿插，且“按博主筛选列表”与“配置监控博主”耦合在配置面板里。

本设计实现：
- 雪球支持配置多位博主，自动/手动增量同步遍历全部博主，新加入博主在下次增量时自动拉取全部历史帖子；同时支持按单个博主触发抓取。
- 微博与雪球列表顶部提供独立的博主筛选条（默认混合按时间倒序展示全部博主，支持一键切换查看单人），按平台独立记忆筛选状态，并展示已知博主昵称。
- 配置抽屉重构为「微博」「雪球」「通用」三个子 Tab，彻底解耦两套平台与通用配置。

## 1. 数据模型与配置接口

### 1.1 配置键与向后兼容
- `config` 表新增 `xq_user_ids`（JSON 字符串数组）。
- 读取辅助函数 `_get_xq_user_ids()`：
  - 若 `config` 表存在 `xq_user_ids`（值不为 `None`），返回清洗去重保序后的列表（允许用户显式清空为 `[]`）。
  - 若 `xq_user_ids` 尚未设置（`None`），兼容回退读取旧键 `xq_user_id`（默认 `'8790885129'`），返回非空单元素列表。
- `GET /api/config`：
  - 返回 `xq_user_ids`（列表）。
  - 保留 `xq_user_id`（取 `xq_user_ids[0]`，列表为空时返回 `''`），保持本机 `weibo-cookie` 工具及历史接口调用兼容。
  - 返回 `authors`：`{"weibo": [...], "xueqiu": [...]}`，每项为 `{"user_id": str, "screen_name": str, "count": int}`，汇总非删除帖子的已知作者最新非空昵称与帖数。
- `POST /api/config`：
  - `xq_user_ids`：接受数组或逗号分隔字符串；每项去除空白、去重保序，并校验为纯数字 UID（否则返回 HTTP 400 与明确错误提示）。写入 `xq_user_ids` 的同时同步更新 `xq_user_id` 为列表首项（空列表写 `''`），并写入 `config / set_xq_user_ids` 操作日志。
  - `xq_user_id`（仅在同请求未提供 `xq_user_ids` 时生效）：兼容既有单值调用，写入 `xq_user_id` 并同步 `xq_user_ids`（非空则为 `[uid]`，空串则为 `[]`）。非空时同样校验纯数字。
  - 仅提交 `xq_cookie` 时只更新 `xq_cookie`，不修改 `xq_user_ids` / `xq_user_id`。

### 1.2 数据库辅助与去重更新
- `TweetDB.get_authors(platform=None)`：从 `tweets` 表统计非删除记录（`deleted=0`）中各 `(platform, user_id)` 的帖数及最新非空 `screen_name`（按 `created_at DESC, crawl_time DESC`）。
- `TweetDB.insert_tweet(item, queue_comment=True)`：
  - 新增可选参数 `queue_comment`（默认 `True`，兼容既有调用与单测）。
  - 仅当 `is_new and queue_comment and item.get('platform') == 'xueqiu'` 时写入 `xueqiu_comment_queue`。
  - `ON CONFLICT(id) DO UPDATE` 同步刷新非空 `screen_name`（`CASE WHEN excluded.screen_name != '' THEN excluded.screen_name ELSE tweets.screen_name END`），避免博主改名后一直停留在旧名。

## 2. 雪球多博主采集、容错与评论队列保护

### 2.1 接口与调度
- `POST /api/crawl/xueqiu` 接受 `{mode: 'full' | 'incremental', user_id?: '...'}`。
- `CrawlScheduler.manual_xueqiu(mode='full', user_id=None)` 与 `_execute_xueqiu_job(mode='full', with_comments=False, user_id=None)` 将 `user_id` 透传至 `_crawl_xueqiu`。
  - 传入 `user_id` 时校验其属于已配置的 `xq_user_ids`，否则返回失败，不触发无关抓取。
  - 未传 `user_id` 时遍历全部已配置的 `xq_user_ids`；若配置为空，返回 `{'status': 'failed', 'error': '未配置雪球监控博主'}`。
  - 单人全量抓取不自动连带评论（`with_comments = (mode == 'incremental')` 维持原规则）。

### 2.2 单博主抓取与检查点
- 抽离 `_crawl_single_xueqiu_user(user_id, cookie, scheduler, mode, max_pages, _log)`：
  - 每位博主独立维护 `xq_timeline_checkpoint_<user_id>`。
  - 若检查点尚未记录，先查 `DB.get_latest_xueqiu_id(user_id=user_id) or ''` 初始化。
  - **新博主首次增量自动拉取全部历史**：当 `mode == 'incremental'` 且检查点为空时，`stop_id = ''`，正常翻页直至 `maxPage` 拉完全部历史帖并建立检查点。
  - **历史回填评论队列保护**：仅当 `mode == 'incremental' and bool(stop_id)`（已有检查点的日常增量）时传 `queue_comment=True`。新博主首次历史回填（`not stop_id`）及手动全量抓取（`mode == 'full'`）传 `queue_comment=False`，防止把多年历史旧帖批量灌入 `xueqiu_comment_queue` 触发雪球风控；该博主最近 48 小时内的新帖仍会被 `get_xueqiu_tweets_for_comment_crawl` 的 48h 窗口自动覆盖，后续增量新帖正常入队。
  - `_xueqiu_to_item(s, fallback_user_id=user_id)` 在上游缺失 `user_id` 时兜底使用当前目标 `user_id`。
  - 仅在某博主全部分页完整结束后推进其检查点；失败或取消时不推进。

### 2.3 多博主遍历与部分失败
- 多位博主顺序抓取，相邻两位之间间隔 2 秒（循环检查取消标志以快速响应取消）。
- 某位博主失败时记录该博主错误信息，继续处理后续博主，不连累其他博主推进各自的检查点。
- 返回结构：
  - 汇总 `stats` 保持 `{'new': total_new, 'updated': total_updated, 'pages': total_pages}`，兼容既有调用方与测试。
  - 顶层附带 `users` 列表，记录每位博主的 `{user_id, status, new, updated, pages, error?}`。
  - 若存在任意失败博主，整体 `status` 返回 `'failed'` 并带汇总 `error`（列出失败博主及原因），按既有每日同步规范不掩盖错误、也不在报错时继续启动评论；已成功博主的新帖保存在 `xueqiu_comment_queue` 中等待下次同步自动补齐评论。
  - 若任务中途被取消，立即返回 `{'status': 'cancelled'}`。

## 3. 前端配置区重构与列表博主筛选条

### 3.1 配置抽屉（方案 A）
- 保留顶部折叠抽屉 `.config-panel`，Header 展示标题与紧凑摘要（微博博主数、雪球博主数、定时开关状态）。
- 展开后拆分为 3 个子 Tab，分别用微博橙（`#e67e22`）、雪球蓝（`#3377aa`）、中性灰（`#64748b`）标识：
  1. **微博**：
     - 微博 Cookie（保留到期时间提示、`#cookie-input`、`saveCookie()`）
     - 微博监控博主（标签展示 `昵称 (UID)` 或 `UID`，保留单人「抓取」与删除、输入框 `#uid-input` 与 `addUid()`；取消点击配置标签筛选列表的旧耦合）
     - 全量抓取时间范围（`#start-date`、`#end-date`，明确说明仅作用于“微博抓取”全量模式）
  2. **雪球**：
     - 雪球 Cookie（保留 `#xq-cookie-status`、`#xq-cookie-input`、`saveXqCookie()`，仅保存 Cookie）
     - 雪球监控博主（标签展示 `昵称 (UID)` 或 `UID`，支持单人「抓取」`triggerXueqiuUser(uid)` 与删除 `removeXqUid(uid)`，输入框 `#xq-uid-input` 与 `addXqUid()`，提示纯数字 UID 及新博主在下次增量时自动拉取历史）
  3. **通用**：
     - 定时调度（保留 `#schedule-enabled`、`saveSchedule()` 及原有固定时段与频率说明文案）
     - 阿里云 OSS（保留全部原有输入框 ID 与 `saveOssConfig()`，标明用于笔记粘贴图片）
- **上下文联动**：当折叠面板由收起变为展开时，若当前主 Tab 为 `xueqiu`，自动切到「雪球」子 Tab；若为 `active` / `trash`，自动切到「微博」子 Tab；其余保持当前选中。

### 3.2 列表顶部独立博主筛选条
- 在 `#cards-container` 上方新增 `#author-filter-bar`，仅在 `active`、`trash`、`xueqiu` 三个列表 Tab 显示。
- 微博（`activeWeiboAuthor`）与雪球（`activeXueqiuAuthor`）各自独立维护筛选状态，切换平台 Tab 互不干扰。
- 选项由「全部」+ 该平台所有**正在监控的博主**与**本地仍有非删除帖子的历史博主**去重合并构成，芯片主文案显示昵称（未抓过时显示 UID），`title` 显示完整 `昵称 (UID) · N 条`。
- `loadTweets()` 统一根据当前 Tab 传入对应的 `user_id` 查询参数；抓取状态由运行变为结束时同步刷新 `loadConfig()`，使新抓博主的昵称及时出现在配置区与筛选条。

## 4. 验证计划
- Python 单元测试（TDD）：覆盖 `TweetDB.get_authors`、`insert_tweet(queue_comment=False)`、`screen_name` 冲突更新、`/api/config` 的 `xq_user_ids`/`xq_user_id` 读写兼容与校验、`_crawl_xueqiu` 多博主遍历/新博主首次全量不塞评论队列/单博主触发/部分失败容错/中途取消、`scheduler.manual_xueqiu(user_id=...)` 以及前端重构结构断言。
- 浏览器联调验收：本地隔离临时 SQLite 库启动 Flask，验证配置抽屉 3 个子 Tab 切换与上下文联动、雪球博主增删与校验、微博与雪球列表独立博主筛选条交互及移动端响应式表现。
