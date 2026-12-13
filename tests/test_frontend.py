from pathlib import Path


INDEX_HTML = (
    Path(__file__).resolve().parents[1] / 'weibospider' / 'static' / 'index.html'
).read_text(encoding='utf-8')


def test_annotation_input_focus_is_deferred_until_mouseup_finishes():
    assert "sel.removeAllRanges();" in INDEX_HTML
    assert "showAnnotationInput(" in INDEX_HTML
    assert "requestAnimationFrame(() => textarea.focus());" in INDEX_HTML


def test_shift_enter_saves_annotation_while_enter_keeps_default_newline():
    assert "textarea.addEventListener('keydown', e => {" in INDEX_HTML
    assert "if (e.key === 'Enter' && e.shiftKey)" in INDEX_HTML
    assert "e.preventDefault();\n      saveAnnotation();" in INDEX_HTML


def test_incremental_sync_button_exists():
    assert 'id="btn-incremental"' in INDEX_HTML
    assert '增量同步' in INDEX_HTML


def test_ps_tab_exists():
    assert 'data-tab="ps"' in INDEX_HTML
    assert 'PS图' in INDEX_HTML
    assert 'ps-mode' in INDEX_HTML


def test_load_ps_function_exists():
    assert "async function loadPs()" in INDEX_HTML
    assert "fetch('/api/ps')" in INDEX_HTML
    assert "loadPs();" in INDEX_HTML


def test_xueqiu_tab_exists():
    assert 'data-tab="xueqiu"' in INDEX_HTML
    assert '雪球抓取' in INDEX_HTML
    assert 'platform-badge' in INDEX_HTML


def test_xueqiu_functions_exist():
    assert "async function triggerXueqiu(mode)" in INDEX_HTML
    assert "async function saveXqCookie()" in INDEX_HTML
    assert "fetch('/api/crawl/xueqiu'" in INDEX_HTML
    assert "fetch(`/api/tweets?page=${currentPage}&per_page=${perPage}&deleted=${deleted}&platform=${platform}${uidParam}`)" in INDEX_HTML
    assert "xqimg.imedao.com" in INDEX_HTML


def test_xueqiu_comments_button_exists():
    assert 'id="btn-xueqiu-comments"' in INDEX_HTML
    assert '雪球评论' in INDEX_HTML
    assert "async function triggerXueqiuComments(mode)" in INDEX_HTML
    assert "fetch('/api/crawl/xueqiu-comments'" in INDEX_HTML
    assert "data.xueqiu_comment" in INDEX_HTML


def test_comment_images_rendered():
    assert 'c.pic_urls' in INDEX_HTML
    assert 's.pic_urls' in INDEX_HTML
    assert 'class="comment-pic"' in INDEX_HTML
    assert 'comment-images' in INDEX_HTML
    assert 'openLightboxFromComment' in INDEX_HTML


def test_comment_short_links_resolve_to_image_preview():
    assert '<span class="comment-content">' in INDEX_HTML
    start = INDEX_HTML.index('function linkifyWeiboImages(')
    end = INDEX_HTML.index('function renderCard(', start)
    assert '.comment-content' in INDEX_HTML[start:end]
    # Every path that renders comments (open, crawl, search locate) resolves links.
    assert INDEX_HTML.count('linkifyWeiboImages(inner);') >= 3


def test_xqimg_fullsize_uses_raw():
    assert r"!thumb\.jpg" in INDEX_HTML
    assert "!raw.jpg" in INDEX_HTML
    assert "xqimg.imedao.com" in INDEX_HTML


def test_schedule_config_inputs_exist():
    assert 'id="schedule-enabled"' in INDEX_HTML
    # window/interval are fixed in code now; the old editable inputs are gone
    assert 'id="schedule-start-hour"' not in INDEX_HTML
    assert 'id="schedule-end-hour"' not in INDEX_HTML
    assert 'id="tweet-interval-minutes"' not in INDEX_HTML
    assert 'id="comment-interval-minutes"' not in INDEX_HTML
    assert '北京时间 7:00 – 22:00' in INDEX_HTML
    assert '62 分钟' in INDEX_HTML
    assert '47 分钟' in INDEX_HTML


