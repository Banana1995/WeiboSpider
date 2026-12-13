# weibospider/app.py
import gzip
import json
import uuid
import logging
import os
import shutil
import subprocess
import sys
import threading
import time
import tempfile
from datetime import datetime, timedelta, timezone

from flask import Flask, jsonify, request, send_from_directory, Response

from db import TweetDB
from scheduler import CrawlScheduler
from weibo_links import resolve_image_link
from xueqiu_article import (
    ArticleGoneError,
    fetch_xueqiu_article_detail,
    is_xueqiu_article,
    needs_full_article_fetch,
    sanitize_xueqiu_html,
)

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

DB = None
SCHEDULER = None
app = Flask(__name__, static_folder='static')


GZIP_MIN_BYTES = 500


@app.after_request
def gzip_response(response):
    """Compress JSON responses with gzip when the client accepts it.

    Avoids shipping multi-MB JSON payloads uncompressed over the network.
    Only applied to compressible text/JSON above a size threshold; images
    (served via /api/img) are left untouched.
    """
    accept = request.headers.get('Accept-Encoding', '')
    if 'gzip' not in accept:
        return response
    if response.status_code >= 300:
        return response
    if getattr(response, 'direct_passthrough', False):
        return response
    ctype = (response.headers.get('Content-Type') or '').split(';')[0].lower()
    if ctype not in ('application/json', 'text/html', 'text/plain',
                     'application/javascript', 'text/css'):
        return response
    data = response.get_data()
    if data is None or len(data) < GZIP_MIN_BYTES:
        return response
    if response.headers.get('Content-Encoding'):
        return response
    gz = gzip.compress(data)
    response.set_data(gz)
    response.headers['Content-Encoding'] = 'gzip'
    response.headers['Content-Length'] = str(len(gz))
    response.headers.setdefault('Vary', 'Accept-Encoding')
    return response


DEFAULT_USER_IDS = ['3962719063']
DEFAULT_XUEQIU_USER_IDS = ['8790885129']


def _get_user_ids():
    """Get user IDs from DB config, fallback to defaults."""
    ids = DB.get_config('user_ids')
    if ids:
        return ids
    return list(DEFAULT_USER_IDS)


def _normalize_xq_user_ids(raw):
    """Parse and validate a list (or comma-separated string) of numeric Xueqiu user IDs."""
    if isinstance(raw, str):
        items = [item.strip() for item in raw.split(',')]
    elif isinstance(raw, list):
        items = [str(item).strip() for item in raw if item is not None]
    else:
        raise ValueError('雪球用户 ID 列表格式无效')
    cleaned = []
    seen = set()
    for uid in items:
        if not uid:
            continue
        if not uid.isdigit():
            raise ValueError(f'雪球用户 ID 必须为纯数字: {uid}')
        if uid not in seen:
            seen.add(uid)
            cleaned.append(uid)
    return cleaned


def _get_xq_user_ids():
    """Get Xueqiu user IDs from DB config, falling back to legacy single xq_user_id."""
    raw = DB.get_config('xq_user_ids', None)
    if raw is not None:
        if isinstance(raw, list):
            items = [str(u).strip() for u in raw if str(u).strip()]
            return list(dict.fromkeys(items))
        if isinstance(raw, str):
            items = [u.strip() for u in raw.split(',') if u.strip()]
            return list(dict.fromkeys(items))
    legacy = DB.get_config('xq_user_id', None)
    if legacy is None:
        return list(DEFAULT_XUEQIU_USER_IDS)
    legacy = str(legacy).strip()
    return [legacy] if legacy else []


def _safe_remove(path):
    try:
        os.remove(path)
    except OSError:
        pass


class _CommentCrawlError(Exception):
    def __init__(self, code):
        messages = {
            'cookie_expired': 'Cookie 已过期，请更新 Cookie',
            'request_failed': '微博评论请求失败，可能是网络异常或站点限流，请稍后重试',
            'non_json': '微博评论接口返回了非 JSON 内容，请稍后重试',
            'api_error': '微博评论接口拒绝了请求，请稍后重试',
            'invalid_response': '微博评论接口返回的数据格式异常，请稍后重试',
            'processing_error': '评论处理失败，请查看服务端日志后重试',
            'incomplete': '评论抓取未完整结束，请稍后重试',
            'page_limit': '评论抓取达到页数限制，仍有后续评论未抓取',
            'invalid_output': '评论抓取结果为空或格式异常，请重试',
        }
        self.code = code if isinstance(code, str) and code in messages else 'incomplete'
        super().__init__(messages[self.code])


def _read_comment_items(path, spider_output):
    """Accept an empty feed only when the spider explicitly completed successfully."""
    marker = 'COMMENT_CRAWL_RESULT '
    result = None
    for line in reversed(spider_output.splitlines()):
        if marker in line:
            try:
                result = json.loads(line.split(marker, 1)[1])
            except (ValueError, TypeError):
                pass
            break
    if not isinstance(result, dict) or result.get('status') not in ('completed', 'failed'):
        raise _CommentCrawlError('incomplete')
    if result['status'] == 'failed':
        raise _CommentCrawlError(result.get('error'))
    count = result.get('item_count')
    if type(count) is not int or count < 0:
        raise _CommentCrawlError('invalid_output')
    try:
        with open(path, 'r', encoding='utf-8') as f:
            items = json.load(f)
    except (ValueError, OSError):
        raise _CommentCrawlError('invalid_output') from None
    if (not isinstance(items, list) or len(items) != count
            or any(not isinstance(item, dict) for item in items)):
        raise _CommentCrawlError('invalid_output')
    return items


def _get_schedule_config():
    """Read schedule config from DB with proper type coercion."""
    se = DB.get_config('schedule_enabled', False)
    if isinstance(se, str):
        se = se.lower() == 'true'
    return {
        'schedule_enabled': se,
        'schedule_start_hour': int(DB.get_config('schedule_start_hour', 5)),
        'schedule_end_hour': int(DB.get_config('schedule_end_hour', 23)),
        'tweet_interval_minutes': int(DB.get_config('tweet_interval_minutes', 60)),
        'comment_interval_minutes': int(DB.get_config('comment_interval_minutes', 30)),
    }


