"""Regression coverage for daily sync, retries, deduplication and timezone repair."""
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import threading
import time
from datetime import datetime, timedelta, timezone
from urllib.parse import parse_qs, urlparse

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'weibospider'))
import app
from db import TweetDB
from scheduler import CrawlScheduler


@pytest.fixture
def db(tmp_path, monkeypatch):
    with TweetDB(str(tmp_path / 'xueqiu.db')) as value:
        value.set_config('xq_cookie', 'test-cookie')
        value.set_config('xq_user_id', '42')
        monkeypatch.setattr(app, 'DB', value)
        monkeypatch.setattr(app, '_make_log_helpers', lambda *args: (lambda *_: None, None))
        monkeypatch.setattr(app.time, 'sleep', lambda *_: None)
        yield value


def status(sid, created='2026-11-03T16:30:00+00:00'):
    return {'id': sid, 'user_id': 42, 'text': '雪球正文',
            'created_at': int(datetime.fromisoformat(created).timestamp() * 1000)}


class Response:
    def __init__(self, data):
        self.data = data

    def __enter__(self):
        return self

    def __exit__(self, *args):
        pass

    def read(self):
        return json.dumps(self.data).encode()


@pytest.mark.parametrize('host_tz', ['UTC', 'Asia/Shanghai', 'America/New_York'])
def test_source_times_are_beijing_in_every_host_timezone(host_tz):
    old_tz = os.environ.get('TZ')
    try:
        os.environ['TZ'] = host_tz
        time.tzset()
        for item in (app._xueqiu_to_item(status(1)),
                     app._xueqiu_comment_to_item(status(2), 'xq1')):
            assert item['created_at'] == '2026-11-04 00:30:00'
            assert item['created_at_timezone'] == 'Asia/Shanghai'
    finally:
        if old_tz is None:
            os.environ.pop('TZ', None)
        else:
            os.environ['TZ'] = old_tz
        time.tzset()


def test_migration_is_explicit_atomic_and_repeat_safe(db):
    db.insert_tweet({'_id': 'xq1', 'content': '旧雪球', 'platform': 'xueqiu',
                     'created_at': '2026-11-03 16:30:00'})
    db.insert_tweet(app._xueqiu_to_item(status(2)))
    db.insert_tweet({'_id': 'weibo', 'content': '微博', 'created_at': '2026-11-03 16:30:00'})
    db.insert_comment({'_id': 'xc1', 'tweet_id': 'xq1', 'content': '旧评论',
                       'platform': 'xueqiu', 'created_at': '2026-11-03 17:00:00'})
    db.insert_comment(app._xueqiu_comment_to_item(status(2), 'xq1'))
    db.set_favorite('xq1', True)
    db.set_ps_mark('xq1', True)
    db.insert_annotation({'id': 'note', 'tweet_id': 'xq1', 'start_offset': 0,
                          'end_offset': 1, 'selected_text': '旧', 'comment': '笔记'})
    assert db.migrate_xueqiu_timestamps('UTC') == {'tweets': 1, 'comments': 1}
    assert db.get_tweet('xq1')['created_at'] == '2026-11-03 16:30:00'
    assert db.migrate_xueqiu_timestamps('UTC', apply=True) == {'tweets': 1, 'comments': 1}
    assert db.migrate_xueqiu_timestamps('UTC', apply=True) == {'tweets': 0, 'comments': 0}
    assert db.get_tweet('xq1')['created_at'] == '2026-11-04 00:30:00'
    assert db.get_tweet('xq2')['created_at'] == '2026-11-04 00:30:00'
    assert db.get_tweet('weibo')['created_at'] == '2026-11-03 16:30:00'
    assert db.conn.execute("SELECT created_at FROM comments WHERE id='xc1'").fetchone()[0] == '2026-11-04 01:00:00'
    assert db.get_favorite_ids(['xq1']) == {'xq1'}
    assert db.get_ps_states(['xq1'])['xq1']['is_ps_manual']
    assert db.get_annotations('xq1')[0]['comment'] == '笔记'
    assert db.conn.execute('PRAGMA foreign_key_check').fetchall() == []


