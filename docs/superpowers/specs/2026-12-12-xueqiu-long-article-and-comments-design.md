# 雪球长文全文采集、深度展示与评论补抓设计

日期：2026-12-12

## 问题背景

1. `user_timeline.json` 对雪球专栏长文（`is_column: true` 或带 `title` 且 `text` 为空）只返回约 150–250 字截断摘要（`description`），丢失全文和行内插图。
2. 长文与短帖目前共用一套纯文本渲染，缺少标题层级、段落与引用排版、行内原位插图以及信息流折叠与专注阅读体验。
3. 单博主全量抓取（`mode=full`）未联动抓取评论；工具栏「雪球评论」仅抓 PS 图帖子，导致非 PS 图博主的文章与帖子评论长期为 0。

## 1. 长文全文解析与安全 HTML 清洗（`weibospider/xueqiu_article.py`）

- **长文/截断识别** `needs_full_article_fetch(status)`：
  - `is_column` 为真，或 `truncated` 为真，或有非空 `title` 且 `text` 为空/短于 `description`，或 `text` 为空但 `description` 非空。
- **详情页抓取** `fetch_xueqiu_article_detail(target, user_id, cookie, ua)`：
  - 请求 `https://xueqiu.com{target}`（缺省回退 `/{user_id}/{id}`），使用 `json.JSONDecoder().raw_decode` 解析 `window.SNOWMAN_STATUS`。
  - 识别阿里云 WAF / 缺失 `SNOWMAN_STATUS` 并显式报错；HTTP 404/410 抛出独立 `ArticleGoneError`（允许历史已删文章降级保留摘要而不卡死整轮回填）。
- **严格白名单 HTML 清洗** `sanitize_xueqiu_html(raw_html)`：
  - 基于标准库 `HTMLParser`，返回 `(safe_html, image_urls, plain_text)`。
  - 仅允许结构与排版标签：`p`, `h1`–`h6`, `blockquote`, `ul`, `ol`, `li`, `pre`, `hr`, `table`, `thead`, `tbody`, `tr`, `th`, `td`, `figure`, `figcaption`, `strong`, `b`, `em`, `i`, `u`, `s`, `del`, `code`, `sub`, `sup`, `br`, `a`, `img`。
  - 丢弃 `script`, `style`, `iframe`, `object`, `embed`, `svg`, `noscript`, `form` 及其内部内容，丢弃所有事件处理器和 `style`。
  - `img` 仅允许可信雪球图片域（`xqimg.imedao.com`, `img.xueqiu.com`, `xueqiu.com`, `assets.imedao.com`），规范化协议为 `https://`，记录原始 `image_urls` 并输出安全 `<img class="article-img" src="...">`（前端渲染时统一走 `/api/img` 代理与灯箱放大）。
  - `a` 仅允许 `http://` / `https://`（相对路径自动补 `https://xueqiu.com`），强制 `target="_blank" rel="noopener noreferrer"`，保留 `xq_stock` 为 `class="xq-stock-link"`。

## 2. 数据库结构扩展（`weibospider/db.py`）

- `tweets` 表通过安全 `ALTER TABLE` 新增 4 列：
  - `title TEXT DEFAULT ''`
  - `content_html TEXT DEFAULT ''`
  - `is_article INTEGER DEFAULT 0`
  - `comment_crawled_at INTEGER DEFAULT 0`
- `insert_tweet(item, queue_comment=True)` 冲突更新规则：
  - 非空 `title`、`content_html` 更新；`is_article=1` 保留；
  - 已有完整长文时拒绝被更短的 `...` 摘要覆盖；
  - `pic_num > 0` 时更新 `pic_urls` / `pic_num`。
- `has_full_xueqiu_article(tweet_id)`：判断该帖是否已有完整 `content_html`，用于全量重抓/中断续抓跳过重复请求详情页。
- `batch_insert_comments(items, xueqiu_tweet_id=None)`：当传入 `xueqiu_tweet_id` 时，在同一事务中出队 `xueqiu_comment_queue` 并写入 `tweets.comment_crawled_at = int(time.time())`（即使上游有效返回 0 条评论也会标记已抓，防止断点续抓死循环）。
- `get_xueqiu_tweets_for_comment_crawl(ps_only=True, incremental=False, user_id=None, missing_only=False)`：
  - 支持按 `user_id` 过滤；
  - `missing_only=True` 仅选 `COALESCE(comments_count, 0) > 0 AND COALESCE(comment_crawled_at, 0) = 0 AND NOT EXISTS (SELECT 1 FROM comments c WHERE c.tweet_id = tweets.id)`，按 `created_at DESC` 排序。