def test_trigger_incremental_function_exists():
    assert "async function triggerIncremental(cookieSaved = false)" in INDEX_HTML
    assert "fetch('/api/crawl/incremental'" in INDEX_HTML


def test_sse_handles_dual_status():
    assert "data.tweet" in INDEX_HTML
    assert "data.comment" in INDEX_HTML


def test_tweet_row_uses_relative_positioning():
    assert '.tweet-row { position: relative; }' in INDEX_HTML


def test_tweet_card_has_no_max_width():
    assert 'max-width: 680px' not in INDEX_HTML


def test_annotation_panel_absolute_positioned():
    assert 'position: absolute' in INDEX_HTML
    assert 'left: 100%' in INDEX_HTML


def test_annotation_panel_max_height():
    assert 'max-height: 400px' in INDEX_HTML


def test_empty_annotation_panel_hidden():
    assert '.annotation-panel:empty { display: none; }' in INDEX_HTML


def test_narrow_screen_hides_panel_by_default():
    assert '@media (max-width: 1399px)' in INDEX_HTML
    assert '.annotation-panel { display: none; }' in INDEX_HTML


def test_popover_open_class_exists():
    assert '.annotation-panel.popover-open' in INDEX_HTML
    assert 'z-index: 100' in INDEX_HTML


def test_highlight_click_handles_narrow_screen():
    assert "function isNarrowScreen()" in INDEX_HTML
    assert "matchMedia('(max-width: 1399px)')" in INDEX_HTML


def test_toggle_popover_function_exists():
    assert "function togglePopover(tweetId, annId)" in INDEX_HTML


def test_close_all_popovers_function_exists():
    assert "function closeAllPopovers()" in INDEX_HTML


def test_clear_popover_state_on_resize():
    assert "addEventListener('resize'" in INDEX_HTML


def test_popover_tracks_annotation_id_for_switching():
    assert 'panel.dataset.popoverAnnId === annId' in INDEX_HTML
    assert 'delete panel.dataset.popoverAnnId' in INDEX_HTML


def test_adjust_row_height_prevents_overlap():
    assert 'function adjustRowHeight(tweetId)' in INDEX_HTML
    assert 'row.style.minHeight' in INDEX_HTML


def test_adjust_row_height_called_after_render():
    assert 'adjustRowHeight(tweetId);' in INDEX_HTML


def test_resize_clears_min_height_on_narrow():
    assert "row.style.minHeight = ''" in INDEX_HTML


def test_get_offset_uses_tree_walker_not_range():
    assert 'document.createTreeWalker(fieldEl, NodeFilter.SHOW_TEXT)' in INDEX_HTML
    assert 'range.toString().length' not in INDEX_HTML


def test_handle_selection_accounts_for_leading_whitespace():
    assert 'leadingTrim' in INDEX_HTML
    assert 'trailingTrim' in INDEX_HTML
    assert 'trimStart()' in INDEX_HTML
    assert 'trimEnd()' in INDEX_HTML


def test_pending_annotation_highlights_before_showing_input():
    create_start = INDEX_HTML.index('async function createPendingAnnotation(')
    create_end = INDEX_HTML.index('\nfunction findFieldElement(', create_start)
    create_body = INDEX_HTML[create_start:create_end]

    assert "await loadAnnotationHighlights(tweetId);" in create_body
    assert create_body.index("await loadAnnotationHighlights(tweetId);") < create_body.index("showAnnotationInput(")


def test_pending_annotation_creation_does_not_reload_panel():
    create_start = INDEX_HTML.index('async function createPendingAnnotation(')
    create_end = INDEX_HTML.index('\nfunction findFieldElement(', create_start)
    create_body = INDEX_HTML[create_start:create_end]

    assert "loadAnnotations(tweetId)" not in create_body