def test_migration_rolls_back_both_tables_on_bad_legacy_date(db):
    db.insert_tweet({'_id': 'xq1', 'content': '旧', 'platform': 'xueqiu',
                     'created_at': '2026-11-03 16:30:00'})
    db.insert_comment({'_id': 'xc1', 'tweet_id': 'xq1', 'content': '旧',
                       'platform': 'xueqiu', 'created_at': 'bad'})
    with pytest.raises(ValueError):
        db.migrate_xueqiu_timestamps('UTC', apply=True)
    assert db.get_tweet('xq1')['created_at'] == '2026-11-03 16:30:00'
    assert db.get_tweet('xq1')['created_at_timezone'] is None


def test_repair_cli_backs_up_before_migrating(db, tmp_path):
    db.insert_tweet({'_id': 'xq1', 'content': '旧', 'platform': 'xueqiu',
                     'created_at': '2026-11-03 16:30:00'})
    backup = tmp_path / 'private' / 'before.db'
    script = Path(app.__file__).with_name('repair_xueqiu_timezone.py')
    result = subprocess.run([sys.executable, str(script), '--db', db.db_path,
                             '--legacy-timezone', 'UTC', '--apply', '--backup', str(backup)],
                            capture_output=True, text=True)
    assert result.returncode == 0, result.stderr
    assert backup.stat().st_mode & 0o777 == 0o600
    with sqlite3.connect(str(backup)) as old:
        assert old.execute("SELECT created_at FROM tweets WHERE id='xq1'").fetchone()[0] == '2026-11-03 16:30:00'
    assert db.get_tweet('xq1')['created_at'] == '2026-11-04 00:30:00'


def test_repeated_full_crawl_updates_instead_of_duplicating(db, monkeypatch):
    monkeypatch.setattr('urllib.request.urlopen', lambda *a, **kw: Response(
        {'statuses': [status(2), status(1)], 'maxPage': 1}))
    assert app._crawl_xueqiu()['stats']['new'] == 2
    db.set_favorite('xq1', True)
    db.set_ps_mark('xq1', True)
    db.batch_delete(['xq1'])
    result = app._crawl_xueqiu()
    assert result['stats'] == {'new': 0, 'updated': 2, 'pages': 1}
    assert db.count_tweets(platform='xueqiu', deleted='all') == 2
    assert db.get_favorite_ids(['xq1']) == {'xq1'}
    assert db.get_tweet('xq1')['deleted'] == 1
    assert db.conn.execute("SELECT COUNT(*) FROM search_index WHERE source_type='tweet'").fetchone()[0] == 2


def test_recrawl_repairs_legacy_time_without_shifting_again(db):
    item = app._xueqiu_to_item(status(1))
    db.insert_tweet({**item, 'created_at': '2026-11-03 16:30:00', 'created_at_timezone': None})
    assert db.insert_tweet(item) is False
    assert db.migrate_xueqiu_timestamps('UTC', apply=True)['tweets'] == 0
    assert db.get_tweet('xq1')['created_at'] == '2026-11-04 00:30:00'


def test_incremental_does_not_stop_at_pinned_post_or_lose_a_failed_page(db, monkeypatch):
    db.insert_tweet(app._xueqiu_to_item(status(100)))
    calls = []
    fail_page_two = [True]

    def fetch(req, **kw):
        page = int(parse_qs(urlparse(req.full_url).query)['page'][0])
        calls.append(page)
        if page == 2 and fail_page_two[0]:
            raise OSError('offline')
        ids = [1, 104, 103] if page == 1 else [102, 101, 100]
        return Response({'statuses': [status(i) for i in ids], 'maxPage': 2})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    assert app._crawl_xueqiu(mode='incremental')['status'] == 'failed'
    assert db.get_config('xq_timeline_checkpoint_42') == 'xq100'
    fail_page_two[0] = False
    calls.clear()
    result = app._crawl_xueqiu(mode='incremental')
    assert result['stats'] == {'new': 2, 'updated': 2, 'pages': 2}
    assert calls == [1, 2]
    assert db.get_tweet('xq101') is not None
    assert db.get_config('xq_timeline_checkpoint_42') == 'xq104'


