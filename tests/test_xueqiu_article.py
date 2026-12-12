import json
import sys
from pathlib import Path
from urllib.error import HTTPError

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'weibospider'))
import xueqiu_article as xa


def test_needs_full_article_fetch_detects_columns_and_truncated_posts():
    assert xa.needs_full_article_fetch({
        'id': 1, 'is_column': True, 'title': '标题', 'text': '', 'description': '摘要...'
    }) is True
    assert xa.needs_full_article_fetch({
        'id': 2, 'is_column': False, 'title': '有标题但正文空', 'text': '', 'description': '摘要'
    }) is True
    assert xa.needs_full_article_fetch({
        'id': 3, 'is_column': False, 'title': '', 'truncated': True, 'text': '短...', 'description': '短...'
    }) is True
    assert xa.needs_full_article_fetch({
        'id': 4, 'is_column': False, 'title': '', 'truncated': False, 'text': '<p>完整短帖</p>', 'description': '完整短帖'
    }) is False


def test_extract_snowman_status_parses_embedded_json_with_semicolons_and_braces():
    payload = {
        'id': 420719175,
        'title': '测试; {标题}',
        'is_column': True,
        'text': '<p>第一段; 包含{花括号}</p>',
    }
    html = f'<html><script>window.SNOWMAN_STATUS = {json.dumps(payload, ensure_ascii=False)};\nwindow.OTHER = 1;</script></html>'
    parsed = xa.extract_snowman_status(html)
    assert parsed == payload


def test_extract_snowman_status_raises_on_waf_page():
    waf_html = '<!doctype html><meta name="aliyun_waf_aa" content="abc"><script>challenge()</script>'
    with pytest.raises(RuntimeError, match='风控|SNOWMAN_STATUS'):
        xa.extract_snowman_status(waf_html)


def test_sanitize_xueqiu_html_preserves_structure_images_links_and_strips_xss():
    raw = (
        '<p><strong>1. 收益率对比</strong></p>'
        '<p><img class="ke_img" src="//xqimg.imedao.com/abc.jpg!800.jpg" onerror="alert(1)"/></p>'
        '<p><img src="https://evil.example.com/tracker.png"/></p>'
        '<p>查看 <a href="/S/SH501309" class="xq_stock" onclick="steal()">$港股通$</a> '
        '和 <a href="javascript:alert(2)">危险链接</a></p>'
        '<blockquote>引用内容<script>alert(3)</script><style>body{display:none}</style></blockquote>'
        '<ul><li>条目一</li><li>条目二<br/>换行</li></ul>'
    )
    safe_html, images, plain_text = xa.sanitize_xueqiu_html(raw)

    assert '<script' not in safe_html.lower()
    assert '<style' not in safe_html.lower()
    assert 'onerror' not in safe_html.lower()
    assert 'onclick' not in safe_html.lower()
    assert 'javascript:' not in safe_html.lower()
    assert 'evil.example.com' not in safe_html
    assert 'alert(3)' not in safe_html
    assert 'display:none' not in safe_html

    assert '<strong>1. 收益率对比</strong>' in safe_html
    assert 'src="https://xqimg.imedao.com/abc.jpg!800.jpg"' in safe_html
    assert 'class="article-img"' in safe_html
    assert 'href="https://xueqiu.com/S/SH501309"' in safe_html
    assert 'class="xq-stock-link"' in safe_html
    assert 'rel="noopener noreferrer"' in safe_html
    assert '<blockquote>' in safe_html
    assert '<ul><li>条目一</li><li>条目二<br>换行</li></ul>' in safe_html

    assert images == ['https://xqimg.imedao.com/abc.jpg!800.jpg']
    assert '1. 收益率对比' in plain_text
    assert '引用内容' in plain_text
    assert '- 条目一' in plain_text
    assert 'alert(3)' not in plain_text


def test_fetch_xueqiu_article_detail_handles_404_as_article_gone(monkeypatch):
    def fake_urlopen(req, timeout=20):
        raise HTTPError(req.full_url, 404, 'Not Found', hdrs=None, fp=None)

    monkeypatch.setattr('urllib.request.urlopen', fake_urlopen)
    with pytest.raises(xa.ArticleGoneError):
        xa.fetch_xueqiu_article_detail('/7368170779/999', '7368170779', 'cookie', 'UA')