def _make_log_helpers(tag, log_file, unbuffered_env):
    """Create _log and _run_scrapy_with_log helpers with a tag prefix."""
    # 每次抓取开始时清空日志文件，防止 crawl.log 无限增长（SSE 会回放该文件）
    try:
        open(log_file, 'w').close()
    except OSError:
        pass

    def _log(msg):
        ts = datetime.now().strftime('%H:%M:%S')
        line = f"[{ts}] [{tag}] {msg}"
        logger.info(msg)
        try:
            with open(log_file, 'a') as lf:
                lf.write(line + '\n')
        except:
            pass

    def _run_scrapy_with_log(cmd_args):
        proc = subprocess.Popen(cmd_args, cwd=os.path.dirname(os.path.abspath(__file__)),
                                env=unbuffered_env,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        captured = []
        def _forward():
            for line in proc.stdout:
                stripped = line.rstrip('\n')
                if not stripped:
                    continue
                captured.append(stripped)
                print(stripped, file=sys.stderr, flush=True)
                try:
                    with open(log_file, 'a') as lf:
                        lf.write(stripped + '\n')
                except:
                    pass
        thread = threading.Thread(target=_forward, daemon=True)
        thread.start()
        return proc, thread, captured

    return _log, _run_scrapy_with_log


def _crawl_tweets(scheduler=None, mode='full', user_id=None):
    """Crawl tweets. mode='incremental' stops at existing tweets; 'full' crawls all."""
    script_dir = os.path.dirname(os.path.abspath(__file__))
    log_file = os.path.join(script_dir, 'crawl.log')
    all_ids = _get_user_ids()
    unbuffered_env = {**os.environ, 'PYTHONUNBUFFERED': '1'}

    _log, _run_scrapy_with_log = _make_log_helpers('tweet', log_file, unbuffered_env)

    if user_id:
        if user_id not in all_ids:
            return {'status': 'failed', 'error': f'UID {user_id} 不在配置列表中'}
        user_ids = [user_id]
    else:
        user_ids = all_ids

    _log(f"====== 开始抓取推文 (mode={mode}, 用户: {user_ids}) ======")

    def _check_cancel():
        return scheduler and scheduler.tweet_cancelled

    cookie = DB.get_config('cookie', '')
    if not cookie:
        _log("失败: 未配置 Cookie")
        return {'status': 'failed', 'error': '未配置 Cookie'}
    cookie_path = os.path.join(script_dir, 'cookie.txt')
    with open(cookie_path, 'w') as f:
        f.write(cookie.strip())

    start_time = DB.get_config('start_date', '')
    end_time = DB.get_config('end_date', '')
    if mode == 'full':
        if not start_time or not end_time:
            start_time = (datetime.now() - timedelta(days=7)).strftime('%Y-%m-%d')
            end_time = datetime.now().strftime('%Y-%m-%d')
        _log(f"时间范围: {start_time} ~ {end_time}")
    else:
        start_time = None
        end_time = None

    tweets_before = DB.conn.execute("SELECT COUNT(*) FROM tweets").fetchone()[0]
    _log(f"微博抓取前已有 {tweets_before} 条")

    for uid in user_ids:
        if _check_cancel():
            _log("用户取消了抓取")
            return {'status': 'cancelled'}

        _log(f"抓取用户 {uid} 的微博...")
        items_file = tempfile.NamedTemporaryFile(
            suffix='.json', mode='w', delete=False, dir=script_dir)
        items_path = items_file.name
        items_file.close()
        cmd = [
            sys.executable, '-m', 'scrapy', 'crawl', 'tweet_spider_by_user_id',
            '-a', 'user_ids=%s' % uid,
            '-s', 'LOG_LEVEL=INFO',
            '-o', items_path,
        ]
        if start_time and end_time:
            cmd.extend(['-a', 'start_time=%s' % start_time, '-a', 'end_time=%s' % end_time])
        if mode == 'incremental':
            stop_id = DB.get_latest_tweet_id(uid)
            if stop_id:
                cmd.extend(['-a', 'stop_after_id=%s' % stop_id])
                _log(f"增量模式: stop_after_id={stop_id}")

        proc, _t, captured = _run_scrapy_with_log(cmd)
        while proc.poll() is None:
            if _check_cancel():
                proc.kill()
                try: proc.wait(timeout=2)
                except subprocess.TimeoutExpired: pass
                _log("用户取消了抓取")
                _safe_remove(items_path)
                return {'status': 'cancelled'}
            time.sleep(0.5)

        if proc.returncode != 0:
            _log(f"失败! 微博抓取 returncode={proc.returncode}")
            _safe_remove(items_path)
            return {'status': 'failed', 'stage': 'tweets', 'user_id': uid,
                    'error': f'returncode={proc.returncode}'}

        spider_output = '\n'.join(captured)
        if 'ok=-100' in spider_output or 'not logged in' in spider_output.lower():
            _log("失败: Cookie 已过期")
            _safe_remove(items_path)
            return {'status': 'failed', 'error': 'Cookie 已过期，请更新 Cookie',
                    'stage': 'tweets', 'user_id': uid}

        try:
            with open(items_path, 'r', encoding='utf-8') as f:
                items = json.load(f)
        except (json.JSONDecodeError, OSError) as e:
            _log(f"失败: 读取 scrapy 输出出错 {e}")
            _safe_remove(items_path)
            return {'status': 'failed', 'stage': 'tweets', 'user_id': uid,
                    'error': f'items read failed: {e}'}

        for it in items:
            it['user_id'] = uid
            if 'user' in it:
                it['screen_name'] = it['user'].get('nick_name', '')
                del it['user']
            else:
                it['screen_name'] = it.get('screen_name', '')
        try:
            DB.batch_insert_tweets(items)
        except Exception as e:
            _log(f"失败: 写入数据库出错 {e}")
            _safe_remove(items_path)
            return {'status': 'failed', 'stage': 'tweets', 'user_id': uid,
                    'error': f'db insert failed: {e}'}

        _safe_remove(items_path)
        tweets_after = DB.conn.execute("SELECT COUNT(*) FROM tweets").fetchone()[0]
        new_tweets = tweets_after - tweets_before
        _log(f"用户 {uid} 微博抓取完成 (新增 {new_tweets} 条, 总计 {tweets_after} 条)")

    stats = DB.stats()
    return {'status': 'completed', 'stats': stats}


def _crawl_comments(scheduler=None, mode='full'):
    """Crawl up to 100 top-level comments per tweet; incremental uses a 24h window."""
    script_dir = os.path.dirname(os.path.abspath(__file__))
    log_file = os.path.join(script_dir, 'crawl.log')
    unbuffered_env = {**os.environ, 'PYTHONUNBUFFERED': '1'}

    _log, _run_scrapy_with_log = _make_log_helpers('comment', log_file, unbuffered_env)

    def _check_cancel():
        return scheduler and scheduler.comment_cancelled

    cookie = DB.get_config('cookie', '')
    if not cookie:
        _log("失败: 未配置 Cookie")
        return {'status': 'failed', 'error': '未配置 Cookie'}
    cookie_path = os.path.join(script_dir, 'cookie.txt')
    with open(cookie_path, 'w') as f:
        f.write(cookie.strip())

    if mode == 'incremental':
        # Keep evening posts eligible after the 22:00–07:00 scheduling pause.
        tweet_pairs = DB.get_tweets_for_comment_crawl(hours=24)
        tweet_ids = [mblogid for _, mblogid in tweet_pairs]
        _log(f"增量模式: {len(tweet_ids)} 条微博待补齐评论 (北京时间 24h 内, <100 条一级评论)")
    else:
        start_time = DB.get_config('start_date', '')
        end_time = DB.get_config('end_date', '')
        if not start_time or not end_time:
            start_time = (datetime.now() - timedelta(days=7)).strftime('%Y-%m-%d')
            end_time = datetime.now().strftime('%Y-%m-%d')
        total_ids = DB.get_tweet_ids(start_date=start_time, end_date=end_time)
        skip_ids = DB.get_tweet_ids_with_enough_comments(100, start_date=start_time, end_date=end_time)
        tweet_ids = [tid for tid in total_ids if tid not in skip_ids]
        _log(f"全量模式: 共 {len(total_ids)} 条, 跳过 {len(skip_ids)} 条(≥100条一级评论), 抓取 {len(tweet_ids)} 条")

    if not tweet_ids:
        _log("没有微博需要抓评论")
        stats = DB.stats()
        return {'status': 'completed', 'stats': stats}

    comments_before = DB.conn.execute("SELECT COUNT(*) FROM comments").fetchone()[0]
    _log(f"开始抓取评论 ({len(tweet_ids)} 条微博, 已有 {comments_before} 条评论)")

    items_file = tempfile.NamedTemporaryFile(
        suffix='.json', mode='w', delete=False, dir=script_dir)
    items_path = items_file.name
    items_file.close()
    cmd = [
        sys.executable, '-m', 'scrapy', 'crawl', 'comment',
        '-a', 'tweet_ids=%s' % ','.join(tweet_ids),
        '-a', 'flow=0',
        '-s', 'LOG_LEVEL=INFO',
        '-o', items_path,
    ]
    proc, _t, captured = _run_scrapy_with_log(cmd)
    while proc.poll() is None:
        if _check_cancel():
            proc.kill()
            try: proc.wait(timeout=2)
            except subprocess.TimeoutExpired: pass
            _log("用户取消了抓取")
            _safe_remove(items_path)
            return {'status': 'cancelled'}
        time.sleep(1)

    # Drain the subprocess output, including the final crawl outcome, before reading it.
    _t.join(timeout=5)
    spider_output = '\n'.join(captured)
    if 'ok=-100' in spider_output or 'not logged in' in spider_output.lower():
        _log("失败: Cookie 已过期")
        _safe_remove(items_path)
        return {'status': 'failed', 'error': 'Cookie 已过期，请更新 Cookie',
                'stats': DB.stats()}

    if proc.returncode != 0:
        _log(f"评论抓取失败! returncode={proc.returncode}")
        _safe_remove(items_path)
        return {'status': 'failed', 'error': f'returncode={proc.returncode}', 'stats': DB.stats()}

    try:
        items = _read_comment_items(items_path, spider_output)
    except _CommentCrawlError as e:
        _log(f"失败: {e}")
        _safe_remove(items_path)
        return {'status': 'failed', 'error': str(e), 'code': e.code, 'stats': DB.stats()}

    try:
        DB.batch_insert_comments(items)
    except Exception as e:
        _log(f"失败: 写入数据库出错 {e}")
        _safe_remove(items_path)
        return {'status': 'failed', 'error': f'db insert failed: {e}', 'stats': DB.stats()}

    _safe_remove(items_path)
    comments_after = DB.conn.execute("SELECT COUNT(*) FROM comments").fetchone()[0]
    new_comments = comments_after - comments_before

    _log(f"评论抓取完成 (新增 {new_comments} 条, 总计 {comments_after} 条)")
    stats = DB.stats()
    return {'status': 'completed', 'stats': stats}


XUEQIU_UA = ('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) '
             'AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36')


def _xueqiu_clean_html(h):
    """Strip HTML tags but keep the author's line breaks and paragraphs."""
    import re as _re
    import html as _html
    if not h:
        return ''
    # Xueqiu uses <br/> for line breaks and <p>/<div> for paragraphs.
    h = _re.sub(r'(?i)<br\s*/?>', '\n', h)
    h = _re.sub(r'(?i)</(?:p|div|li|h[1-6]|blockquote|tr)\s*>', '\n', h)
    h = _re.sub(r'(?i)<li[^>]*>', '- ', h)
    h = _re.sub(r'<[^>]+>', '', h)
    h = _html.unescape(h).replace('\xa0', ' ')
    h = h.replace('\r\n', '\n').replace('\r', '\n')
    h = '\n'.join(line.rstrip() for line in h.split('\n'))
    h = _re.sub(r'\n{3,}', '\n\n', h)
    return h.strip()


def _xueqiu_to_item(s, fallback_user_id=None, full_detail=None):
    """Convert a xueqiu timeline status dict (optionally enriched with full detail) into a tweets item."""
    src = full_detail if isinstance(full_detail, dict) else s
    created = None
    created_ms = src.get('created_at') or s.get('created_at')
    if created_ms:
        created = datetime.fromtimestamp(
            created_ms / 1000, timezone(timedelta(hours=8))
        ).strftime('%Y-%m-%d %H:%M:%S')
    title = ((full_detail or {}).get('title') or s.get('title') or '').strip()
    article_flag = is_xueqiu_article(s) or is_xueqiu_article(full_detail)
    raw_body = (src.get('text') or '').strip() or (src.get('description') or '').strip()
    content_html = ''
    inline_pics = []
    if full_detail is not None and raw_body:
        content_html, inline_pics, text = sanitize_xueqiu_html(raw_body)
        if not text:
            text = _xueqiu_clean_html(raw_body)
    elif article_flag and (s.get('text') or '').strip():
        content_html, inline_pics, text = sanitize_xueqiu_html(s['text'])
        if not text:
            text = _xueqiu_clean_html(s['text'])
    else:
        text = _xueqiu_clean_html(raw_body)
    content = title
    if text and text != title:
        content = (title + '\n' + text) if title else text
    content = content.strip() or '(无内容)'
    pics = []
    for p in (src.get('pic') or s.get('pic') or '').split(','):
        p = p.strip()
        if p and p not in pics:
            pics.append(p)
    for p in inline_pics:
        if p and p not in pics:
            pics.append(p)
    rid = s.get('retweeted_status') or {}
    retweet_content, retweet_user, retweet_user_id, retweet_pics = '', '', '', []
    if rid:
        rtitle = (rid.get('title') or '').strip()
        rtext = _xueqiu_clean_html(rid.get('text') or rid.get('description') or '')
        if rtext and rtext != rtitle:
            retweet_content = (rtitle + '\n' + rtext).strip() if rtitle else rtext
        else:
            retweet_content = rtitle or rtext
        ruser = rid.get('user') or {}
        retweet_user = ruser.get('screen_name') or ''
        retweet_user_id = str(ruser.get('id') or '')
        retweet_pics = [p for p in (rid.get('pic') or '').split(',') if p]
    user = s.get('user') or (full_detail or {}).get('user') or {}
    ext = s.get('extend_st_home_page') or {}
    target = s.get('target') or (full_detail or {}).get('target') or ''
    return {
        '_id': 'xq' + str(s['id']),
        'mblogid': str(s['id']),
        'title': title,
        'content': content,
        'content_html': content_html,
        'is_article': article_flag,
        'user_id': str(s.get('user_id') or (full_detail or {}).get('user_id') or fallback_user_id or ''),
        'created_at': created,
        'reposts_count': s.get('retweet_count', 0),
        'comments_count': s.get('reply_count', 0),
        'attitudes_count': s.get('fav_count', 0),
        'pic_urls': pics,
        'pic_num': len(pics),
        'source': '雪球',
        'ip_location': ext.get('ip_location', ''),
        'is_retweet': bool(rid),
        'retweet_id': str(rid.get('id')) if rid else None,
        'url': 'https://xueqiu.com' + target if target else '',
        'crawl_time': int(time.time()),
        'screen_name': user.get('screen_name') or '',
        'retweet_content': retweet_content,
        'retweet_user': retweet_user,
        'retweet_user_id': retweet_user_id,
        'retweet_pic_urls': retweet_pics,
        'retweet_has_video': 0,
        'platform': 'xueqiu',
        'created_at_timezone': 'Asia/Shanghai',
    }


def _xueqiu_comment_to_item(cm, tweet_id, reply_to_name=None):
    """Convert a xueqiu comments.json comment dict into a comments-table item.

    xq comment ids are prefixed 'xc' + numeric id to avoid collisions with
    weibo comment ids (both tables share the same comments table).

    reply_to_name: optional screen_name this comment replies to (used when the
    API doesn't provide reply_screenName for child replies).
    """
    created = None
    if cm.get('created_at'):
        created = datetime.fromtimestamp(
            cm['created_at'] / 1000, timezone(timedelta(hours=8))
        ).strftime('%Y-%m-%d %H:%M:%S')
    user = cm.get('user') or {}
    item = {
        '_id': 'xc' + str(cm.get('id', '')),
        'tweet_id': tweet_id,
        'content': _xueqiu_clean_html(cm.get('text') or cm.get('description') or ''),
        'created_at': created,
        'like_counts': cm.get('like_count', 0),
        'ip_location': cm.get('ip_location', ''),
        'comment_user': {
            '_id': str(cm.get('user_id', '')),
            'nick_name': user.get('screen_name', ''),
        },
        'pic_urls': [p for p in [cm.get('pic')] if p],
        'reply_comment': None,
        'crawl_time': int(time.time()),
        'parent_comment_id': None,
        'sort_order': 0,
        'platform': 'xueqiu',
        'created_at_timezone': 'Asia/Shanghai',
    }
    reply_id = cm.get('in_reply_to_comment_id')
    if reply_id:
        item['parent_comment_id'] = 'xc' + str(reply_id)
        name = reply_to_name or cm.get('reply_screenName') or ''
        item['reply_comment'] = {
            '_id': str(reply_id),
            'text': '',
            'user': {'_id': '', 'nick_name': name},
        }
    return item


def _flatten_xueqiu_comments(comments, tweet_id):
    """Flatten a page of xueqiu comments (with child_comments) into flat items.

    Top-level comments keep sort_order 0..n; each child is appended after its
    parent with parent_comment_id pointing at the parent's stored 'xc' id.
    """
    items = []
    seq = 0
    for cm in comments:
        if not isinstance(cm, dict):
            continue
        item = _xueqiu_comment_to_item(cm, tweet_id)
        item['sort_order'] = seq
        seq += 1
        items.append(item)
        for child in cm.get('child_comments') or []:
            if not isinstance(child, dict):
                continue
            citem = _xueqiu_comment_to_item(child, tweet_id)
            citem['parent_comment_id'] = 'xc' + str(cm.get('id', ''))
            citem['sort_order'] = seq
            seq += 1
            items.append(citem)
    return items


MAX_XUEQIU_COMMENTS = 100


def _select_top_xueqiu_items(comments, tweet_id, max_top=MAX_XUEQIU_COMMENTS):
    """Select the top `max_top` hottest xueqiu comments and flatten them.

    We use the v3 comments API with type=2, which the server returns ALREADY
    SORTED in "最热" (hottest) order — identical to the website's 最热 tab.
    So we preserve that API order (no local re-sort).

    The v3 API returns top-level comments; each may carry nested child replies
    in `child_comments` (recursively). Some endpoints also return flat inline
    replies via `in_reply_to_comment_id`. We handle both:

      1. keep the first `max_top` top-level comments in API order;
      2. flatten each kept comment's child_comments (and inline replies whose
         root resolves to it) as sub-comments under it.

    sort_order becomes the API-order rank (0 = hottest), which `get_comments`
    with sort='hot' uses to display hottest-first.
    """
    by_id = {}
    top_level = []
    flat_replies = []
    for cm in comments:
        if not isinstance(cm, dict) or not cm.get('id'):
            continue
        by_id.setdefault(str(cm['id']), cm)

    # Reposts may start a thread with a reply whose parent only appears on
    # the original post. Keep that reply as a visible local thread root.
    for cm in by_id.values():
        pid = cm.get('in_reply_to_comment_id')
        if pid and str(pid) in by_id:
            flat_replies.append(cm)
        else:
            top_level.append(cm)

    def _root_id(cm, depth=0):
        """Resolve a flat reply to its root top-level id, or None."""
        if depth > 10:
            return None
        pid = cm.get('in_reply_to_comment_id')
        if not pid:
            return str(cm.get('id'))
        parent = by_id.get(str(pid))
        if not parent:
            return str(cm.get('id'))
        return _root_id(parent, depth + 1)

    selected = top_level[:max_top]
    seen_ids = {str(c['id']) for c in selected}

    def _collect_children(cm, out):
        """Recursively collect nested child_comments into `out`."""
        for ch in cm.get('child_comments') or []:
            if not isinstance(ch, dict):
                continue
            out.append(ch)
            _collect_children(ch, out)

    # Build a name index over every comment we will store (top-level + children)
    # so we can resolve in_reply_to_comment_id → target screen_name.
    name_by_id = {}
    def _index_comments(cm):
        name_by_id[str(cm.get('id'))] = (cm.get('user') or {}).get('screen_name', '')
        for ch in cm.get('child_comments') or []:
            if isinstance(ch, dict):
                _index_comments(ch)
    for cm in selected:
        _index_comments(cm)

    items = []
    seq = 0
    for cm in selected:
        cid = str(cm.get('id'))
        item = _xueqiu_comment_to_item(cm, tweet_id)
        item['parent_comment_id'] = None  # retain reply_comment attribution, not a dangling parent
        item['sort_order'] = seq
        seq += 1
        items.append(item)
        children = []
        _collect_children(cm, children)
        # also include flat inline replies whose root is this top-level
        for r in flat_replies:
            if _root_id(r) == cid:
                children.append(r)
        for child in children:
            if not child.get('id') or str(child['id']) in seen_ids:
                continue
            seen_ids.add(str(child['id']))
            reply_to = child.get('in_reply_to_comment_id')
            reply_to_name = name_by_id.get(str(reply_to)) if reply_to else None
            citem = _xueqiu_comment_to_item(child, tweet_id, reply_to_name=reply_to_name)
            citem['parent_comment_id'] = 'xc' + cid
            citem['sort_order'] = seq
            seq += 1
            items.append(citem)
    return items


def _fetch_xueqiu_comments_v3(xq_id, headers, hot=True, max_pages=50):
    """Fetch all pages of xueqiu comments via the v3 comments API.

    hot=True uses type=2 → server returns "最热" (hottest) order, exactly what
    the website's 最热 tab shows. (type=4/type=0 also map to 最热; type=1 is
    time order.) Hot mode returns only top-level comments (no inline replies).
    Pagination is cursor-based via max_id / next_max_id; next_max_id == -1
    signals the end.

    Returns the flat list of comment dicts in API order.
    """
    import urllib.request
    ctype = 2 if hot else 1
    all_comments = []
    max_id = -1
    page = 0
    while page < max_pages:
        url = (f'https://api.xueqiu.com/statuses/v3/comments.json'
               f'?id={xq_id}&type={ctype}&size=20&max_id={max_id}')
        try:
            req = urllib.request.Request(url, headers=headers)
            with urllib.request.urlopen(req, timeout=20) as resp:
                body = resp.read().decode('utf-8', 'replace')
            data = json.loads(body)
        except Exception as e:
            raise RuntimeError(f'雪球评论请求失败 (page={page + 1}, {type(e).__name__})') from e
        if (not isinstance(data, dict) or not isinstance(data.get('comments'), list)
                or data.get('error_code') not in (None, 0, '0', '')):
            raise RuntimeError('雪球评论接口返回异常，未确认抓取成功')
        comments = data.get('comments') or []
        if not comments:
            break
        all_comments.extend(comments)
        page += 1
        # Hot API returns top-level comments in rank order; stop after the
        # quota instead of downloading thousands we would discard anyway.
        if hot and len({str(cm['id']) for cm in all_comments
                        if cm.get('id') and not cm.get('in_reply_to_comment_id')}) >= MAX_XUEQIU_COMMENTS:
            break
        nxt = data.get('next_max_id')
        if nxt == -1 or not nxt:
            break
        if nxt == max_id:
            raise RuntimeError('雪球评论分页游标未前进')
        max_id = nxt
        time.sleep(0.6)
    else:
        raise RuntimeError('雪球评论分页达到上限，未确认抓取完成')
    return all_comments, page


def _fetch_xueqiu_child_comments_v3(parent_id, xq_id, headers, max_pages=30):
    """Fetch ALL child replies of a comment via the v3 comments API.

    The top-level comments.json only embeds the first few child replies in
    child_comments. The full list requires a separate call with
    `comment_id=<parent>&type=4&child_type=2&id=<status>` and cursor
    pagination via max_id / next_max_id (-1 = end).

    Returns a flat list of child comment dicts in API order.
    """
    import urllib.request
    children = []
    max_id = -1
    page = 0
    while page < max_pages:
        url = (f'https://api.xueqiu.com/statuses/v3/comments.json'
               f'?comment_id={parent_id}&type=4&child_type=2'
               f'&id={xq_id}&max_id={max_id}')
        try:
            req = urllib.request.Request(url, headers=headers)
            with urllib.request.urlopen(req, timeout=20) as resp:
                body = resp.read().decode('utf-8', 'replace')
            data = json.loads(body)
        except Exception as e:
            raise RuntimeError(f'雪球回复请求失败 (page={page + 1}, {type(e).__name__})') from e
        if (not isinstance(data, dict) or not isinstance(data.get('comments'), list)
                or data.get('error_code') not in (None, 0, '0', '')):
            raise RuntimeError('雪球回复接口返回异常，未确认抓取成功')
        comments = data.get('comments') or []
        if not comments:
            break
        got = 0
        for cm in comments:
            for ch in cm.get('child_comments') or []:
                if isinstance(ch, dict):
                    children.append(ch)
                    got += 1
        page += 1
        nxt = data.get('next_max_id')
        if nxt == -1 or not nxt:
            break
        if nxt == max_id:
            raise RuntimeError('雪球回复分页游标未前进')
        max_id = nxt
        time.sleep(0.6)
    else:
        raise RuntimeError('雪球回复分页达到上限，未确认抓取完成')
    return children


def _crawl_xueqiu_comments(scheduler=None, mode='ps', user_id=None, limit=None):
    """Crawl xueqiu comments via api.xueqiu.com v3 (最热 order).

    mode='ps' targets xueqiu PS图 posts; 'missing' backfills uncrawled posts
    with upstream comments_count > 0 (resumable); 'incremental' covers the
    last 48 Beijing hours plus queued posts; 'all' targets every xueqiu post.
    Optional user_id restricts targets to a single blogger. A missing-mode
    limit applies after filtering, newest first, so the next batch resumes.
    """
    cookie = DB.get_config('xq_cookie', '')
    if not cookie:
        return {'status': 'failed', 'error': '未配置雪球 Cookie'}
    log_file = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'crawl.log')
    _log, _ = _make_log_helpers('xueqiu_comment', log_file, {})
    scope = f', user={user_id}' if user_id else ''
    _log(f"====== 开始抓取雪球评论 (mode={mode}{scope}) ======")

    targets = DB.get_xueqiu_tweets_for_comment_crawl(
        ps_only=(mode == 'ps'),
        incremental=(mode == 'incremental'),
        user_id=user_id,
        missing_only=(mode == 'missing'),
    )
    if mode == 'missing' and limit is not None:
        targets = targets[:limit]
    _log(f"目标帖子数: {len(targets)}")
    if not targets:
        _log("没有需要抓评论的雪球帖子")
        return {'status': 'completed', 'stats': {'new': 0, 'tweets': 0}}
    if mode == 'incremental':
        DB.queue_xueqiu_comments([tid for tid, _ in targets])

    headers = {
        'User-Agent': XUEQIU_UA,
        'Cookie': cookie,
        'Referer': 'https://xueqiu.com/',
        'X-Requested-With': 'XMLHttpRequest',
        'Accept': 'application/json, text/plain, */*',
        'Accept-Language': 'zh-CN,zh;q=0.9',
    }

    total_kept = 0
    new_count = 0
    failed_posts = 0
    fetched_posts = 0
    consecutive_failures = 0
    for idx, (tweet_id, xq_id) in enumerate(targets, 1):
        if scheduler is not None and getattr(scheduler, 'xueqiu_comment_cancelled', False):
            _log("用户取消了雪球评论抓取")
            return {'status': 'cancelled'}
        try:
            all_comments, pages = _fetch_xueqiu_comments_v3(xq_id, headers, hot=True)
            # 顶层评论内嵌的 child_comments 只含前几条，完整的子回复需单独拉取
            for cm in all_comments[:MAX_XUEQIU_COMMENTS]:
                declared = int(cm.get('comment_reply_count') or 0)
                embedded = len(cm.get('child_comments') or [])
                if declared > embedded:
                    cm['child_comments'] = _fetch_xueqiu_child_comments_v3(
                        cm.get('id'), xq_id, headers)
            items = _select_top_xueqiu_items(all_comments, tweet_id)
            if scheduler is not None and scheduler.xueqiu_comment_cancelled:
                return {'status': 'cancelled'}
            comments_before = DB.get_xueqiu_source_comment_ids(tweet_id)
            if items and mode not in ('incremental', 'missing'):
                DB.delete_xueqiu_comments(tweet_id)
            DB.batch_insert_comments(items, xueqiu_tweet_id=tweet_id)
            new_count += len({item['_id'] for item in items} - comments_before)
            total_kept += len({item['_id'] for item in items})
            fetched_posts += 1
            consecutive_failures = 0
        except Exception as e:
            # No acknowledgement on failure: queued/missing posts retry later.
            failed_posts += 1
            consecutive_failures += 1
            _log(f'[{idx}/{len(targets)}] {tweet_id} 评论抓取失败: {e}')
            if mode == 'missing' and consecutive_failures >= 5:
                _log('连续 5 帖评论抓取失败，提前停止以避免触发风控（下次补评论可断点续抓）')
                break
            continue
        _log(f"[{idx}/{len(targets)}] {tweet_id} 评论 {len(items)} 条 (最热前{MAX_XUEQIU_COMMENTS}, pages={pages})")
        if idx < len(targets):
            time.sleep(0.6)
    _log(f"雪球评论抓取完成 (保留 {total_kept} 条, 抓取 {fetched_posts} 帖, 失败 {failed_posts} 帖)")
    return {'status': 'failed' if failed_posts else 'completed', 'stats': {
        'new': new_count, 'processed': total_kept, 'tweets': len(targets),
        'fetched': fetched_posts, 'failed': failed_posts,
    }}