def test_incremental_comments_keep_history_and_retry_older_new_posts(db, monkeypatch):
    db.insert_tweet(app._xueqiu_to_item(status(1, '2020-01-01T00:00:00+00:00')))
    db.insert_comment({'_id': 'xc99', 'tweet_id': 'xq1', 'content': '历史评论', 'platform': 'xueqiu'})
    monkeypatch.setattr('urllib.request.urlopen', lambda *a, **kw: Response({'error_code': '400016'}))
    assert app._crawl_xueqiu_comments(mode='incremental')['status'] == 'failed'
    assert db.get_comment_ids('xq1') == {'xc99'}
    assert db.get_xueqiu_tweets_for_comment_crawl(False, True) == [('xq1', '1')]
    monkeypatch.setattr('urllib.request.urlopen', lambda *a, **kw: Response(
        {'comments': [status(1)], 'next_max_id': -1}))
    assert app._crawl_xueqiu_comments(mode='incremental')['stats']['new'] == 1
    assert db.get_comment_ids('xq1') == {'xc1', 'xc99'}
    assert db.get_xueqiu_tweets_for_comment_crawl(False, True) == []


@pytest.mark.parametrize('order', [('1', '2'), ('2', '1')])
def test_shared_comments_stay_visible_on_both_original_and_repost(db, monkeypatch, order):
    for sid in order:
        post = status(int(sid), '2020-01-01T00:00:00+00:00')
        db.insert_tweet(app._xueqiu_to_item(post), queue_comment=False)
    # The repost starts at a reply to an absent parent. Both threads contain
    # the same upstream IDs, but expose them at different depths.
    reply = dict(status(20), in_reply_to_comment_id=10, reply_screenName='甲')
    child = dict(status(30), in_reply_to_comment_id=20)
    threads = {'1': [dict(status(10), child_comments=[reply, child])],
               '2': [dict(reply, child_comments=[child]), child]}
    monkeypatch.setattr(app, '_fetch_xueqiu_comments_v3',
                        lambda sid, headers, hot: (threads[sid], 1))
    for expected in (5, 0):
        new = 0
        for sid in order:
            db.queue_xueqiu_comments(['xq' + sid])
            result = app._crawl_xueqiu_comments(mode='incremental')
            assert result['status'] == 'completed'
            new += result['stats']['new']
        assert new == expected
        original, = db.get_comments('xq1', sort='hot')
        repost, = db.get_comments('xq2', sort='hot')
        assert len(original['sub_comments']) == 2
        assert repost['reply_comment']['user']['nick_name'] == '甲'
        assert len(repost['sub_comments']) == 1
        assert db.get_comment_ids('xq1').isdisjoint(db.get_comment_ids('xq2'))
        assert db.get_xueqiu_source_comment_ids('xq2') == {'xc20', 'xc30'}
        assert repost['sub_comments'][0]['parent_comment_id'] == repost['id']
        assert db.get_xueqiu_source_comment_ids('xq1') == {'xc10', 'xc20', 'xc30'}
    for tid in ('xq1', 'xq2'):
        docs = db.conn.execute("SELECT doc_id FROM search_index WHERE source_type='comment' AND tweet_id=?", (tid,))
        assert {row[0] for row in docs} == db.get_comment_ids(tid)


