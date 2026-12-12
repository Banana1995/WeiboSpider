"""Xueqiu long-article detection, detail-page parsing, and strict HTML sanitization."""
import html
from html.parser import HTMLParser
import json
import re
import time
import urllib.error
import urllib.parse
import urllib.request


ALLOWED_IMAGE_HOSTS = {
    'xqimg.imedao.com',
    'img.xueqiu.com',
    'xueqiu.com',
    'www.xueqiu.com',
    'assets.imedao.com',
}

_VOID_TAGS = {'br', 'hr', 'img'}
_BLOCK_TAGS = {
    'p', 'div', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
    'blockquote', 'ul', 'ol', 'li', 'pre', 'hr',
    'table', 'thead', 'tbody', 'tr', 'th', 'td',
    'figure', 'figcaption',
}
_INLINE_TAGS = {
    'strong', 'b', 'em', 'i', 'u', 's', 'del',
    'code', 'sub', 'sup', 'br', 'a', 'img',
}
_ALLOWED_TAGS = _BLOCK_TAGS | _INLINE_TAGS
_DROP_CONTENT_TAGS = {
    'script', 'style', 'iframe', 'object', 'embed',
    'svg', 'noscript', 'form', 'textarea', 'select', 'button',
}


class ArticleGoneError(RuntimeError):
    """Raised when an archived Xueqiu article returns HTTP 404 or 410."""


def is_xueqiu_article(status):
    """Return True if a Xueqiu status represents a column / titled long article."""
    if not isinstance(status, dict):
        return False
    return bool(status.get('is_column') or (status.get('title') or '').strip())


def needs_full_article_fetch(status):
    """Return True when user_timeline.json likely truncated this status's full body."""
    if not isinstance(status, dict):
        return False
    text = (status.get('text') or '').strip()
    desc = (status.get('description') or '').strip()
    title = (status.get('title') or '').strip()
    if status.get('is_column'):
        return True
    if status.get('truncated'):
        return True
    if title and (not text or len(text) < len(desc)):
        return True
    if not text and desc:
        return True
    return False


def extract_snowman_status(html_body):
    """Extract the embedded `window.SNOWMAN_STATUS = {...}` dict from an article page."""
    if not html_body or not isinstance(html_body, str):
        raise RuntimeError('雪球文章详情页为空')
    if 'aliyun_waf' in html_body:
        raise RuntimeError('雪球文章详情页触发风控拦截')
    marker = 'window.SNOWMAN_STATUS'
    idx = html_body.find(marker)
    if idx == -1:
        raise RuntimeError('雪球文章详情页缺少 SNOWMAN_STATUS 数据')
    eq_idx = html_body.find('=', idx + len(marker))
    brace_idx = html_body.find('{', eq_idx if eq_idx != -1 else idx)
    if brace_idx == -1:
        raise RuntimeError('雪球文章详情页 SNOWMAN_STATUS 格式异常')
    decoder = json.JSONDecoder()
    try:
        parsed, _ = decoder.raw_decode(html_body, brace_idx)
    except (ValueError, TypeError) as e:
        raise RuntimeError(f'雪球文章详情页 JSON 解析失败: {e}') from e
    if not isinstance(parsed, dict):
        raise RuntimeError('雪球文章详情页数据非对象')
    return parsed


def _normalize_image_url(src):
    if not src:
        return ''
    src = src.strip()
    if src.startswith('//'):
        src = 'https:' + src
    try:
        parsed = urllib.parse.urlparse(src)
    except ValueError:
        return ''
    if parsed.scheme not in ('http', 'https'):
        return ''
    host = (parsed.hostname or '').lower()
    if host not in ALLOWED_IMAGE_HOSTS:
        return ''
    if parsed.scheme == 'http':
        parsed = parsed._replace(scheme='https')
    return urllib.parse.urlunparse(parsed)


def _normalize_link_url(href):
    if not href:
        return ''
    href = href.strip()
    if href.startswith('/'):
        href = 'https://xueqiu.com' + href
    try:
        parsed = urllib.parse.urlparse(href)
    except ValueError:
        return ''
    if parsed.scheme not in ('http', 'https') or not parsed.netloc:
        return ''
    return urllib.parse.urlunparse(parsed)