def _crawl_single_xueqiu_user(user_id, cookie, scheduler=None, mode='full', max_pages=None, _log=None):
    """Crawl a single Xueqiu blogger timeline and advance their checkpoint on full success."""
    if _log is None:
        _log = lambda msg: None
    stop_id = None
    checkpoint_key = 'xq_timeline_checkpoint_' + user_id
    checkpoint = DB.get_config(checkpoint_key, None)
    if checkpoint is None:
        checkpoint = DB.get_latest_xueqiu_id(user_id=user_id) or ''
        DB.set_config(checkpoint_key, checkpoint)
    if mode == 'incremental':
        stop_id = checkpoint
        if stop_id:
            _log(f"[{user_id}] 增量模式: 最新已存帖子 {stop_id}")
        else:
            _log(f"[{user_id}] 增量模式: 首次抓取新博主，将拉取全部历史帖子")

    # Only daily incremental deltas for an already-backfilled blogger enter the
    # comment queue. Backfilling a new blogger's years of history (or manual full
    # recrawls) avoids flooding xueqiu_comment_queue; recent 48h posts are still
    # covered automatically by the 48h comment window.
    queue_comment = (mode == 'incremental' and bool(stop_id))

    import urllib.request
    headers = {
        'User-Agent': XUEQIU_UA,
        'Cookie': cookie,
        'Referer': f'https://xueqiu.com/u/{user_id}',
        'X-Requested-With': 'XMLHttpRequest',
        'Accept': 'application/json, text/plain, */*',
        'Accept-Language': 'zh-CN,zh;q=0.9',
    }
    page = 1
    new_count = 0
    updated_count = 0
    page_limit = max_pages or 3000
    while page <= page_limit:
        if scheduler is not None and getattr(scheduler, 'xueqiu_cancelled', False):
            _log(f"[{user_id}] 用户取消了雪球抓取")
            return {'user_id': user_id, 'status': 'cancelled',
                    'new': new_count, 'updated': updated_count, 'pages': page - 1}
        url = (f'https://xueqiu.com/statuses/user_timeline.json'
               f'?user_id={user_id}&page={page}')
        try:
            req = urllib.request.Request(url, headers=headers)
            with urllib.request.urlopen(req, timeout=20) as resp:
                body = resp.read().decode('utf-8', 'replace')
        except Exception as e:
            _log(f"[{user_id}] page={page} 请求失败: {e}，重试一次")
            time.sleep(2)
            try:
                req = urllib.request.Request(url, headers=headers)
                with urllib.request.urlopen(req, timeout=20) as resp:
                    body = resp.read().decode('utf-8', 'replace')
            except Exception as e2:
                _log(f"[{user_id}] page={page} 重试仍失败: {e2}，停止")
                return {'user_id': user_id, 'status': 'failed',
                        'error': f'雪球 page={page} 请求失败',
                        'new': new_count, 'updated': updated_count, 'pages': page - 1}
        try:
            data = json.loads(body)
        except Exception:
            _log(f"[{user_id}] page={page} 返回非 JSON（可能被 WAF 拦截），停止")
            return {'user_id': user_id, 'status': 'failed',
                    'error': f'雪球 page={page} 返回非 JSON',
                    'new': new_count, 'updated': updated_count, 'pages': page - 1}
        if (not isinstance(data, dict) or not isinstance(data.get('statuses'), list)
                or data.get('error_code') not in (None, 0, '0', '')):
            return {'user_id': user_id, 'status': 'failed',
                    'error': f'雪球 page={page} 返回异常数据',
                    'new': new_count, 'updated': updated_count, 'pages': page - 1}
        statuses = data.get('statuses') or []
        if not statuses:
            break
        for s in statuses:
            if stop_id:
                try:
                    if int(s['id']) <= int(stop_id[2:]):
                        # Do not let an old pinned post hide newer posts
                        # further down this same page.
                        continue
                except (KeyError, ValueError, TypeError):
                    pass
            full_detail = None
            tweet_id = 'xq' + str(s['id'])
            if needs_full_article_fetch(s) and not DB.has_full_xueqiu_article(tweet_id):
                if scheduler is not None and getattr(scheduler, 'xueqiu_cancelled', False):
                    _log(f"[{user_id}] 用户取消了雪球抓取")
                    return {'user_id': user_id, 'status': 'cancelled',
                            'new': new_count, 'updated': updated_count, 'pages': page}
                target = (s.get('target') or '').strip() or f'/{user_id}/{s["id"]}'
                try:
                    full_detail = fetch_xueqiu_article_detail(
                        target, user_id, cookie, XUEQIU_UA, sleep_func=time.sleep)
                    time.sleep(0.8)
                except ArticleGoneError as e:
                    _log(f"[{user_id}] {tweet_id} {e}，保留时间线摘要")
                except Exception as e:
                    _log(f"[{user_id}] {tweet_id} 长文详情抓取失败: {e}")
                    return {'user_id': user_id, 'status': 'failed',
                            'failed_stage': 'article_detail',
                            'error': f'雪球长文 {tweet_id} 详情抓取失败',
                            'new': new_count, 'updated': updated_count, 'pages': page}
            try:
                if DB.insert_tweet(
                    _xueqiu_to_item(s, fallback_user_id=user_id, full_detail=full_detail),
                    queue_comment=queue_comment,
                ):
                    new_count += 1
                else:
                    updated_count += 1
            except Exception as e:
                _log(f"[{user_id}] 写入失败 xq{s.get('id')}: {e}")
                return {'user_id': user_id, 'status': 'failed',
                        'error': '雪球帖子写入失败',
                        'new': new_count, 'updated': updated_count, 'pages': page}
        # A pinned old post at the start must not stop pagination while the
        # bottom of the page is still newer than our successful checkpoint.
        stopped = bool(stop_id and int(statuses[-1]['id']) <= int(stop_id[2:]))
        if stopped:
            _log(f"[{user_id}] 已到达最新已存帖子，停止 (page={page})")
            break
        max_page = data.get('maxPage') or page
        if page >= max_page:
            break
        page += 1
        time.sleep(1)
    else:
        return {'user_id': user_id, 'status': 'failed',
                'error': '雪球抓取达到页数上限，下次继续重试',
                'new': new_count, 'updated': updated_count, 'pages': page - 1}
    DB.set_config(checkpoint_key, DB.get_latest_xueqiu_id(user_id=user_id) or '')
    _log(f"[{user_id}] 抓取完成 (新增 {new_count} 条, 更新 {updated_count} 条, 共 {page} 页)")
    return {'user_id': user_id, 'status': 'completed',
            'new': new_count, 'updated': updated_count, 'pages': page}