## 3. 采集与评论补抓流水线（`weibospider/app.py` + `scheduler.py`）

- `_crawl_single_xueqiu_user`：
  - 对需要全文的帖子，先检查 `DB.has_full_xueqiu_article(tweet_id)`；尚未缓存全文时请求详情页（间隔 0.8s，响应取消标志），写入完整 `title`、`content`（标题+纯文本全文，供 FTS5 全文检索/笔记搜索/PDF 导出）、`content_html`、`is_article=1` 和合并后的 `pic_urls`。
  - 遇到 404/410 记录告警并降级存摘要；遇到网络/WAF 异常重试一次仍失败则中止本博主并保持旧检查点不推进。
- `CrawlScheduler.manual_xueqiu(mode='full', user_id=None)`：
  - `mode == 'incremental'`：保持原有帖子→评论（`mode='incremental'`）流程。
  - `mode == 'full' and user_id`：单博主全量抓完帖子与长文全文后，自动接力执行该博主的 `missing` 评论补抓。若因长文详情失败而中断，仍为该博主已入库的帖子补评论，帖子任务保留失败状态且不推进检查点。取消、时间线或写库失败不启动补抓。
  - `mode == 'full' and user_id is None`：全员全量只抓帖子与长文，不自动启动全库评论抓取。
- `POST /api/crawl/xueqiu-comments` 与 `CrawlScheduler.manual_xueqiu_comments(mode='ps', user_id=None)`：
  - `mode='missing'` 需指定 `user_id`，可选正整数 `limit` 限制本次补抓的帖子数。例如 `{"mode":"missing","user_id":"42","limit":100}` 只取该博主最新的 100 篇符合补抓条件的帖子，下次继续跳过已成功处理的帖子。
  - `_crawl_xueqiu_comments` 在 `missing` 模式连续 5 帖失败时触发熔断中止，避免持续撞击风控；单帖手动抓评论成功后同样更新 `comment_crawled_at`。

## 4. 雪球长文双阅读模式与评论入口（`weibospider/static/index.html`）

- 卡片底栏只显示「评论、转发、赞」。雪球评论数取时间线原帖的 `reply_count`，展开或刷新热评不以本地条数覆盖原帖计数。点「评论」可展开列表并手动抓取。
- **长文卡片（`is_article && content_html`）**：
  - 徽章区分 `雪球 · 长文`，显示估算字数与阅读分钟数、插图张数及可点击「雪球原文」外链。
  - 独立醒目标题区 `.article-title`，正文 `.article-prose` 放入完整净化富文本（图片自动走 `/api/img` 代理、点击进灯箱，支持 `!800.jpg` 与 `!thumb.jpg` 升级原图 `!raw.jpg`），默认通过 CSS `max-height` + 渐隐遮罩预览前约 3–4 段，确保 `TreeWalker` 划线笔记字符偏移 100% 稳定。
  - 卡片底部提供 **「展开全文 / 收起全文」**（原位展开并直接支持划线做笔记，点击笔记高亮跳转时若处于折叠态自动展开）与 **「阅读模式」**（打开专注阅读弹窗）。
  - 仅在长文底部补充展示未内嵌在正文里的图片，避免行内插图与底部九宫格重复。
- **沉浸阅读模式弹窗（`#article-reader-overlay`）**：
  - 居中 680px 舒适阅读栏宽、16px 清晰正文与 1.85 行高、突出小标题/加粗/引用/列表/股票标签与原位大图灯箱。
  - 顶部吸顶栏提供标题、作者时间、原文链接、与卡片同步的收藏按钮与关闭按钮（支持 Esc 和遮罩关闭）。
  - 文末自动加载并展示最热评论区（含楼中楼子回复），支持在弹窗内直接点击「刷新/抓取评论」。
- **配置区单博主操作**：
  - 每个雪球博主标签提供「抓取」（全量拉文章全文 + 补抓评论）与「补评论」（仅断点补抓缺失评论）。