def test_pending_highlight_preserves_existing_highlights():
    assert "async function loadAnnotationHighlights(tweetId)" in INDEX_HTML
    assert "applyHighlights(tweetId, anns);" in INDEX_HTML
    assert "function applyHighlights(tweetId, anns)" in INDEX_HTML
    assert "clearExisting" not in INDEX_HTML


def test_card_shows_three_metrics_and_keeps_manual_crawl_inside_comments():
    assert '已抓评论' not in INDEX_HTML
    actions = INDEX_HTML.split('<div class="card-actions">', 1)[1].split('</div>', 1)[0]
    assert actions.index('comments-toggle') < actions.index('转发') < actions.index('赞')
    assert '抓取评论' not in actions
    assert '抓取评论' in INDEX_HTML.split('<div class="comments-box"', 1)[1].split('comments-box-inner', 1)[0]


def test_comment_count_label_does_not_split_comments_and_replies():
    start = INDEX_HTML.index("function commentCountLabel(")
    end = INDEX_HTML.index("\n}", start)
    body = INDEX_HTML[start:end]
    assert "评论 " in body
    assert "t.comments_count" in body and "xueqiu" in body
    assert "comment_counts?.total" in body
    assert "replies" not in body
    assert "回复" not in body


def test_render_card_does_not_embed_comments_inline():
    card_start = INDEX_HTML.index("function renderCard(t, container)")
    card_end = INDEX_HTML.index("function toggleComments", card_start)
    card_body = INDEX_HTML[card_start:card_end]
    assert "comments.map(c => renderComment(c)).join('')" not in card_body


def test_toggle_comments_lazy_loads():
    toggle_start = INDEX_HTML.index("function toggleComments(")
    toggle_end = INDEX_HTML.index("async function crawlComments", toggle_start)
    toggle_body = INDEX_HTML[toggle_start:toggle_end]
    assert "fetch(`/api/tweets/${id}`)" in toggle_body
    assert "renderComment" in toggle_body


def test_cookie_expired_modal_exists():
    assert 'id="cookie-modal"' in INDEX_HTML
    assert 'cookie-modal-input' in INDEX_HTML
    assert '保存并重试' in INDEX_HTML
    assert '稍后再说' in INDEX_HTML


def test_poll_checks_cookie_expired():
    poll_start = INDEX_HTML.index("async function pollCrawlStatus()")
    next_fn = INDEX_HTML.find("function ", poll_start + 10)
    poll_body = INDEX_HTML[poll_start:next_fn if next_fn != -1 else len(INDEX_HTML)]
    assert "cookie_expired" in poll_body
    assert "Cookie 已过期" in poll_body


def test_cookie_modal_save_function_exists():
    assert "function showCookieModal(" in INDEX_HTML
    assert "function dismissCookieModal(" in INDEX_HTML
    assert "async function saveCookieFromModal(" in INDEX_HTML
    assert "fetch('/api/config'" in INDEX_HTML


def test_annotation_comment_preserves_newlines():
    comment_css = INDEX_HTML[INDEX_HTML.index('.annotation-comment {'):]
    assert 'white-space: pre-wrap' in comment_css
    selected_css = INDEX_HTML[INDEX_HTML.index('.annotation-selected-text {'):]
    assert 'white-space: pre-wrap' in selected_css


def test_oss_config_section_exists():
    assert '阿里云 OSS' in INDEX_HTML
    assert 'id="oss-access-key-id"' in INDEX_HTML
    assert 'id="oss-access-key-secret"' in INDEX_HTML
    assert 'id="oss-bucket"' in INDEX_HTML
    assert 'id="oss-endpoint"' in INDEX_HTML
    assert 'id="oss-url-prefix"' in INDEX_HTML
    assert 'async function saveOssConfig()' in INDEX_HTML