def _crawl_xueqiu(scheduler=None, mode='full', max_pages=None, user_id=None):
    """Crawl Xueqiu timelines for all configured bloggers (or one requested user_id).

    mode='full' paginates until the last page; 'incremental' stops once it
    reaches each blogger's newest already-stored post (or backfills all history
    for a brand-new blogger with no checkpoint yet). max_pages caps pages per user.
    """
    cookie = DB.get_config('xq_cookie', '')
    if not cookie:
        return {'status': 'failed', 'error': '未配置雪球 Cookie'}
    all_ids = _get_xq_user_ids()
    if user_id is not None:
        uid = str(user_id).strip()
        if uid not in all_ids:
            return {'status': 'failed', 'error': f'雪球用户 {uid} 不在配置列表中'}
        target_ids = [uid]
    else:
        if not all_ids:
            return {'status': 'failed', 'error': '未配置雪球监控博主'}
        target_ids = all_ids

    log_file = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'crawl.log')
    _log, _ = _make_log_helpers('xueqiu', log_file, {})
    _log(f"====== 开始抓取雪球 (mode={mode}, users={target_ids}) ======")

    total_new = 0
    total_updated = 0
    total_pages = 0
    user_results = []
    failed_users = []

    for idx, uid in enumerate(target_ids):
        if scheduler is not None and getattr(scheduler, 'xueqiu_cancelled', False):
            _log("用户取消了雪球抓取")
            return {'status': 'cancelled'}
        if idx > 0:
            for _ in range(4):
                if scheduler is not None and getattr(scheduler, 'xueqiu_cancelled', False):
                    _log("用户取消了雪球抓取")
                    return {'status': 'cancelled'}
                time.sleep(0.5)
        res = _crawl_single_xueqiu_user(
            uid, cookie, scheduler=scheduler, mode=mode, max_pages=max_pages, _log=_log)
        if res['status'] == 'cancelled':
            return {'status': 'cancelled'}
        user_results.append(res)
        total_new += res['new']
        total_updated += res['updated']
        total_pages += res['pages']
        if res['status'] != 'completed':
            failed_users.append(res)

    stats = {'new': total_new, 'updated': total_updated, 'pages': total_pages}
    if failed_users:
        if len(target_ids) == 1:
            error_msg = failed_users[0]['error']
        else:
            detail = '; '.join(f"{u['user_id']}({u['error']})" for u in failed_users)
            error_msg = f"部分雪球博主抓取失败: {detail}"
        _log(f"雪球抓取结束（含失败）: {error_msg}")
        return {'status': 'failed', 'error': error_msg, 'stats': stats, 'users': user_results}

    _log(f"雪球抓取完成 (共 {len(target_ids)} 位博主, 新增 {total_new} 条, 更新 {total_updated} 条, 共 {total_pages} 页)")
    return {'status': 'completed', 'stats': stats, 'users': user_results}