def test_incremental_comment_window_is_beijing_48h_and_all_post_types(db):
    now = datetime.now(timezone.utc)
    for sid, hours in [(1, 47), (2, 49)]:
        db.insert_tweet(app._xueqiu_to_item(status(sid, (now - timedelta(hours=hours)).isoformat())))
        db.batch_insert_comments([], xueqiu_tweet_id=f'xq{sid}')
    assert db.get_xueqiu_tweets_for_comment_crawl(False, True) == [('xq1', '1')]
    db.batch_delete(['xq1'])
    assert db.get_xueqiu_tweets_for_comment_crawl(False, True) == []


def test_weibo_comment_targets_never_include_xueqiu_ids(db):
    now = datetime.now(timezone.utc)
    db.insert_tweet(app._xueqiu_to_item(status(1, now.isoformat())))
    db.insert_tweet({'_id': 'weibo', 'mblogid': 'WeiboID', 'content': '微博',
                     'created_at': now.astimezone(timezone(timedelta(hours=8))).strftime('%Y-%m-%d %H:%M:%S')})
    assert db.get_tweets_for_comment_crawl() == [('weibo', 'WeiboID')]
    assert db.get_tweet_ids() == ['WeiboID']
    assert db.get_tweet_ids('2000-01-01', '2100-01-01') == ['WeiboID']
    for tid in ('xq1', 'weibo'):
        db.insert_comment({'_id': tid + '-comment', 'tweet_id': tid, 'content': '评论'})
    assert db.get_tweet_ids_with_enough_comments(1) == ['WeiboID']
    assert db.get_tweet_ids_with_enough_comments(1, '2000-01-01', '2100-01-01') == ['WeiboID']


def test_comment_network_failure_after_first_page_keeps_all_old_comments(db, monkeypatch):
    db.insert_tweet(app._xueqiu_to_item(status(1)))
    db.insert_comment({'_id': 'xc99', 'tweet_id': 'xq1', 'content': '旧', 'platform': 'xueqiu'})
    calls = []

    def fetch(req, **kw):
        calls.append(req.full_url)
        if len(calls) == 2:
            raise OSError('offline')
        return Response({'comments': [status(1)], 'next_max_id': 123})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    assert app._crawl_xueqiu_comments(mode='incremental')['status'] == 'failed'
    assert db.get_comment_ids('xq1') == {'xc99'}


def test_daily_job_and_manual_incremental_run_posts_before_comments(monkeypatch):
    events = []
    def posts(sch, **kw):
        events.append(('posts', kw['mode']))
        return {'status': 'completed'}
    def comments(sch, **kw):
        assert sch.status['xueqiu']['running'] is True
        events.append(('comments', kw['mode']))
        return {'status': 'completed'}
    sch = CrawlScheduler(None, None, posts, comments)
    sch.update_config({'schedule_enabled': True})
    trigger = sch._scheduler.get_job('xueqiu_crawl').trigger
    now = datetime(2026, 11, 3, 12, 0, tzinfo=timezone.utc)
    fire = trigger.get_next_fire_time(None, now)
    assert fire.astimezone(timezone.utc) == datetime(2026, 11, 3, 13, 0, tzinfo=timezone.utc)
    assert trigger.get_next_fire_time(fire, fire) - fire == timedelta(days=1)
    monkeypatch.setattr(sch, '_within_window', lambda: True)
    sch._scheduled_xueqiu_crawl()
    assert events == [('posts', 'incremental'), ('comments', 'incremental')]
    sch.update_config({'schedule_enabled': False})
    assert sch._scheduler.get_jobs() == []


@pytest.mark.parametrize('outcome', ['failed', 'cancelled', 'cancel_after_posts'])
def test_daily_comments_do_not_start_after_failure_or_cancel(outcome):
    events = []
    def posts(sch, **kw):
        if outcome == 'cancel_after_posts':
            sch.cancel()
            return {'status': 'completed'}
        return {'status': outcome}
    sch = CrawlScheduler(None, None, posts, lambda *a, **kw: events.append('comments'))
    sch._execute_xueqiu_job(mode='incremental', with_comments=True)
    assert events == []
    assert sch.status['xueqiu']['running'] is False