def test_paste_image_handler_exists():
    assert "addEventListener('paste'" in INDEX_HTML
    assert 'clipboardData' in INDEX_HTML
    assert 'getAsFile()' in INDEX_HTML
    assert 'uploadAnnotationImage' in INDEX_HTML
    assert "fetch('/api/upload'" in INDEX_HTML
    assert 'insertAtCursor' in INDEX_HTML
    assert '![图片](' in INDEX_HTML


def test_markdown_image_parser_exists():
    assert 'function parseMarkdownImages(' in INDEX_HTML
    assert 'annotation-comment-images' in INDEX_HTML
    assert 'annotation-comment-img' in INDEX_HTML
    assert 'openLightbox(this.src)' in INDEX_HTML


def test_edit_annotation_fetches_raw_comment():
    edit_start = INDEX_HTML.index('async function editAnnotation(')
    edit_end = INDEX_HTML.index('async function saveAnnotationEdit(', edit_start)
    edit_body = INDEX_HTML[edit_start:edit_end]
    assert '`/api/annotations/${annId}`' in edit_body


def test_notes_tab_exists():
    assert 'data-tab="notes"' in INDEX_HTML
    assert '>收藏与笔记</button>' in INDEX_HTML


def test_notes_tab_after_ps_tab():
    ps_idx = INDEX_HTML.index('data-tab="ps"')
    notes_idx = INDEX_HTML.index('data-tab="notes"')
    assert notes_idx > ps_idx


def test_load_notes_function_exists():
    assert 'async function loadNotes()' in INDEX_HTML
    assert "fetch('/api/notes?' + params.toString())" in INDEX_HTML
    assert 'loadNotes();' in INDEX_HTML


def test_switch_tab_handles_notes():
    assert "isNotes = tab === 'notes'" in INDEX_HTML
    assert "isNotes" in INDEX_HTML


def test_notes_uses_ps_mode():
    notes_start = INDEX_HTML.index("isNotes = tab === 'notes'")
    notes_end = INDEX_HTML.index('function loadPs', notes_start)
    notes_body = INDEX_HTML[notes_start:notes_end]
    assert 'ps-mode' in notes_body


def test_edit_annotation_textarea_binds_paste_handler():
    edit_start = INDEX_HTML.index('async function editAnnotation(')
    edit_end = INDEX_HTML.index('async function saveAnnotationEdit(', edit_start)
    edit_body = INDEX_HTML[edit_start:edit_end]
    assert 'bindAnnotationImagePaste' in edit_body


def test_create_annotation_textarea_binds_shared_paste_handler():
    show_start = INDEX_HTML.index('function showAnnotationInput(')
    show_end = INDEX_HTML.index('function bindAnnotationImagePaste', show_start)
    show_body = INDEX_HTML[show_start:show_end]
    assert 'bindAnnotationImagePaste' in show_body
    assert "addEventListener('paste'" not in show_body