_img_cache = {}
_img_cache_lock = threading.Lock()


@app.route('/api/weibo/image-link')
def api_weibo_image_link():
    try:
        image_url = resolve_image_link(request.args.get('url', ''))
    except ValueError:
        return jsonify({'error': '无效的微博短链接'}), 400
    except OSError:
        return jsonify({'error': '图片链接解析失败，请稍后重试'}), 502
    return jsonify({'image_url': image_url})


@app.route('/api/img')
def api_img():
    url = request.args.get('url', '')
    if not url.startswith(('https://wx1.sinaimg.cn/', 'https://wx2.sinaimg.cn/',
                           'https://wx3.sinaimg.cn/', 'https://wx4.sinaimg.cn/',
                           'https://xqimg.imedao.com/', 'https://img.xueqiu.com/',
                           'https://assets.imedao.com/', 'https://xueqiu.com/')):
        return Response('invalid url', status=400)

    referer = 'https://xueqiu.com/' if url.startswith(('https://xqimg.', 'https://img.xueqiu.com/', 'https://assets.imedao.com/', 'https://xueqiu.com/')) else 'https://weibo.com/'

    with _img_cache_lock:
        cached = _img_cache.get(url)
    if cached:
        data, ctype = cached
        return Response(data, mimetype=ctype, headers={'Cache-Control': 'public, max-age=86400'})

    try:
        import urllib.request
        req = urllib.request.Request(url, headers={
            'User-Agent': 'Mozilla/5.0',
            'Referer': referer,
        })
        with urllib.request.urlopen(req, timeout=15) as resp:
            data = resp.read()
            ctype = resp.headers.get_content_type() or 'image/jpeg'
    except Exception as e:
        return Response('image fetch failed: %s' % e, status=502)

    with _img_cache_lock:
        if len(_img_cache) > 200:
            _img_cache.clear()
        _img_cache[url] = (data, ctype)
    return Response(data, mimetype=ctype, headers={'Cache-Control': 'public, max-age=86400'})


@app.route('/')
def index():
    return send_from_directory('static', 'index.html')


def _attach_annotations(tweets):
    """Attach notes, saved states and counts; comment bodies stay lazy-loaded."""
    ids = [t['id'] for t in tweets]
    counts = DB.get_comment_counts(ids)
    favorites = DB.get_favorite_ids(ids)
    ps_states = DB.get_ps_states(ids)
    for t in tweets:
        t['annotations_list'] = DB.get_annotations(t['id'])
        t['comment_counts'] = counts[t['id']]
        t['is_favorited'] = t['id'] in favorites
        t.update(ps_states[t['id']])


@app.route('/api/tweets')
def api_tweets():
    page = request.args.get('page', 1, type=int)
    per_page = request.args.get('per_page', 20, type=int)
    sort = request.args.get('sort', 'desc')
    deleted = request.args.get('deleted', 'exclude')
    user_id = request.args.get('user_id')  # optional filter
    platform = request.args.get('platform', 'weibo')  # weibo/xueqiu/all

    page = max(page, 1)
    per_page = min(max(per_page, 1), 200)

    tweets = DB.get_tweets(page=page, per_page=per_page, sort=sort, deleted=deleted,
                           user_id=user_id, platform=platform)
    _attach_annotations(tweets)
    total = DB.count_tweets(deleted=deleted, user_id=user_id, platform=platform)
    return jsonify({'tweets': tweets, 'total': total, 'page': page, 'per_page': per_page})


@app.route('/api/ps')
def api_ps():
    """PS图 tab：返回正文含 'PS图' 或手动标记的非删除内容。"""
    tweets = DB.get_ps_tweets()
    _attach_annotations(tweets)
    return jsonify(tweets)


@app.route('/api/notes')
def api_notes():
    """收藏与笔记 tab：筛选收藏和有划线评论的非删除内容，按微博去重。"""
    try:
        tweets = DB.get_saved_tweets(
            kind=request.args.get('kind', 'all'),
            q=request.args.get('q', ''),
            platform=request.args.get('platform', 'all'),
            start_date=request.args.get('start_date', ''),
            end_date=request.args.get('end_date', ''),
        )
    except ValueError as e:
        return jsonify({'error': str(e)}), 400
    _attach_annotations(tweets)
    return jsonify(tweets)


@app.route('/api/search')
def api_search():
    """全局搜索：微博正文/转发原文/评论/划线笔记。

    关键词 >=3 字走 FTS5 MATCH（trigram 索引），<3 字走业务表 LIKE。
    """
    q = (request.args.get('q') or '').strip()
    if not q:
        return jsonify({'results': [], 'total': 0, 'page': 1,
                        'per_page': 20, 'query': '', 'elapsed_ms': 0.0})

    page = request.args.get('page', 1, type=int)
    per_page = request.args.get('per_page', 20, type=int)
    source_type = request.args.get('source_type', 'all')
    start_date = request.args.get('start_date') or None
    end_date = request.args.get('end_date') or None

    t0 = time.time()
    try:
        out = DB.search(q, page=page, per_page=per_page,
                        source_type=source_type,
                        start_date=start_date, end_date=end_date)
    except Exception as e:
        app.logger.exception('search failed')
        return jsonify({'error': '搜索失败，请稍后重试'}), 500

    # Search results are rendered by the same renderCard() as the normal list,
    # which needs annotations_list for the right-side notes panel.
    _attach_annotations(out['results'])
    out['query'] = q
    out['elapsed_ms'] = round((time.time() - t0) * 1000, 1)
    return jsonify(out)


@app.route('/api/search/reindex', methods=['POST'])
def api_search_reindex():
    """重建全文索引（数据漂移或首次升级时手工触发）。"""
    try:
        n = DB.rebuild_search_index()
    except Exception as e:
        app.logger.exception('reindex failed')
        return jsonify({'error': '重建索引失败，请查看服务端日志'}), 500
    DB.insert_log('search', 'reindex', detail=f'rows={n}', status='success')
    return jsonify({'ok': True, 'indexed': n})


@app.route('/api/tweets/<tweet_id>')
def api_get_tweet(tweet_id):
    tweet = DB.get_tweet(tweet_id)
    if tweet is None:
        return jsonify({'error': 'tweet not found'}), 404
    tweet['is_favorited'] = tweet_id in DB.get_favorite_ids([tweet_id])
    tweet.update(DB.get_ps_states([tweet_id])[tweet_id])
    # Match the crawl response: expanding a card must not silently switch from
    # heat order to chronological order just because the comments came from the DB.
    comments = DB.get_comments(tweet_id, sort='hot')
    counts = DB.get_comment_counts([tweet_id])[tweet_id]
    return jsonify({'tweet': tweet, 'comments': comments, 'comment_counts': counts})


@app.route('/api/tweets/<tweet_id>/favorite', methods=['PUT'])
def api_set_favorite(tweet_id):
    data = request.get_json(silent=True)
    if not isinstance(data, dict) or type(data.get('is_favorited')) is not bool:
        return jsonify({'error': 'is_favorited 必须为布尔值'}), 400
    result = DB.set_favorite(tweet_id, data['is_favorited'])
    if result is None:
        return jsonify({'error': 'tweet not found'}), 404
    DB.insert_log('tweet', 'favorite' if result else 'unfavorite',
                  detail=f'tweet={tweet_id}', status='success', user='web')
    return jsonify({'id': tweet_id, 'is_favorited': result})


@app.route('/api/tweets/<tweet_id>/ps', methods=['PUT'])
def api_set_ps_mark(tweet_id):
    data = request.get_json(silent=True)
    if not isinstance(data, dict) or type(data.get('is_ps_manual')) is not bool:
        return jsonify({'error': 'is_ps_manual 必须为布尔值'}), 400
    result = DB.set_ps_mark(tweet_id, data['is_ps_manual'])
    if result is None:
        return jsonify({'error': 'tweet not found'}), 404
    DB.insert_log('tweet', 'mark_ps' if data['is_ps_manual'] else 'unmark_ps',
                  detail=f'tweet={tweet_id}', status='success', user='web')
    return jsonify({'id': tweet_id, **result})


@app.route('/api/tweets/<tweet_id>', methods=['DELETE'])
def api_delete_tweet(tweet_id):
    count = DB.batch_delete([tweet_id])
    DB.insert_log('tweet', 'delete', detail=f'tweet={tweet_id} count={count}',
                   status='success', user='web')
    return jsonify({'deleted': count})