def test_daily_pipeline_excludes_concurrent_manual_comment_job():
    entered = threading.Event()
    release = threading.Event()
    comments = []
    def posts(sch, **kw):
        entered.set()
        assert release.wait(5)
        return {'status': 'completed'}
    def crawl_comments(sch, **kw):
        comments.append(kw['mode'])
        return {'status': 'completed'}
    sch = CrawlScheduler(None, None, posts, crawl_comments)
    worker = threading.Thread(target=sch._execute_xueqiu_job,
                              kwargs={'mode': 'incremental', 'with_comments': True})
    worker.start()
    try:
        assert entered.wait(5)
        assert sch._execute_xueqiu_comment_job()['status'] == 'skipped'
        assert sch.manual_xueqiu_comments()['status'] == 'rejected'
    finally:
        release.set()
        worker.join(5)
    assert comments == ['incremental']


def status_for(user_id, sid, created='2026-11-03T16:30:00+00:00', screen_name=''):
    item = status(sid, created=created)
    item['user_id'] = int(user_id)
    if screen_name:
        item['user'] = {'screen_name': screen_name}
    return item


def test_multi_author_incremental_backfills_new_blogger_without_flooding_comment_queue(db, monkeypatch):
    db.set_config('xq_user_ids', ['42', '99'])
    # Existing blogger 42 already has checkpoint xq100.
    db.insert_tweet(app._xueqiu_to_item(status_for(42, 100, screen_name='老博主')), queue_comment=False)
    db.set_config('xq_timeline_checkpoint_42', 'xq100')

    pages_by_user = {
        '42': {1: {'statuses': [status_for(42, 101, screen_name='老博主'), status_for(42, 100, screen_name='老博主')], 'maxPage': 1}},
        '99': {
            1: {'statuses': [status_for(99, 202, '2020-01-02T00:00:00+00:00', '新博主')], 'maxPage': 2},
            2: {'statuses': [status_for(99, 201, '2020-01-01T00:00:00+00:00', '新博主')], 'maxPage': 2},
        },
    }

    def fetch(req, **kw):
        qs = parse_qs(urlparse(req.full_url).query)
        uid = qs['user_id'][0]
        page = int(qs['page'][0])
        return Response(pages_by_user[uid][page])

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    result = app._crawl_xueqiu(mode='incremental')
    assert result['status'] == 'completed'
    assert result['stats'] == {'new': 3, 'updated': 0, 'pages': 3}
    assert len(result['users']) == 2
    assert db.get_config('xq_timeline_checkpoint_42') == 'xq101'
    assert db.get_config('xq_timeline_checkpoint_99') == 'xq202'
    # Blogger 42's daily incremental post enters queue; blogger 99's historical backfill does not.
    queued = [r[0] for r in db.conn.execute(
        "SELECT tweet_id FROM xueqiu_comment_queue ORDER BY tweet_id"
    ).fetchall()]
    assert queued == ['xq101']

    # Next incremental run: blogger 99 now has a checkpoint, so new posts DO enter comment queue.
    pages_by_user['42'] = {1: {'statuses': [status_for(42, 101, screen_name='老博主')], 'maxPage': 1}}
    pages_by_user['99'] = {1: {'statuses': [status_for(99, 203, '2026-11-04T00:00:00+00:00', '新博主'), status_for(99, 202, screen_name='新博主')], 'maxPage': 1}}
    result2 = app._crawl_xueqiu(mode='incremental')
    assert result2['status'] == 'completed'
    assert db.get_config('xq_timeline_checkpoint_99') == 'xq203'
    queued2 = [r[0] for r in db.conn.execute(
        "SELECT tweet_id FROM xueqiu_comment_queue ORDER BY tweet_id"
    ).fetchall()]
    assert queued2 == ['xq101', 'xq203']