class TestSearchUI:
    def test_search_input_exists(self):
        assert 'id="search-input"' in INDEX_HTML

    def test_search_tab_exists(self):
        assert 'data-tab="search"' in INDEX_HTML
        assert 'id="search-view"' in INDEX_HTML

    def test_calls_search_api(self):
        assert '/api/search?' in INDEX_HTML

    def test_mark_style_defined(self):
        assert 'mark {' in INDEX_HTML or '.search-hl mark' in INDEX_HTML

    def test_enter_key_triggers_search(self):
        assert 'doSearch' in INDEX_HTML

    def test_render_card_accepts_container_arg(self):
        assert 'function renderCard(t, container) {' in INDEX_HTML
        assert "container = container || $('cards-container');" in INDEX_HTML

    def test_search_reuses_render_card(self):
        """Search results must reuse renderCard so styling/notes panel match."""
        start = INDEX_HTML.index('function renderSearchResults(')
        end = INDEX_HTML.index('function renderSearchPager(')
        body = INDEX_HTML[start:end]
        assert 'renderCard(r, box)' in body
        assert '<div class="card"><div class="card-body">' not in body
        assert 'search-hits' in body
        assert 'search-hit-item' in body
        assert 'h.highlight' in body

    def test_search_renders_aggregated_hits(self):
        """Backend aggregates per tweet; frontend must iterate r.hits."""
        start = INDEX_HTML.index('function renderSearchResults(')
        end = INDEX_HTML.index('function renderSearchPager(')
        body = INDEX_HTML[start:end]
        assert '(r.hits || [])' in body
        assert 'h.source_type' in body

    def test_comment_hit_is_clickable_to_locate(self):
        start = INDEX_HTML.index('function renderSearchResults(')
        end = INDEX_HTML.index('function renderSearchPager(')
        body = INDEX_HTML[start:end]
        assert 'locateComment(r.id, h.doc_id)' in body
        assert 'data-doc-id' in body
        assert "h.source_type === 'comment'" in body

    def test_locate_comment_function_exists(self):
        assert 'async function locateComment(tweetId, docId)' in INDEX_HTML
        assert 'scrollIntoView' in INDEX_HTML
        assert '.comment-locate-flash' in INDEX_HTML

    def test_comment_dom_has_cid_anchor(self):
        assert 'data-cid="${c.id}"' in INDEX_HTML
        assert 'data-cid="${s.id}"' in INDEX_HTML

    def test_collapse_id_uses_comment_id_not_underscore_id(self):
        """Pre-existing bug: c._id is undefined; must be c.id."""
        assert "'subs-' + c._id" not in INDEX_HTML
        assert "'subs-' + c.id" in INDEX_HTML

    def test_card_uses_content_hl_when_present(self):
        assert 't.content_hl ? t.content_hl : esc(t.content)' in INDEX_HTML

    def test_retweet_uses_retweet_content_hl(self):
        assert 't.retweet_content_hl ? t.retweet_content_hl : esc(t.retweet_content)' in INDEX_HTML

    def test_annotation_hit_shows_highlight_not_clickable(self):
        """Annotation hits render highlight text but are NOT clickable."""
        start = INDEX_HTML.index('function renderSearchResults(')
        end = INDEX_HTML.index('function renderSearchPager(')
        body = INDEX_HTML[start:end]
        assert "h.source_type !== 'tweet'" in body  # highlight shown for comment+annotation

    def test_search_view_inside_app_container(self):
        """search-view must live inside #app so cards get the same width
        as the normal list, otherwise the floating notes panel overflows."""
        app_start = INDEX_HTML.index('<div id="app">')
        sv = INDEX_HTML.index('<div id="search-view"')
        cards = INDEX_HTML.index('<div id="cards-container">')
        assert app_start < cards < sv

    def test_entering_search_clears_main_list(self):
        """The hidden main list holds duplicate annotation-panel-<id> ids;
        it must be cleared so search cards' notes panels resolve correctly."""
        start = INDEX_HTML.index('function switchTab(')
        end = INDEX_HTML.index('async function loadPs()')
        body = INDEX_HTML[start:end]
        assert "} else if (isSearch) {" in body
        idx = body.index('} else if (isSearch) {')
        branch = body[idx:body.index('} else if (isPs)', idx)]
        assert "$('cards-container').innerHTML = '';" in branch