@app.route('/api/tweets/batch-delete', methods=['DELETE'])
def api_batch_delete():
    data = request.get_json()
    if data is None:
        return jsonify({'error': 'invalid JSON'}), 400
    ids = data.get('ids', [])
    count = DB.batch_delete(ids)
    DB.insert_log('tweet', 'batch_delete', detail=f'ids={len(ids)} count={count}',
                   status='success', user='web')
    return jsonify({'deleted': count})


@app.route('/api/tweets/restore', methods=['POST'])
def api_restore():
    data = request.get_json()
    if data is None:
        return jsonify({'error': 'invalid JSON'}), 400
    ids = data.get('ids', [])
    count = DB.restore_tweets(ids)
    DB.insert_log('tweet', 'restore', detail=f'ids={len(ids)} count={count}',
                   status='success', user='web')
    return jsonify({'restored': count})


@app.route('/api/tweets/<tweet_id>/annotations')
def api_get_annotations(tweet_id):
    return jsonify(DB.get_annotations(tweet_id))


@app.route('/api/tweets/<tweet_id>/annotations', methods=['POST'])
def api_create_annotation(tweet_id):
    tweet = DB.get_tweet(tweet_id)
    if tweet is None:
        return jsonify({'error': 'tweet not found'}), 404
    data = request.get_json()
    if not data or 'selected_text' not in data:
        return jsonify({'error': 'missing selected_text'}), 400
    item = {
        'id': str(uuid.uuid4()),
        'tweet_id': tweet_id,
        'start_offset': data.get('start_offset', 0),
        'end_offset': data.get('end_offset', 0),
        'selected_text': data.get('selected_text', ''),
        'comment': data.get('comment', ''),
        'field': data.get('field', 'content'),
        'ranges': data.get('ranges'),
    }
    result = DB.insert_annotation(item)
    DB.insert_log('annotation', 'create',
                   detail=f'tweet={tweet_id} text={data.get("selected_text","")[:30]}',
                   status='success', user='web')
    return jsonify(result), 201


@app.route('/api/annotations/<ann_id>')
def api_get_annotation(ann_id):
    result = DB.get_annotation(ann_id)
    if result is None:
        return jsonify({'error': 'annotation not found'}), 404
    return jsonify(result)


@app.route('/api/annotations/<ann_id>', methods=['PUT'])
def api_update_annotation(ann_id):
    data = request.get_json()
    if not data or 'comment' not in data:
        return jsonify({'error': 'missing comment'}), 400
    result = DB.update_annotation(ann_id, data['comment'])
    if result is None:
        return jsonify({'error': 'annotation not found'}), 404
    DB.insert_log('annotation', 'update',
                   detail=f'ann={ann_id} comment={data["comment"][:30]}',
                   status='success', user='web')
    return jsonify(result)


@app.route('/api/annotations/<ann_id>', methods=['DELETE'])
def api_delete_annotation(ann_id):
    deleted = DB.delete_annotation(ann_id)
    if not deleted:
        return jsonify({'error': 'annotation not found'}), 404
    DB.insert_log('annotation', 'delete', detail=f'ann={ann_id}',
                   status='success', user='web')
    return jsonify({'deleted': True})


_IMG_EXT = {'jpeg': 'jpg', 'jpg': 'jpg', 'png': 'png', 'gif': 'gif', 'webp': 'webp'}


def _image_ext(ctype):
    return _IMG_EXT.get(ctype.split('/')[-1], 'png')


@app.route('/api/upload', methods=['POST'])
def api_upload():
    """上传剪贴板图片到阿里云 OSS，返回可访问 URL。"""
    f = request.files.get('file')
    if f is None:
        return jsonify({'error': '缺少文件'}), 400
    ctype = (f.content_type or '').lower()
    if not ctype.startswith('image/'):
        return jsonify({'error': '仅支持图片文件'}), 400
    data = f.read()
    if len(data) > 8 * 1024 * 1024:
        return jsonify({'error': '图片大小超过 8MB'}), 400
    cfg = _oss_config()
    missing = [k for k in ('access_key_id', 'access_key_secret', 'bucket', 'endpoint')
               if not cfg.get(k)]
    if missing:
        return jsonify({'error': '请先在设置中配置 OSS'}), 400
    key = 'annotations/%s.%s' % (uuid.uuid4().hex, _image_ext(ctype))
    try:
        import oss2
        auth = oss2.Auth(cfg['access_key_id'], cfg['access_key_secret'])
        bucket = oss2.Bucket(auth, 'https://' + cfg['endpoint'], cfg['bucket'])
        bucket.put_object(key, data, headers={'Content-Type': ctype})
    except Exception as e:
        logger.exception('OSS upload failed')
        DB.insert_log('annotation', 'upload_error', detail=str(e)[:100],
                      status='error', user='web')
        return jsonify({'error': 'OSS 上传失败: %s' % e}), 500
    prefix = cfg.get('url_prefix') or 'https://%s.%s/' % (cfg['bucket'], cfg['endpoint'])
    url = prefix.rstrip('/') + '/' + key
    DB.insert_log('annotation', 'upload', detail=key, status='success', user='web')
    return jsonify({'url': url})


def _crawl_single_xueqiu_comments(tweet_id):
    """Crawl comments for one xueqiu tweet via api.xueqiu.com v3 (最热 order).

    Fetches the server-sorted "最热" comments, keeps the top
    MAX_XUEQIU_COMMENTS top-level comments with their replies, and replaces
    any previously stored xueqiu comments.
    """
    cookie = DB.get_config('xq_cookie', '')
    if not cookie:
        return jsonify({'error': '未配置雪球 Cookie'}), 400
    xq_id = tweet_id[2:] if tweet_id.startswith('xq') else tweet_id

    headers = {
        'User-Agent': XUEQIU_UA,
        'Cookie': cookie,
        'Referer': 'https://xueqiu.com/',
        'X-Requested-With': 'XMLHttpRequest',
        'Accept': 'application/json, text/plain, */*',
        'Accept-Language': 'zh-CN,zh;q=0.9',
    }

    comments_before = DB.get_xueqiu_source_comment_ids(tweet_id)
    try:
        all_comments, pages = _fetch_xueqiu_comments_v3(xq_id, headers, hot=True)
        for cm in all_comments[:MAX_XUEQIU_COMMENTS]:
            declared = int(cm.get('comment_reply_count') or 0)
            embedded = len(cm.get('child_comments') or [])
            if declared > embedded:
                cm['child_comments'] = _fetch_xueqiu_child_comments_v3(
                    cm.get('id'), xq_id, headers)
    except RuntimeError as e:
        return jsonify({'error': str(e)}), 502
    items = _select_top_xueqiu_items(all_comments, tweet_id)
    if items:
        DB.delete_xueqiu_comments(tweet_id)
    DB.batch_insert_comments(items, xueqiu_tweet_id=tweet_id)
    comments = DB.get_comments(tweet_id, sort='hot')
    counts = DB.get_comment_counts([tweet_id])[tweet_id]
    new_count = len({str(item['_id']) for item in items} - comments_before)
    DB.insert_log('crawl', 'single_xueqiu_comment_crawl',
                   detail=f'tweet={tweet_id} new={new_count} total={counts["total"]} '
                          f'top={counts["top_level"]} replies={counts["replies"]} pages={pages}',
                   status='success', user='web')
    return jsonify({'count': len(comments), 'new_count': new_count,
                    'comment_counts': counts, 'comments': comments})


@app.route('/api/tweets/<tweet_id>/crawl-comments', methods=['POST'])
def api_crawl_comments(tweet_id):
    """Crawl hot-sorted comments for a single tweet on demand.

    Weibo tweets use the scrapy comment spider; xueqiu tweets use the
    api.xueqiu.com comments endpoint (bypasses main-domain WAF).
    """
    tweet = DB.get_tweet(tweet_id)
    if tweet is None:
        return jsonify({'error': 'tweet not found'}), 404

    if tweet.get('platform') == 'xueqiu':
        return _crawl_single_xueqiu_comments(tweet_id)

    mblogid = tweet.get('mblogid')
    if not mblogid:
        return jsonify({'error': 'tweet has no mblogid'}), 400

    script_dir = os.path.dirname(os.path.abspath(__file__))
    cookie = DB.get_config('cookie', '')
    if not cookie:
        return jsonify({'error': '未配置 Cookie'}), 400
    cookie_path = os.path.join(script_dir, 'cookie.txt')
    with open(cookie_path, 'w') as f:
        f.write(cookie.strip())

    comments_before = DB.get_comment_ids(tweet_id)

    items_file = tempfile.NamedTemporaryFile(
        suffix='.json', mode='w', delete=False, dir=script_dir)
    items_path = items_file.name
    items_file.close()
    cmd = [
        sys.executable, '-m', 'scrapy', 'crawl', 'comment',
        '-a', 'tweet_ids=%s' % mblogid,
        '-a', 'flow=0',
        '-s', 'LOG_LEVEL=INFO',
        '-o', items_path,
    ]
    try:
        proc = subprocess.run(cmd, cwd=script_dir, capture_output=True, text=True, timeout=120)
    except subprocess.TimeoutExpired:
        _safe_remove(items_path)
        DB.insert_log('crawl', 'single_comment_crawl',
                       detail=f'tweet={tweet_id}', status='failed', user='web')
        return jsonify({'error': '抓取超时'}), 504

    spider_output = (proc.stdout or '') + (proc.stderr or '')
    if 'ok=-100' in spider_output or 'not logged in' in spider_output.lower():
        _safe_remove(items_path)
        DB.insert_log('crawl', 'single_comment_crawl',
                       detail=f'tweet={tweet_id}', status='failed', user='web')
        return jsonify({'error': 'Cookie 已过期，请更新 Cookie'}), 400

    if proc.returncode != 0:
        _safe_remove(items_path)
        tail = spider_output[-500:] if spider_output else ''
        DB.insert_log('crawl', 'single_comment_crawl',
                       detail=f'tweet={tweet_id} returncode={proc.returncode}',
                       status='failed', user='web')
        return jsonify({'error': f'scrapy failed (returncode={proc.returncode})', 'output': tail}), 500

    try:
        items = _read_comment_items(items_path, spider_output)
    except _CommentCrawlError as e:
        _safe_remove(items_path)
        DB.insert_log('crawl', 'single_comment_crawl',
                      detail=f'tweet={tweet_id} code={e.code}', status='failed', user='web')
        return jsonify({'error': str(e), 'code': e.code}), 400 if e.code == 'cookie_expired' else 502

    try:
        DB.batch_insert_comments(items)
    except Exception as e:
        _safe_remove(items_path)
        DB.insert_log('crawl', 'single_comment_crawl',
                       detail=f'tweet={tweet_id} read/insert failed: {e}',
                       status='failed', user='web')
        return jsonify({'error': f'读取或写入数据失败: {e}'}), 500

    _safe_remove(items_path)
    comments = DB.get_comments(tweet_id, sort='hot')
    counts = DB.get_comment_counts([tweet_id])[tweet_id]
    new_count = len({str(item['_id']) for item in items} - comments_before)
    DB.insert_log('crawl', 'single_comment_crawl',
                   detail=f'tweet={tweet_id} new={new_count} total={counts["total"]} '
                          f'top={counts["top_level"]} replies={counts["replies"]}',
                   status='success', user='web')
    return jsonify({'count': len(comments), 'new_count': new_count,
                    'comment_counts': counts, 'comments': comments})