def test_single_author_xueqiu_crawl_targets_only_requested_user(db, monkeypatch):
    db.set_config('xq_user_ids', ['42', '99'])
    requested = []

    def fetch(req, **kw):
        qs = parse_qs(urlparse(req.full_url).query)
        uid = qs['user_id'][0]
        requested.append(uid)
        return Response({'statuses': [status_for(uid, 501, screen_name='新博主')], 'maxPage': 1})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    result = app._crawl_xueqiu(mode='full', user_id='99')
    assert result['status'] == 'completed'
    assert requested == ['99']
    assert db.get_config('xq_timeline_checkpoint_99') == 'xq501'
    assert db.get_config('xq_timeline_checkpoint_42') is None

    # Unknown user_id is rejected without network calls.
    requested.clear()
    rejected = app._crawl_xueqiu(mode='full', user_id='999')
    assert rejected['status'] == 'failed'
    assert requested == []


def test_multi_author_crawl_continues_on_single_blogger_failure(db, monkeypatch):
    db.set_config('xq_user_ids', ['42', '99', '77'])

    def fetch(req, **kw):
        qs = parse_qs(urlparse(req.full_url).query)
        uid = qs['user_id'][0]
        if uid == '99':
            raise OSError('network down')
        return Response({'statuses': [status_for(uid, int(uid) * 10 + 1)], 'maxPage': 1})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    result = app._crawl_xueqiu(mode='incremental')
    assert result['status'] == 'failed'
    assert '99' in result['error']
    assert result['stats'] == {'new': 2, 'updated': 0, 'pages': 2}
    assert db.get_config('xq_timeline_checkpoint_42') == 'xq421'
    assert db.get_config('xq_timeline_checkpoint_99') == ''
    assert db.get_config('xq_timeline_checkpoint_77') == 'xq771'
    by_user = {u['user_id']: u['status'] for u in result['users']}
    assert by_user == {'42': 'completed', '99': 'failed', '77': 'completed'}


def test_empty_xueqiu_user_list_fails_clearly(db):
    db.set_config('xq_user_ids', [])
    result = app._crawl_xueqiu(mode='incremental')
    assert result['status'] == 'failed'
    assert '未配置' in result['error']


def test_scheduler_manual_xueqiu_forwards_user_id():
    seen = []

    def posts(sch, **kw):
        seen.append(kw)
        return {'status': 'completed'}

    sch = CrawlScheduler(None, None, posts, lambda *a, **kw: {'status': 'completed'})
    sch._execute_xueqiu_job(mode='full', with_comments=False, user_id='99')
    assert seen == [{'mode': 'full', 'user_id': '99'}]


def test_multi_author_crawl_stops_immediately_on_cancel_between_bloggers(db, monkeypatch):
    db.set_config('xq_user_ids', ['42', '99'])
    requested = []

    class FakeScheduler:
        xueqiu_cancelled = False

    sch = FakeScheduler()

    def fetch(req, **kw):
        qs = parse_qs(urlparse(req.full_url).query)
        uid = qs['user_id'][0]
        requested.append(uid)
        sch.xueqiu_cancelled = True
        return Response({'statuses': [status_for(uid, 101)], 'maxPage': 1})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    result = app._crawl_xueqiu(scheduler=sch, mode='incremental')
    assert result['status'] == 'cancelled'
    assert requested == ['42']
    assert db.get_config('xq_timeline_checkpoint_42') == 'xq101'
    assert db.get_config('xq_timeline_checkpoint_99') is None


def test_xueqiu_clean_html_preserves_paragraphs_and_lists():
    raw = '<p>第一段&nbsp;内容  </p><p>第二行<br/>第三行</p><ul><li>条目一</li><li>条目二</li></ul><div><br><br><br>尾段</div>'
    cleaned = app._xueqiu_clean_html(raw)
    assert cleaned == '第一段 内容\n第二行\n第三行\n- 条目一\n- 条目二\n\n尾段'
    assert app._xueqiu_clean_html('') == ''


def test_xueqiu_child_comments_default_max_pages_is_30():
    import inspect
    sig = inspect.signature(app._fetch_xueqiu_child_comments_v3)
    assert sig.parameters['max_pages'].default == 30