class _XueqiuHtmlSanitizer(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.parts = []
        self.plain_parts = []
        self.images = []
        self._seen_images = set()
        self._drop_depth = 0
        self._open_stack = []

    def handle_starttag(self, tag, attrs):
        tag = tag.lower()
        if tag in _DROP_CONTENT_TAGS:
            self._drop_depth += 1
            return
        if self._drop_depth > 0:
            return
        attr_map = {k.lower(): (v or '') for k, v in attrs}

        if tag == 'br':
            self.parts.append('<br>')
            self.plain_parts.append('\n')
            return
        if tag == 'hr':
            self.parts.append('<hr>')
            self.plain_parts.append('\n')
            return
        if tag == 'img':
            src = _normalize_image_url(attr_map.get('src') or attr_map.get('data-src') or '')
            if src:
                if src not in self._seen_images:
                    self._seen_images.add(src)
                    self.images.append(src)
                self.parts.append(f'<img class="article-img" src="{html.escape(src, quote=True)}" alt="">')
            return
        if tag == 'li':
            self.plain_parts.append('- ')
        if tag not in _ALLOWED_TAGS:
            return
        if tag == 'a':
            href = _normalize_link_url(attr_map.get('href', ''))
            if not href:
                return
            classes = (attr_map.get('class') or '').split()
            cls_attr = ' class="xq-stock-link"' if 'xq_stock' in classes else ''
            self.parts.append(
                f'<a{cls_attr} href="{html.escape(href, quote=True)}" '
                f'target="_blank" rel="noopener noreferrer">'
            )
            self._open_stack.append('a')
            return

        self.parts.append(f'<{tag}>')
        self._open_stack.append(tag)

    def handle_endtag(self, tag):
        tag = tag.lower()
        if tag in _DROP_CONTENT_TAGS:
            if self._drop_depth > 0:
                self._drop_depth -= 1
            return
        if self._drop_depth > 0:
            return
        if tag in {'p', 'div', 'li', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'blockquote', 'tr', 'pre', 'figcaption'}:
            self.plain_parts.append('\n')
        if tag not in _ALLOWED_TAGS or tag in _VOID_TAGS:
            return
        if tag in self._open_stack:
            while self._open_stack:
                top = self._open_stack.pop()
                self.parts.append(f'</{top}>')
                if top == tag:
                    break

    def handle_data(self, data):
        if self._drop_depth > 0 or not data:
            return
        cleaned = data.replace('\xa0', ' ')
        self.parts.append(html.escape(cleaned, quote=False))
        self.plain_parts.append(cleaned)

    def finish(self):
        while self._open_stack:
            top = self._open_stack.pop()
            self.parts.append(f'</{top}>')
        safe_html = ''.join(self.parts).strip()
        plain = ''.join(self.plain_parts)
        plain = plain.replace('\r\n', '\n').replace('\r', '\n')
        plain = '\n'.join(line.rstrip() for line in plain.split('\n'))
        plain = re.sub(r'\n{3,}', '\n\n', plain).strip()
        return safe_html, self.images, plain


def sanitize_xueqiu_html(raw_html):
    """Sanitize Xueqiu article HTML into safe markup, ordered image URLs, and plain text."""
    if not raw_html or not isinstance(raw_html, str):
        return '', [], ''
    parser = _XueqiuHtmlSanitizer()
    parser.feed(raw_html)
    parser.close()
    return parser.finish()


def fetch_xueqiu_article_detail(target, user_id, cookie, ua, sleep_func=time.sleep):
    """Fetch and parse full status payload from a Xueqiu article page."""
    path = (target or '').strip()
    if not path.startswith('/'):
        raise ValueError(f'无效的雪球文章路径: {target}')
    url = 'https://xueqiu.com' + path
    headers = {
        'User-Agent': ua,
        'Cookie': cookie,
        'Referer': f'https://xueqiu.com/u/{user_id}',
        'Accept': 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8',
        'Accept-Language': 'zh-CN,zh;q=0.9',
    }
    last_err = None
    for attempt in range(2):
        try:
            req = urllib.request.Request(url, headers=headers)
            with urllib.request.urlopen(req, timeout=20) as resp:
                body = resp.read().decode('utf-8', 'replace')
            return extract_snowman_status(body)
        except urllib.error.HTTPError as e:
            if e.code in (404, 410):
                raise ArticleGoneError(f'雪球文章不存在或已删除 (HTTP {e.code})') from e
            last_err = e
        except Exception as e:
            last_err = e
        if attempt == 0:
            sleep_func(1.5)
    raise RuntimeError(f'雪球文章详情抓取失败 ({path}): {last_err}') from last_err