@app.route('/api/crawl', methods=['POST'])
def api_crawl():
    if SCHEDULER is None:
        return jsonify({'status': 'started', 'message': 'Scheduler disabled (test mode)'})
    data = request.get_json(silent=True) or {}
    user_id = data.get('user_id')  # optional: crawl only one user
    DB.insert_log('crawl', 'manual_full', detail=f'user_id={user_id}', user='web')
    result = SCHEDULER.manual_crawl(user_id=user_id)
    return jsonify(result)


@app.route('/api/crawl/incremental', methods=['POST'])
def api_crawl_incremental():
    if SCHEDULER is None:
        return jsonify({'status': 'started', 'message': 'Scheduler disabled (test mode)'})
    DB.insert_log('crawl', 'manual_incremental', user='web')
    result = SCHEDULER.manual_incremental()
    return jsonify(result)


@app.route('/api/crawl/xueqiu', methods=['POST'])
def api_crawl_xueqiu():
    if SCHEDULER is None:
        return jsonify({'status': 'error', 'message': 'Scheduler not available'})
    data = request.get_json(silent=True) or {}
    mode = data.get('mode', 'full')
    user_id = data.get('user_id')
    detail = f'mode={mode} user_id={user_id}' if user_id else f'mode={mode}'
    DB.insert_log('crawl', 'xueqiu_' + mode, detail=detail, user='web')
    return jsonify(SCHEDULER.manual_xueqiu(mode=mode, user_id=user_id))


@app.route('/api/crawl/xueqiu-comments', methods=['POST'])
def api_crawl_xueqiu_comments():
    if SCHEDULER is None:
        return jsonify({'status': 'error', 'message': 'Scheduler not available'})
    data = request.get_json(silent=True) or {}
    if not isinstance(data, dict):
        return jsonify({'status': 'error', 'message': '请求格式错误'}), 400
    mode = data.get('mode', 'ps')
    user_id = data.get('user_id')
    if mode not in ('ps', 'missing', 'incremental', 'all'):
        return jsonify({'status': 'error', 'message': '无效的雪球评论抓取模式'}), 400
    if mode == 'missing' and not str(user_id or '').isdigit():
        return jsonify({'status': 'error', 'message': '补评论需指定雪球博主'}), 400
    detail = f'mode={mode} user_id={user_id}' if user_id else f'mode={mode}'
    limit = data.get('limit')
    if 'limit' in data:
        if mode != 'missing' or type(limit) is not int or limit < 1:
            return jsonify({'status': 'error', 'message': '仅补评论可指定正整数 limit'}), 400
        detail += f' limit={limit}'
    DB.insert_log('crawl', 'xueqiu_comments_' + mode, detail=detail, user='web')
    return jsonify(SCHEDULER.manual_xueqiu_comments(mode=mode, user_id=user_id, limit=limit))


def _read_log_tail(max_lines=200, log_file=None):
    """Read the last max_lines non-empty lines from crawl.log for polling display."""
    if log_file is None:
        log_file = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'crawl.log')
    try:
        size = os.path.getsize(log_file)
        with open(log_file, 'rb') as f:
            if size > 32 * 1024:
                f.seek(size - 32 * 1024)
            data = f.read().decode('utf-8', errors='replace')
        lines = [line for line in data.split('\n') if line.strip()]
        return lines[-max_lines:]
    except OSError:
        return []


def _cookie_expired_from_status(status):
    """Derive cookie-expired flag from crawl status.

    Returns True if any crawl reported the cookie-expired error.
    """
    for key in ('tweet', 'comment', 'xueqiu', 'xueqiu_comment'):
        result = (status.get(key) or {}).get('last_result') or {}
        error = result.get('error') or ''
        if 'Cookie 已过期' in error:
            return True
    return False


# Cache the liveness probe so a 3s poll loop doesn't hammer weibo.com.
_cookie_probe_cache = {'ts': 0, 'alive': None}


def _cookie_alive_probe():
    """Probe real cookie liveness (cached ~5min). Returns True/False/None."""
    now = time.time()
    if now - _cookie_probe_cache['ts'] < 300:
        return _cookie_probe_cache['alive']
    try:
        from keepalive import check_cookie_alive
        cookie = DB.get_config('cookie', '') or ''
        uids = _get_user_ids()
        uid = uids[0] if uids else '3962719063'
        alive = check_cookie_alive(cookie, uid)
    except Exception as e:
        logger.warning("Cookie liveness probe failed: %s", e)
        alive = None
    _cookie_probe_cache['ts'] = now
    _cookie_probe_cache['alive'] = alive
    return alive


def _clear_cookie_expired_state():
    """A fresh cookie was just saved: drop stale signals of the old cookie's death.

    Both the 5-minute liveness-probe cache and the scheduler's last crawl
    results may still say "cookie expired" after the old cookie died. Without
    clearing them, /api/crawl/status keeps returning cookie_expired (and the
    frontend keeps showing the modal) until the next crawl happens to run.
    """
    _cookie_probe_cache['ts'] = 0
    _cookie_probe_cache['alive'] = None
    if SCHEDULER is not None:
        clear = getattr(SCHEDULER, 'clear_last_results', None)
        if clear:
            clear()


@app.route('/api/crawl/status')
def api_crawl_status():
    if SCHEDULER is None:
        status = {
            'tweet': {'running': False, 'last_result': None},
            'comment': {'running': False, 'last_result': None},
            'xueqiu': {'running': False, 'last_result': None},
        }
    else:
        status = SCHEDULER.status
    status['cookie_expired'] = _cookie_expired_from_status(status) or _cookie_alive_probe() is False
    status['logs'] = _read_log_tail()
    return jsonify(status)


@app.route('/api/crawl/cancel', methods=['POST'])
def api_crawl_cancel():
    if SCHEDULER is None:
        return jsonify({'status': 'error', 'message': 'Scheduler not available'})
    DB.insert_log('crawl', 'cancel', user='web')
    return jsonify(SCHEDULER.cancel())


@app.route('/api/logs')
def api_logs():
    """Return paginated operation logs."""
    page = request.args.get('page', 1, type=int)
    per_page = request.args.get('per_page', 50, type=int)
    category = request.args.get('category') or None
    return jsonify(DB.get_logs(page=page, per_page=per_page, category=category))


def _mask_secret(s):
    """打码密钥：短密钥全掩码，长密钥保留首尾 4 位。"""
    s = s or ''
    if not s:
        return ''
    if len(s) <= 8:
        return '*' * len(s)
    return s[:4] + '*' * (len(s) - 8) + s[-4:]


def _oss_config():
    return {
        'access_key_id': DB.get_config('oss_access_key_id', ''),
        'access_key_secret': DB.get_config('oss_access_key_secret', ''),
        'bucket': DB.get_config('oss_bucket', ''),
        'endpoint': DB.get_config('oss_endpoint', ''),
        'url_prefix': DB.get_config('oss_url_prefix', ''),
    }


@app.route('/api/config', methods=['GET'])
def api_get_config():
    from keepalive import get_alf_expiry
    cookie = DB.get_config('cookie', '')
    masked = cookie[:20] + '...' + cookie[-10:] if len(cookie) > 30 else cookie
    xq_cookie = DB.get_config('xq_cookie', '')
    xq_masked = xq_cookie[:20] + '...' + xq_cookie[-10:] if len(xq_cookie) > 30 else xq_cookie
    config = _get_schedule_config()
    alf_ts = get_alf_expiry(cookie)
    cookie_expiry = None
    cookie_days_left = None
    if alf_ts:
        from datetime import datetime as _dt
        cookie_expiry = _dt.fromtimestamp(alf_ts).strftime('%Y-%m-%d %H:%M:%S')
        cookie_days_left = round((alf_ts - time.time()) / 86400, 1)
    xq_user_ids = _get_xq_user_ids()
    return jsonify({
        'user_ids': _get_user_ids(),
        'cookie': cookie,
        'cookie_masked': masked,
        'cookie_expiry': cookie_expiry,
        'cookie_days_left': cookie_days_left,
        'xq_cookie': xq_cookie,
        'xq_cookie_masked': xq_masked,
        'xq_user_id': xq_user_ids[0] if xq_user_ids else '',
        'xq_user_ids': xq_user_ids,
        'authors': {
            'weibo': DB.get_authors('weibo'),
            'xueqiu': DB.get_authors('xueqiu'),
        },
        'start_date': DB.get_config('start_date', ''),
        'end_date': DB.get_config('end_date', ''),
        'oss_access_key_id': DB.get_config('oss_access_key_id', ''),
        'oss_access_key_secret_masked': _mask_secret(DB.get_config('oss_access_key_secret', '')),
        'oss_bucket': DB.get_config('oss_bucket', ''),
        'oss_endpoint': DB.get_config('oss_endpoint', ''),
        'oss_url_prefix': DB.get_config('oss_url_prefix', ''),
        **config,
    })