class TextResponse:
    def __init__(self, body):
        self.body = body

    def __enter__(self):
        return self

    def __exit__(self, *args):
        pass

    def read(self):
        return self.body.encode('utf-8')


def test_crawl_xueqiu_fetches_full_column_article_detail_and_skips_when_already_cached(db, monkeypatch):
    detail_calls = []
    full_article_payload = {
        'id': 9001,
        'user_id': 42,
        'title': '深度长文标题',
        'is_column': True,
        'text': (
            '<p><strong>一、核心逻辑</strong></p>'
            '<p><img class="ke_img" src="https://xqimg.imedao.com/chart1.jpg!800.jpg"/></p>'
            '<p>这是非常详细的全文内容，远超摘要长度。</p>'
        ),
        'created_at': int(datetime.fromisoformat('2026-12-11T07:10:31+00:00').timestamp() * 1000),
        'reply_count': 20,
        'fav_count': 52,
        'retweet_count': 4,
        'target': '/42/9001',
        'user': {'screen_name': '测试作者'},
    }
    timeline_items = [
        {
            'id': 9001, 'user_id': 42, 'title': '深度长文标题', 'is_column': True,
            'text': '', 'description': '一、核心逻辑...', 'target': '/42/9001',
            'created_at': full_article_payload['created_at'], 'reply_count': 20,
            'user': {'screen_name': '测试作者'},
        },
        {
            'id': 9000, 'user_id': 42, 'title': '', 'is_column': False,
            'text': '<p>普通短帖内容</p>', 'description': '普通短帖内容', 'target': '/42/9000',
            'created_at': full_article_payload['created_at'] - 60000, 'reply_count': 1,
            'user': {'screen_name': '测试作者'},
        },
    ]

    def fetch(req, **kw):
        url = req.full_url
        if 'user_timeline.json' in url:
            return Response({'statuses': timeline_items, 'maxPage': 1})
        if url == 'https://xueqiu.com/42/9001':
            detail_calls.append(url)
            html = f'<html><script>window.SNOWMAN_STATUS = {json.dumps(full_article_payload, ensure_ascii=False)};</script></html>'
            return TextResponse(html)
        raise AssertionError(f'Unexpected URL: {url}')

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    res1 = app._crawl_xueqiu(mode='full')
    assert res1['status'] == 'completed'
    assert detail_calls == ['https://xueqiu.com/42/9001']

    article = db.get_tweet('xq9001')
    assert article['is_article'] is True
    assert article['title'] == '深度长文标题'
    assert '这是非常详细的全文内容' in article['content']
    assert '<strong>一、核心逻辑</strong>' in article['content_html']
    assert 'https://xqimg.imedao.com/chart1.jpg!800.jpg' in article['pic_urls']

    short = db.get_tweet('xq9000')
    assert short['is_article'] is False
    assert short['content'] == '普通短帖内容'

    # Second full crawl skips detail fetch for already-archived full article.
    detail_calls.clear()
    res2 = app._crawl_xueqiu(mode='full')
    assert res2['status'] == 'completed'
    assert detail_calls == []
    assert '这是非常详细的全文内容' in db.get_tweet('xq9001')['content']