class TestConfigPanelRefactorAndAuthorFilter:
    def test_config_panel_has_three_decoupled_subtabs_and_panes(self):
        assert 'id="config-summary"' in INDEX_HTML
        for name in ('weibo', 'xueqiu', 'general'):
            assert f'data-config-tab="{name}"' in INDEX_HTML
            assert f'id="config-pane-{name}"' in INDEX_HTML
        assert 'function switchConfigTab(' in INDEX_HTML

    def test_each_setting_lives_in_its_own_platform_pane(self):
        wb_start = INDEX_HTML.index('id="config-pane-weibo"')
        xq_start = INDEX_HTML.index('id="config-pane-xueqiu"')
        gen_start = INDEX_HTML.index('id="config-pane-general"')
        gen_end = INDEX_HTML.index('id="author-filter-bar"')

        wb_pane = INDEX_HTML[wb_start:xq_start]
        xq_pane = INDEX_HTML[xq_start:gen_start]
        gen_pane = INDEX_HTML[gen_start:gen_end]

        assert 'id="cookie-input"' in wb_pane
        assert 'id="uid-list"' in wb_pane
        assert 'id="start-date"' in wb_pane
        assert 'id="xq-cookie-input"' not in wb_pane

        assert 'id="xq-cookie-input"' in xq_pane
        assert 'id="xq-uid-list"' in xq_pane
        assert 'id="xq-uid-input"' in xq_pane
        assert 'id="xq-user-id-input"' not in INDEX_HTML

        assert 'id="schedule-enabled"' in gen_pane
        assert 'id="oss-access-key-id"' in gen_pane
        assert 'id="start-date"' not in gen_pane

    def test_xueqiu_multi_author_management_functions_exist(self):
        assert 'async function addXqUid()' in INDEX_HTML
        assert 'async function removeXqUid(' in INDEX_HTML
        assert 'async function saveXqUids()' in INDEX_HTML
        assert 'async function triggerXueqiuUser(' in INDEX_HTML

    def test_standalone_author_filter_bar_supports_weibo_and_xueqiu_independently(self):
        assert 'id="author-filter-bar"' in INDEX_HTML
        assert 'let activeWeiboAuthor =' in INDEX_HTML
        assert 'let activeXueqiuAuthor =' in INDEX_HTML
        assert 'function renderAuthorFilterBar()' in INDEX_HTML
        load_start = INDEX_HTML.index('async function loadTweets()')
        load_end = INDEX_HTML.index('function renderCard(', load_start)
        load_body = INDEX_HTML[load_start:load_end]
        assert 'activeXueqiuAuthor' in load_body
        assert 'activeWeiboAuthor' in load_body
        assert '!isXq && activeUserFilter' not in load_body

    def test_config_drawer_aligns_subtab_with_active_main_tab_on_open(self):
        start = INDEX_HTML.index('function toggleConfigPanel()')
        end = INDEX_HTML.index('function exportPDF()', start)
        body = INDEX_HTML[start:end]
        assert "currentTab === 'xueqiu'" in body
        assert "switchConfigTab(" in body


class TestXueqiuLongArticleAndCommentBackfillUI:
    def test_long_article_card_and_dual_reading_functions_exist(self):
        assert 'card-article' in INDEX_HTML
        assert 'article-title' in INDEX_HTML
        assert 'article-prose' in INDEX_HTML
        assert '雪球 · 长文' in INDEX_HTML
        assert 'function renderArticleHtml(' in INDEX_HTML
        assert 'function toggleArticleExpand(' in INDEX_HTML
        assert 'function openArticleReader(' in INDEX_HTML
        assert 'function closeArticleReader(' in INDEX_HTML

    def test_article_reader_modal_has_prose_and_comments_section(self):
        assert 'id="article-reader-overlay"' in INDEX_HTML
        assert 'id="reader-body"' in INDEX_HTML
        assert 'id="reader-comments-list"' in INDEX_HTML
        assert 'async function crawlReaderComments(' in INDEX_HTML

    def test_xueqiu_blogger_tag_has_missing_comment_backfill_action(self):
        assert 'async function triggerXueqiuCommentsUser(' in INDEX_HTML
        assert "runXueqiuComments('missing', userId)" in INDEX_HTML
        assert '补评论' in INDEX_HTML

    def test_scroll_to_highlight_auto_expands_collapsed_article(self):
        start = INDEX_HTML.index('function scrollToHighlight(')
        end = INDEX_HTML.index('function ', start + 25)
        body = INDEX_HTML[start:end]
        assert 'expandArticleCard(' in body