@app.route('/api/config', methods=['POST'])
def api_set_config():
    data = request.get_json()
    if not data:
        return jsonify({'error': 'invalid JSON'}), 400
    if 'xq_user_ids' in data:
        try:
            validated_xq_ids = _normalize_xq_user_ids(data['xq_user_ids'])
        except ValueError as e:
            return jsonify({'error': str(e)}), 400
    elif 'xq_user_id' in data:
        uid = str(data['xq_user_id'] or '').strip()
        if uid and not uid.isdigit():
            return jsonify({'error': f'雪球用户 ID 必须为纯数字: {uid}'}), 400
        validated_xq_ids = [uid] if uid else []
    else:
        validated_xq_ids = None

    updated = {}
    if 'cookie' in data:
        DB.set_config('cookie', data['cookie'])
        updated['cookie'] = True
        DB.insert_log('config', 'set_cookie', status='success', user='web')
        _clear_cookie_expired_state()
    if 'xq_cookie' in data:
        DB.set_config('xq_cookie', data['xq_cookie'])
        updated['xq_cookie'] = True
        DB.insert_log('config', 'set_xq_cookie', status='success', user='web')
    if validated_xq_ids is not None:
        first_uid = validated_xq_ids[0] if validated_xq_ids else ''
        DB.set_config('xq_user_ids', validated_xq_ids)
        DB.set_config('xq_user_id', first_uid)
        updated['xq_user_ids'] = validated_xq_ids
        updated['xq_user_id'] = first_uid
        DB.insert_log('config', 'set_xq_user_ids',
                       detail=str(validated_xq_ids), status='success', user='web')
    if 'user_ids' in data:
        user_ids = data['user_ids']
        if isinstance(user_ids, str):
            user_ids = [uid.strip() for uid in user_ids.split(',') if uid.strip()]
        DB.set_config('user_ids', user_ids)
        updated['user_ids'] = user_ids
        DB.insert_log('config', 'set_user_ids',
                       detail=str(user_ids), status='success', user='web')
    if 'start_date' in data:
        DB.set_config('start_date', data['start_date'])
        updated['start_date'] = data['start_date']
    if 'end_date' in data:
        DB.set_config('end_date', data['end_date'])
        updated['end_date'] = data['end_date']
    oss_fields = {
        'oss_access_key_id': None,
        'oss_access_key_secret': None,
        'oss_bucket': None,
        'oss_endpoint': None,
        'oss_url_prefix': None,
    }
    for key in oss_fields:
        if key in data and data[key] is not None:
            DB.set_config(key, str(data[key]))
            updated[key] = data[key]
    if 'oss_access_key_id' in updated or 'oss_bucket' in updated or 'oss_endpoint' in updated:
        DB.insert_log('config', 'set_oss', status='success', user='web')
    schedule_keys = {
        'schedule_enabled': bool,
        'schedule_start_hour': int,
        'schedule_end_hour': int,
        'tweet_interval_minutes': int,
        'comment_interval_minutes': int,
    }
    schedule_changed = False
    for key, caster in schedule_keys.items():
        if key in data:
            val = caster(data[key])
            DB.set_config(key, str(val) if key == 'schedule_enabled' else val)
            updated[key] = val
            schedule_changed = True
    if schedule_changed and SCHEDULER:
        SCHEDULER.update_config(_get_schedule_config())
        DB.insert_log('schedule', 'config_update',
                       detail=str({k: updated.get(k) for k in schedule_keys if k in updated}),
                       status='success', user='web')
    if updated:
        return jsonify({'updated': True, **updated})
    return jsonify({'error': 'no valid field provided'}), 400


@app.route('/api/export')
def api_export():
    """Return all undeleted tweets with comments for PDF export, optional time range."""
    start = request.args.get('start', '')
    end = request.args.get('end', '')
    format = request.args.get('format', 'json')
    tweets = DB.get_tweets(page=1, per_page=10000, sort='desc', deleted='exclude')
    results = []
    for t in tweets:
        if start and t.get('created_at', '') < start:
            continue
        if end and t.get('created_at', '') > end + ' 23:59:59':
            continue
        t['comments_list'] = DB.get_comments(t['id'])
        results.append(t)

    if format == 'html':
        DB.insert_log('export', 'pdf_html',
                       detail=f'range={start}~{end} tweets={len(results)}',
                       status='success', user='web')
        return _render_export_html(results, start, end)
    if format == 'pdf':
        DB.insert_log('export', 'pdf_export',
                       detail=f'range={start}~{end} tweets={len(results)}',
                       status='success', user='web')
        return _render_export_pdf(results, start, end)
    return jsonify(results)


def _render_export_html(tweets, start, end):
    from html import escape
    range_text = f'{start} ~ {end}' if start and end else '全部'

    def _comment_user_name(c):
        cu = c.get('comment_user', {})
        if isinstance(cu, dict):
            return str(cu.get('nick_name', '用户'))
        return str(cu)

    cards = []
    for t in tweets:
        pics = t.get('pic_urls', []) or []
        retweet_pics = t.get('retweet_pic_urls', []) or []
        comments = t.get('comments_list', [])

        img_tags = ''.join('<img src="%s">' % escape(p) for p in pics)
        retweet_html = ''
        if t.get('retweet_content'):
            retweet_imgs = ''.join('<img src="%s">' % escape(p) for p in retweet_pics)
            retweet_html = (
                '<div class="retweet-block">'
                '<span class="retweet-user">@%s</span>: %s%s'
                '</div>'
            ) % (escape(str(t.get('retweet_user', ''))), escape(str(t.get('retweet_content', ''))), retweet_imgs)

        comment_html = ''
        if comments:
            comment_items = []
            for c in comments:
                comment_items.append(
                    '<div class="comment"><span class="comment-user">%s</span>: %s</div>'
                    % (escape(_comment_user_name(c)), escape(str(c.get('content', ''))))
                )
            comment_html = '<div class="comments">%s</div>' % ''.join(comment_items)

        card = (
            '<div class="card">'
            '<div class="card-meta">%s | %s | %s | %s</div>'
            '<div class="card-content">%s</div>%s%s'
            '<div class="stats">转发 %s | 评论 %s | 赞 %s</div>%s'
            '</div>'
        ) % (
            escape(str(t.get('screen_name', ''))),
            escape(str(t.get('created_at', ''))),
            escape(str(t.get('source', ''))),
            escape(str(t.get('ip_location', ''))),
            escape(str(t.get('content', ''))),
            img_tags,
            retweet_html,
            t.get('reposts_count', 0), t.get('comments_count', 0), t.get('attitudes_count', 0),
            comment_html,
        )
        cards.append(card)

    html = '''<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="UTF-8"><title>微博导出</title>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Noto+Sans+SC:wght@400;700&display=swap">
<style>
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:"Noto Sans SC","PingFang SC","Hiragino Sans GB","Microsoft YaHei",-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#fff;color:#333;padding:20px}
h1{font-size:18px;margin-bottom:4px}
.subtitle{font-size:12px;color:#888;margin-bottom:16px}
.card{border:1px solid #e0e0e0;border-radius:8px;padding:12px;margin-bottom:10px}
.card img{max-width:200px;max-height:200px;margin:4px;border-radius:4px;display:inline-block}
.card-meta{color:#999;font-size:11px;margin-bottom:6px}
.card-content{line-height:1.7;margin-bottom:8px;font-size:14px;color:#222}
.retweet-block{background:#f5f5f5;border-left:3px solid #ddd;padding:8px 10px;margin:6px 0;border-radius:4px;font-size:13px;color:#555}
.retweet-block img{max-width:150px;max-height:150px}
.retweet-user{color:#e67e22}
.comments{margin-top:8px;border-top:1px solid #eee;padding-top:6px}
.comment{font-size:12px;padding:3px 0;color:#444}
.comment-user{color:#e67e22}
.stats{display:flex;gap:16px;font-size:12px;color:#888;margin-top:6px}
@media print{body{padding:0}.no-print{display:none}}
</style></head><body>
<div class="no-print" style="margin-bottom:12px;">
  <button onclick="window.print()" style="padding:8px 20px;font-size:14px;cursor:pointer;background:#4a9eff;color:#fff;border:none;border-radius:6px;">打印 / 保存为 PDF</button>
  <span style="color:#888;font-size:12px;margin-left:8px;">或按 Ctrl+P (Mac: Cmd+P)</span>
</div>
<h1>微博导出</h1><div class="subtitle">范围: %s | 共 %d 条微博</div>
%s
</body></html>''' % (range_text, len(tweets), ''.join(cards))
    return html


def _get_chrome_path():
    """探测 Chrome/Chromium 可执行路径，环境变量优先。"""
    env_path = os.environ.get('CHROME_PATH')
    if env_path and os.path.exists(env_path):
        return env_path
    mac_path = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
    if os.path.exists(mac_path):
        return mac_path
    for name in ['google-chrome', 'google-chrome-stable', 'chromium', 'chromium-browser']:
        found = shutil.which(name)
        if found:
            return found
    raise RuntimeError('未找到 Chrome/Chromium，请设置 CHROME_PATH 环境变量')


def _render_export_pdf(tweets, start, end):
    """Generate PDF using headless Chrome with embedded CJK fonts."""
    import tempfile
    html_str = _render_export_html(tweets, start, end)
    # Write HTML to temp file for Chrome to render
    with tempfile.NamedTemporaryFile(suffix='.html', mode='w', encoding='utf-8', delete=False) as f:
        f.write(html_str)
        html_path = f.name
    pdf_path = html_path.replace('.html', '.pdf')
    chrome_path = _get_chrome_path()
    try:
        subprocess.run(
            [chrome_path, '--headless', '--disable-gpu', '--no-pdf-header-footer',
             f'--print-to-pdf={pdf_path}', '--virtual-time-budget=10000',
             f'file://{html_path}'],
            timeout=30, capture_output=True
        )
        with open(pdf_path, 'rb') as f:
            pdf_bytes = f.read()
    finally:
        for p in (html_path, pdf_path):
            try:
                os.unlink(p)
            except OSError:
                pass
    filename = f'weibo_export_{start}_{end}.pdf' if start and end else 'weibo_export.pdf'
    return Response(
        pdf_bytes,
        mimetype='application/pdf',
        headers={'Content-Disposition': f'attachment; filename="{filename}"'}
    )


@app.route('/api/stats')
def api_stats():
    return jsonify(DB.stats())


@app.errorhandler(404)
def not_found(e):
    return jsonify({'error': 'not found'}), 404


def create_app(db_path=None, debug=False):
    global DB, SCHEDULER
    DB = TweetDB(db_path)
    # Seed default config values on first run
    if DB.get_config('cookie', None) is None:
        DB.set_config('cookie', '')
    if not DB.get_config('user_ids', None):
        DB.set_config('user_ids', DEFAULT_USER_IDS)
    # One-time migration: trash retweets of other users' content
    if not DB.get_config('retweet_trash_migrated'):
        DB.migrate_retweet_trash()
        DB.set_config('retweet_trash_migrated', True)
    # Graceful shutdown: checkpoint WAL and close DB
    import atexit
    def _cleanup():
        try:
            if DB:
                DB.conn.execute("PRAGMA wal_checkpoint(TRUNCATE)")
                DB.close()
        except:
            pass
    atexit.register(_cleanup)
    # Start scheduler only in the actual serving process:
    # - Production (debug=False): start here
    # - Dev with reloader (debug=True): start ONLY in reloaded child (WERKZEUG_RUN_MAIN=='true')
    if not debug or os.environ.get('WERKZEUG_RUN_MAIN') == 'true':
        if SCHEDULER is None and not app.config.get('SCHEDULER_DISABLED'):
            SCHEDULER = CrawlScheduler(_crawl_tweets, _crawl_comments,
                                       crawl_xueqiu_func=_crawl_xueqiu,
                                       crawl_xueqiu_comments_func=_crawl_xueqiu_comments)
            SCHEDULER._log_to_db = lambda cat, act, detail=None, status=None, user='scheduler': \
                DB.insert_log(cat, act, detail=detail, status=status, user=user)
            SCHEDULER._cleanup_old_logs = lambda days=15: DB.cleanup_old_logs(days)
            SCHEDULER.update_config(_get_schedule_config())
            SCHEDULER.start()
    return app