def test_crawl_xueqiu_comments_missing_mode_filters_user_skips_zero_and_resumes(db, monkeypatch):
    for sid, uid, cc in [(1, '42', 10), (2, '42', 0), (3, '42', 2), (4, '99', 8)]:
        db.insert_tweet({
            '_id': f'xq{sid}', 'mblogid': str(sid), 'user_id': uid,
            'content': f'post {sid}', 'comments_count': cc,
            'created_at': f'2026-12-0{sid} 10:00:00', 'platform': 'xueqiu',
        }, queue_comment=False)

    seen_ids = []

    def fetch(req, **kw):
        qid = parse_qs(urlparse(req.full_url).query)['id'][0]
        seen_ids.append(qid)
        if qid == '1':
            return Response({'comments': [status(11)], 'next_max_id': -1})
        return Response({'comments': [], 'next_max_id': -1})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    sch = CrawlScheduler(None, None, app._crawl_xueqiu, app._crawl_xueqiu_comments)
    first = sch._execute_xueqiu_comment_job(mode='missing', user_id='42', limit=1)
    assert first['stats']['tweets'] == 1
    assert seen_ids == ['3']
    res = app._crawl_xueqiu_comments(mode='missing', user_id='42')
    assert res['status'] == 'completed'
    assert seen_ids == ['3', '1']
    assert db.get_comment_ids('xq1') == {'xc11'}

    # Resuming missing mode for user 42 now finds 0 remaining targets.
    seen_ids.clear()
    res2 = app._crawl_xueqiu_comments(mode='missing', user_id='42')
    assert res2['status'] == 'completed'
    assert res2['stats']['tweets'] == 0
    assert seen_ids == []


def test_crawl_xueqiu_comments_missing_mode_circuit_breaks_after_5_consecutive_failures(db, monkeypatch):
    for sid in range(1, 9):
        db.insert_tweet({
            '_id': f'xq{sid}', 'mblogid': str(sid), 'user_id': '42',
            'content': f'post {sid}', 'comments_count': 5,
            'created_at': f'2026-12-0{sid} 10:00:00', 'platform': 'xueqiu',
        }, queue_comment=False)

    attempts = []

    def fail_fetch(req, **kw):
        attempts.append(req.full_url)
        raise OSError('blocked')

    monkeypatch.setattr('urllib.request.urlopen', fail_fetch)
    res = app._crawl_xueqiu_comments(mode='missing', user_id='42')
    assert res['status'] == 'failed'
    assert len(attempts) == 5


def test_article_detail_failure_still_backfills_archived_posts_for_one_user(db, monkeypatch):
    db.set_config('xq_user_ids', ['42', '99'])
    db.set_config('xq_timeline_checkpoint_42', 'xq10')
    for sid, uid in [(10, '42'), (11, '99')]:
        db.insert_tweet({'_id': f'xq{sid}', 'user_id': uid, 'platform': 'xueqiu',
                         'content': '历史帖', 'comments_count': 1}, queue_comment=False)

    def fetch(req, **kw):
        if 'user_timeline.json' in req.full_url:
            article = dict(status(13), is_column=True, target='/42/13')
            return Response({'statuses': [status(12), article], 'maxPage': 1})
        if req.full_url == 'https://xueqiu.com/42/13':
            return TextResponse('<html></html>')
        assert parse_qs(urlparse(req.full_url).query)['id'] == ['10']
        return Response({'comments': [status(100)], 'next_max_id': -1})

    monkeypatch.setattr('urllib.request.urlopen', fetch)
    sch = CrawlScheduler(None, None, app._crawl_xueqiu, app._crawl_xueqiu_comments)
    result = sch._execute_xueqiu_job(mode='full', user_id='42', with_comments=True, comment_mode='missing')
    assert result['status'] == result['tweets']['status'] == 'failed'
    assert db.get_config('xq_timeline_checkpoint_42') == 'xq10'
    assert result['comments']['status'] == 'completed'
    assert db.get_comment_ids('xq10') == {'xc100'}
    assert not db.get_comment_ids('xq11')


def test_scheduler_single_user_full_crawl_chains_missing_comments_for_that_user():
    events = []

    def posts(sch, **kw):
        events.append(('posts', kw))
        return {'status': 'completed'}

    def comments(sch, **kw):
        events.append(('comments', kw))
        return {'status': 'completed'}

    sch = CrawlScheduler(None, None, posts, comments)
    sch._execute_xueqiu_job(mode='full', with_comments=True, user_id='99', comment_mode='missing')
    assert events == [
        ('posts', {'mode': 'full', 'user_id': '99'}),
        ('comments', {'mode': 'missing', 'user_id': '99'}),
    ]
