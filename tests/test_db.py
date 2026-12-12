import os
import sys
import tempfile
import pytest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'weibospider'))

from db import TweetDB


@pytest.fixture
def db():
    """Create a test database in a temp file."""
    fd, path = tempfile.mkstemp(suffix='.db')
    os.close(fd)
    tdb = TweetDB(path)
    yield tdb
    tdb.close()
    os.unlink(path)


class TestTweetDB:
    def test_create_tables(self, db):
        """Tables should be created on init."""
        tables = db.conn.execute(
            "SELECT name FROM sqlite_master WHERE type='table'"
        ).fetchall()
        table_names = [t[0] for t in tables]
        assert 'tweets' in table_names
        assert 'comments' in table_names

    def test_insert_tweet(self, db):
        db.insert_tweet({
            '_id': '123456', 'mblogid': 'Mb123', 'user_id': '1087770692',
            'content': 'hello world', 'created_at': '2024-01-01 12:00:00',
            'reposts_count': 0, 'comments_count': 2, 'attitudes_count': 10,
            'pic_urls': '[]', 'pic_num': 0, 'source': 'iPhone',
            'ip_location': '北京', 'is_retweet': 0, 'retweet_id': None,
            'url': 'https://weibo.com/1087770692/Mb123', 'crawl_time': 1700000000,
        })
        row = db.conn.execute("SELECT * FROM tweets WHERE id='123456'").fetchone()
        assert row is not None
        assert row[2] == 'hello world'
        assert row[14] == 0  # deleted=0

    def test_insert_tweet_ignore_duplicate(self, db):
        tweet = {
            '_id': '123456', 'mblogid': 'Mb123', 'user_id': '1087770692',
            'content': 'hello', 'created_at': '2024-01-01 12:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        }
        db.insert_tweet(tweet)
        db.insert_tweet(tweet)
        count = db.conn.execute("SELECT COUNT(*) FROM tweets WHERE id='123456'").fetchone()[0]
        assert count == 1

    def test_insert_comment(self, db):
        db.insert_tweet({
            '_id': '123456', 'mblogid': 'Mb123', 'user_id': '1087770692',
            'content': 'hello', 'created_at': '2024-01-01 12:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.insert_comment({
            '_id': 'c1', 'tweet_id': '123456', 'content': 'nice',
            'created_at': '2024-01-01 13:00:00', 'like_counts': 5,
            'ip_location': '上海', 'comment_user': '{"nick_name":"A"}',
            'reply_comment': None, 'crawl_time': 1700000000,
        })
        row = db.conn.execute("SELECT * FROM comments WHERE id='c1'").fetchone()
        assert row is not None
        assert row['tweet_id'] == '123456'
        assert row['content'] == 'nice'

    def test_get_tweets_pagination(self, db):
        for i in range(5):
            db.insert_tweet({
                '_id': str(i), 'mblogid': f'Mb{i}', 'user_id': '1087770692',
                'content': f'tweet {i}', 'created_at': f'2024-01-01 0{i}:00:00',
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        page1 = db.get_tweets(page=1, per_page=2, sort='desc')
        assert len(page1) == 2
        assert page1[0]['id'] == '4'  # newest first
        page2 = db.get_tweets(page=2, per_page=2, sort='desc')
        assert len(page2) == 2
        assert page2[0]['id'] == '2'
        page3 = db.get_tweets(page=3, per_page=2, sort='desc')
        assert len(page3) == 1
        assert page3[0]['id'] == '0'

    def test_get_tweets_excludes_deleted(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': '1087770692',
            'content': 'kept', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.insert_tweet({
            '_id': '2', 'mblogid': 'Mb2', 'user_id': '1087770692',
            'content': 'deleted', 'created_at': '2024-01-01 11:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.batch_delete(['2'])
        results = db.get_tweets(page=1, per_page=10)
        assert len(results) == 1
        assert results[0]['id'] == '1'

    def test_get_tweets_deleted(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': '1087770692',
            'content': 'deleted', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.batch_delete(['1'])
        results = db.get_tweets(page=1, per_page=10, deleted='all')
        assert len(results) == 1
        assert results[0]['deleted'] == 1

    def test_count_tweets_matches_filters(self, db):
        for i in range(5):
            db.insert_tweet({
                '_id': str(i), 'mblogid': f'Mb{i}', 'user_id': '1087770692',
                'content': f'tweet {i}', 'created_at': f'2024-01-01 0{i}:00:00',
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        db.batch_delete(['2', '3'])
        assert db.count_tweets(deleted='exclude') == 3
        assert db.count_tweets(deleted='only') == 2
        assert db.count_tweets(deleted='all') == 5

    def test_get_tweets_filters_by_platform(self, db):
        def ins(_id, content, platform):
            db.insert_tweet({
                '_id': _id, 'mblogid': f'Mb{_id}', 'user_id': '1087770692',
                'content': content, 'created_at': '2026-01-01 10:00:00',
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
                'platform': platform,
            })
        ins('1', '微博内容', 'weibo')
        ins('2', '雪球内容', 'xueqiu')
        assert len(db.get_tweets(page=1, per_page=10, platform='weibo')) == 1
        assert len(db.get_tweets(page=1, per_page=10, platform='xueqiu')) == 1
        assert len(db.get_tweets(page=1, per_page=10, platform='all')) == 2
        assert db.count_tweets(platform='xueqiu') == 1

    def test_migrate_retweet_trash_skips_xueqiu(self, db):
        # 雪球"转发他人"的帖子不应被微博的迁移逻辑扔进回收站
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '转发他人内容', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 1, 'retweet_id': '999', 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu', 'retweet_user_id': '123456', 'retweet_user': '别人',
            'screen_name': '博主',
        })
        db.migrate_retweet_trash()
        assert db.count_tweets(deleted='exclude', platform='xueqiu') == 1

    def test_get_ps_tweets_filters_by_keyword(self, db):
        def ins(_id, content, created_at):
            db.insert_tweet({
                '_id': _id, 'mblogid': f'Mb{_id}', 'user_id': '1087770692',
                'content': content, 'created_at': created_at,
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        ins('1', '游戏仓6月PS图 本月收盘1696W', '2026-06-30 15:13:17')
        ins('2', '游戏仓5月PS图 本月收盘1999.1W', '2026-05-29 15:07:38')
        ins('3', '一条普通微博', '2026-06-01 10:00:00')
        ins('4', '游戏仓4月PS图（已删除）', '2026-05-13 03:15:11')
        db.batch_delete(['4'])
        result = db.get_ps_tweets()
        assert [r['id'] for r in result] == ['1', '2']  # 只含非删除 + PS图，按时间倒序
        assert all('PS图' in r['content'] for r in result)

    def test_get_annotated_tweets_only_annotated(self, db):
        def ins(_id, content, created_at):
            db.insert_tweet({
                '_id': _id, 'mblogid': f'Mb{_id}', 'user_id': '1087770692',
                'content': content, 'created_at': created_at,
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        ins('1', '有划线评论的微博A', '2026-06-30 15:13:17')
        ins('2', '有划线评论的微博B', '2026-05-29 15:07:38')
        ins('3', '没有划线评论的微博', '2026-07-01 10:00:00')
        ins('4', '有划线评论但已删除', '2026-04-01 03:15:11')
        db.insert_annotation({
            'id': 'a1', 'tweet_id': '1',
            'start_offset': 0, 'end_offset': 2,
            'selected_text': '有划', 'comment': '第一条笔记', 'field': 'content',
        })
        db.insert_annotation({
            'id': 'a2', 'tweet_id': '2',
            'start_offset': 0, 'end_offset': 2,
            'selected_text': '有划', 'comment': '第二条笔记', 'field': 'content',
        })
        db.insert_annotation({
            'id': 'a3', 'tweet_id': '4',
            'start_offset': 0, 'end_offset': 2,
            'selected_text': '有划', 'comment': '已删除的笔记', 'field': 'content',
        })
        db.batch_delete(['4'])
        result = db.get_annotated_tweets()
        assert [r['id'] for r in result] == ['1', '2']  # 只含非删除 + 有划线评论，按时间倒序

    def test_get_annotated_tweets_empty_when_no_annotations(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': '1087770692',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        assert db.get_annotated_tweets() == []

    def test_get_comments(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': '1087770692',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        for i in range(3):
            db.insert_comment({
                '_id': f'c{i}', 'tweet_id': '1', 'content': f'comment {i}',
                'created_at': f'2024-01-01 1{i}:00:00', 'like_counts': 0,
                'ip_location': '', 'comment_user': '{}',
                'reply_comment': None, 'crawl_time': 0,
            })
        comments = db.get_comments('1')
        assert len(comments) == 3

    def test_insert_comment_platform_column(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        db.insert_comment({
            '_id': 'xc1', 'tweet_id': 'xq1', 'content': '雪球评论',
            'created_at': '2026-01-01 11:00:00', 'like_counts': 1,
            'ip_location': '上海', 'comment_user': '{"nick_name":"鹿公"}',
            'reply_comment': None, 'crawl_time': 0, 'platform': 'xueqiu',
        })
        row = db.conn.execute("SELECT platform FROM comments WHERE id='xc1'").fetchone()
        assert row[0] == 'xueqiu'

    def test_comment_pic_urls_roundtrip(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        pics = ['https://xqimg.imedao.com/19fb746d013be2993f966c7e.png!thumb.jpg']
        db.insert_comment({
            '_id': 'xc1', 'tweet_id': 'xq1', 'content': '带图评论',
            'created_at': '2026-01-01 11:00:00', 'like_counts': 281,
            'ip_location': '', 'comment_user': '{}', 'reply_comment': None,
            'crawl_time': 0, 'platform': 'xueqiu', 'pic_urls': pics,
        })
        comments = db.get_comments('xq1', sort='hot')
        assert len(comments) == 1
        assert comments[0]['pic_urls'] == pics

    def test_comment_pic_urls_default_empty(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        db.insert_comment({
            '_id': 'xc1', 'tweet_id': 'xq1', 'content': '无图',
            'created_at': '2026-01-01 11:00:00', 'like_counts': 0,
            'ip_location': '', 'comment_user': '{}', 'reply_comment': None,
            'crawl_time': 0, 'platform': 'xueqiu',
        })
        comments = db.get_comments('xq1')
        assert comments[0]['pic_urls'] == []

    def _insert_xq_comment(self, db, tweet_id, cid, likes, parent=None):
        db.insert_comment({
            '_id': cid, 'tweet_id': tweet_id, 'content': f'评论 {cid}',
            'created_at': '2026-01-01 10:00:00', 'like_counts': likes,
            'ip_location': '', 'comment_user': '{}', 'reply_comment': None,
            'crawl_time': 0, 'parent_comment_id': parent, 'platform': 'xueqiu',
        })

    def test_delete_xueqiu_comments(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        db.insert_tweet({
            '_id': 'xq2', 'mblogid': '2', 'user_id': '8790885129',
            'content': '另一个雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        self._insert_xq_comment(db, 'xq1', 'xc1', 1)
        self._insert_xq_comment(db, 'xq1', 'xc2', 2)
        self._insert_xq_comment(db, 'xq2', 'xc3', 3)
        deleted = db.delete_xueqiu_comments('xq1')
        assert deleted == 2
        assert db.conn.execute("SELECT COUNT(*) FROM comments").fetchone()[0] == 1

    def test_prune_xueqiu_comments_keeps_top_hot(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        # 5 top-level with likes 10..50, plus a child on the top one
        for i in range(5):
            self._insert_xq_comment(db, 'xq1', f'xc{i}', (i + 1) * 10)
        self._insert_xq_comment(db, 'xq1', 'xc_child', 0, parent='xc4')
        deleted = db.prune_xueqiu_comments('xq1', max_top=3)
        remaining = db.conn.execute(
            "SELECT id FROM comments WHERE tweet_id='xq1' ORDER BY like_counts DESC"
        ).fetchall()
        ids = [r[0] for r in remaining]
        # top 3 by likes: xc4(50) xc3(40) xc2(30), plus child of xc4 kept
        assert deleted == 2
        assert 'xc4' in ids and 'xc3' in ids and 'xc2' in ids
        assert 'xc1' not in ids and 'xc0' not in ids
        assert 'xc_child' in ids

    def test_prune_reranks_sort_order_by_heat(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '8790885129',
            'content': '雪球帖', 'created_at': '2026-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            'platform': 'xueqiu',
        })
        # Insert out of heat order with distinct sort_order (as old time-ordered crawl would)
        # xc_old1 (like 5) gets sort_order 0, xc_old2 (like 50) gets sort_order 1
        for cid, likes, order in [('xc_old1', 5, 0), ('xc_old2', 50, 1)]:
            db.insert_comment({
                '_id': cid, 'tweet_id': 'xq1', 'content': f'评论 {cid}',
                'created_at': '2026-01-01 10:00:00', 'like_counts': likes,
                'ip_location': '', 'comment_user': '{}', 'reply_comment': None,
                'crawl_time': 0, 'parent_comment_id': None, 'platform': 'xueqiu',
                'sort_order': order,
            })
        db.prune_xueqiu_comments('xq1', max_top=100)  # no deletion, but re-rank
        rows = db.conn.execute(
            "SELECT id, sort_order FROM comments WHERE tweet_id='xq1' ORDER BY sort_order"
        ).fetchall()
        # hottest (xc_old2, 50 likes) should now be rank 0
        assert rows[0][0] == 'xc_old2'
        assert rows[0][1] == 0
        assert rows[1][0] == 'xc_old1'
        assert rows[1][1] == 1

    def test_get_xueqiu_tweets_for_comment_crawl(self, db):
        from datetime import datetime, timedelta
        recent = (datetime.now() - timedelta(hours=2)).strftime('%Y-%m-%d %H:%M:%S')
        def ins(_id, content, platform, deleted=False):
            db.insert_tweet({
                '_id': _id, 'mblogid': _id, 'user_id': '8790885129',
                'content': content, 'created_at': recent,
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
                'platform': platform,
            })
            if deleted:
                db.batch_delete([_id])
        ins('xq1', '游戏仓6月PS图 本月收盘1696W', 'xueqiu')
        ins('xq2', '游戏仓5月PS图 本月收盘1999.1W', 'xueqiu')
        ins('xq3', '普通雪球讨论帖', 'xueqiu')
        ins('xq4', '游戏仓4月PS图（已删除）', 'xueqiu', deleted=True)
        ins('w1', '微博PS图内容', 'weibo')

        # ps_only=True → only non-deleted xueqiu PS图 posts
        result = db.get_xueqiu_tweets_for_comment_crawl(ps_only=True)
        assert ('xq1', '1') in result
        assert ('xq2', '2') in result
        assert ('xq3', '3') not in result
        assert ('xq4', '4') not in result
        assert ('w1', '1') not in result

        # ps_only=False → all non-deleted xueqiu posts
        result_all = db.get_xueqiu_tweets_for_comment_crawl(ps_only=False)
        assert ('xq3', '3') in result_all
        assert ('w1', '1') not in result_all

    def test_batch_delete(self, db):
        for i in range(3):
            db.insert_tweet({
                '_id': str(i), 'mblogid': f'Mb{i}', 'user_id': '1087770692',
                'content': f'tweet {i}', 'created_at': '2024-01-01 0{i}:00:00',
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        count = db.batch_delete(['0', '1'])
        assert count == 2
        for id_ in ['0', '1']:
            row = db.conn.execute(f"SELECT deleted FROM tweets WHERE id='{id_}'").fetchone()
            assert row[0] == 1
        row = db.conn.execute("SELECT deleted FROM tweets WHERE id='2'").fetchone()
        assert row[0] == 0

    def test_restore_tweets(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': '1087770692',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.batch_delete(['1'])
        count = db.restore_tweets(['1'])
        assert count == 1
        row = db.conn.execute("SELECT deleted FROM tweets WHERE id='1'").fetchone()
        assert row[0] == 0

    def test_get_tweet(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': '1087770692',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        tweet = db.get_tweet('1')
        assert tweet is not None
        assert tweet['content'] == 'hello'

    def test_get_tweet_ids(self, db):
        for i in range(3):
            db.insert_tweet({
                '_id': str(i), 'mblogid': f'Mb{i}', 'user_id': '1087770692',
                'content': f'tweet {i}', 'created_at': '2024-01-01 0{i}:00:00',
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        ids = db.get_tweet_ids()
        assert ids == ['Mb0', 'Mb1', 'Mb2']

    def test_stats(self, db):
        for i in range(5):
            db.insert_tweet({
                '_id': str(i), 'mblogid': f'Mb{i}', 'user_id': '1087770692',
                'content': f'tweet {i}', 'created_at': '2024-01-01 0{i}:00:00',
                'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
                'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
                'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
            })
        db.batch_delete(['0', '1'])
        db.insert_comment({
            '_id': 'c1', 'tweet_id': '2', 'content': 'nice',
            'created_at': '2024-01-01 13:00:00', 'like_counts': 0,
            'ip_location': '', 'comment_user': '{}',
            'reply_comment': None, 'crawl_time': 0,
        })
        stats = db.stats()
        assert stats['total_tweets'] == 5
        assert stats['deleted_tweets'] == 2
        assert stats['total_comments'] == 1

    def test_get_latest_tweet_id(self, db):
        db.insert_tweet({
            '_id': '111', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'old', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.insert_tweet({
            '_id': '222', 'mblogid': 'Mb2', 'user_id': 'u1',
            'content': 'new', 'created_at': '2024-06-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        assert db.get_latest_tweet_id('u1') == '222'

    def test_get_latest_tweet_id_no_tweets(self, db):
        assert db.get_latest_tweet_id('nonexistent') is None

    def test_get_latest_tweet_id_excludes_deleted(self, db):
        db.insert_tweet({
            '_id': '111', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'deleted', 'created_at': '2024-06-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.batch_delete(['111'])
        assert db.get_latest_tweet_id('u1') is None

    def test_get_tweets_for_comment_crawl(self, db):
        from datetime import datetime, timedelta, timezone
        now = datetime.now(timezone(timedelta(hours=8)))
        recent = (now - timedelta(hours=2)).strftime('%Y-%m-%d %H:%M:%S')
        old = (now - timedelta(hours=25)).strftime('%Y-%m-%d %H:%M:%S')
        # recent tweet, no comments → should be included
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'recent', 'created_at': recent,
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        # Overnight post remains eligible after the 9h scheduling pause.
        tenh = (now - timedelta(hours=10)).strftime('%Y-%m-%d %H:%M:%S')
        db.insert_tweet({
            '_id': '5', 'mblogid': 'Mb5', 'user_id': 'u1',
            'content': '10h old', 'created_at': tenh,
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        # old tweet → should be excluded
        db.insert_tweet({
            '_id': '2', 'mblogid': 'Mb2', 'user_id': 'u1',
            'content': 'old', 'created_at': old,
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        # recent tweet with 100 comments → should be excluded (frozen)
        db.insert_tweet({
            '_id': '3', 'mblogid': 'Mb3', 'user_id': 'u1',
            'content': 'frozen', 'created_at': recent,
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        for i in range(100):
            db.insert_comment({
                '_id': f'c{i}', 'tweet_id': '3', 'content': f'comment {i}',
                'created_at': recent, 'like_counts': 0, 'ip_location': '',
                'comment_user': '{}', 'crawl_time': 0,
            })
        # deleted recent tweet → should be excluded
        db.insert_tweet({
            '_id': '4', 'mblogid': 'Mb4', 'user_id': 'u1',
            'content': 'deleted', 'created_at': recent,
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.batch_delete(['4'])

        results = db.get_tweets_for_comment_crawl()
        ids = [r[0] for r in results]
        assert '1' in ids
        assert '2' not in ids
        assert '3' not in ids
        assert '4' not in ids
        assert '5' in ids
        assert ('5', 'Mb5') not in db.get_tweets_for_comment_crawl(hours=8)

    @pytest.mark.parametrize('tz', ['UTC', 'Asia/Shanghai', 'America/New_York'])
    def test_comment_window_is_beijing_time_in_any_container_timezone(self, db, monkeypatch, tz):
        from datetime import datetime, timedelta, timezone
        import time
        try:
            with monkeypatch.context() as clock:
                clock.setenv('TZ', tz)
                time.tzset()
                now = datetime.now(timezone(timedelta(hours=8)))
                for tid, age in [('inside', timedelta(hours=23, minutes=59)),
                                 ('outside', timedelta(hours=24, minutes=1)),
                                 ('old', timedelta(hours=26))]:
                    db.insert_tweet({'_id': tid, 'mblogid': tid, 'content': tid,
                                     'created_at': (now - age).strftime('%Y-%m-%d %H:%M:%S')})
                assert db.get_tweets_for_comment_crawl() == [('inside', 'inside')]
        finally:
            time.tzset()

    def test_replies_do_not_freeze_comment_crawling(self, db):
        from datetime import datetime, timedelta, timezone
        now = datetime.now(timezone(timedelta(hours=8)))
        db.insert_tweet({'_id': '1', 'mblogid': 'Mb1', 'content': 'fixture',
                         'created_at': now.strftime('%Y-%m-%d %H:%M:%S')})
        db.insert_comment({'_id': 'top', 'tweet_id': '1', 'content': 'parent'})
        db.batch_insert_comments([
            {'_id': f'reply-{i}', 'tweet_id': '1', 'content': 'reply', 'parent_comment_id': 'top'}
            for i in range(100)
        ])
        assert db.get_tweets_for_comment_crawl() == [('1', 'Mb1')]
        day = now.strftime('%Y-%m-%d')
        assert db.get_tweet_ids_with_enough_comments(100) == []
        assert db.get_tweet_ids_with_enough_comments(100, day, day) == []
        assert db.get_comment_counts(['1', 'empty']) == {
            '1': {'total': 101, 'top_level': 1, 'replies': 100},
            'empty': {'total': 0, 'top_level': 0, 'replies': 0},
        }
        db.batch_insert_comments([
            {'_id': f'top-{i}', 'tweet_id': '1', 'content': 'parent', 'parent_comment_id': ''}
            for i in range(99)
        ])
        assert db.get_tweets_for_comment_crawl() == []
        assert db.get_tweet_ids_with_enough_comments(100) == ['Mb1']
        assert db.get_tweet_ids_with_enough_comments(100, day, day) == ['Mb1']


class TestAnnotations:
    def test_create_table(self, db):
        tables = db.conn.execute(
            "SELECT name FROM sqlite_master WHERE type='table'"
        ).fetchall()
        assert 'annotations' in [t[0] for t in tables]

    def test_insert_annotation(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'hello world', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        ann = db.insert_annotation({
            'id': 'a1', 'tweet_id': '1', 'start_offset': 0,
            'end_offset': 5, 'selected_text': 'hello',
            'comment': 'hi', 'field': 'content',
        })
        assert ann['id'] == 'a1'
        assert ann['selected_text'] == 'hello'
        assert ann['comment'] == 'hi'

    def test_get_annotations(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.insert_annotation({
            'id': 'a1', 'tweet_id': '1', 'start_offset': 0,
            'end_offset': 3, 'selected_text': 'hel', 'comment': 'c1', 'field': 'content',
        })
        db.insert_annotation({
            'id': 'a2', 'tweet_id': '1', 'start_offset': 3,
            'end_offset': 5, 'selected_text': 'lo', 'comment': 'c2', 'field': 'content',
        })
        anns = db.get_annotations('1')
        assert len(anns) == 2
        assert anns[0]['comment'] == 'c1'

    def test_update_annotation(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.insert_annotation({
            'id': 'a1', 'tweet_id': '1', 'start_offset': 0,
            'end_offset': 3, 'selected_text': 'hel', 'comment': 'old', 'field': 'content',
        })
        updated = db.update_annotation('a1', 'new comment')
        assert updated['comment'] == 'new comment'
        anns = db.get_annotations('1')
        assert anns[0]['comment'] == 'new comment'

    def test_delete_annotation(self, db):
        db.insert_tweet({
            '_id': '1', 'mblogid': 'Mb1', 'user_id': 'u1',
            'content': 'hello', 'created_at': '2024-01-01 10:00:00',
            'reposts_count': 0, 'comments_count': 0, 'attitudes_count': 0,
            'pic_urls': '[]', 'pic_num': 0, 'source': '', 'ip_location': '',
            'is_retweet': 0, 'retweet_id': None, 'url': '', 'crawl_time': 0,
        })
        db.insert_annotation({
            'id': 'a1', 'tweet_id': '1', 'start_offset': 0,
            'end_offset': 3, 'selected_text': 'hel', 'comment': 'c1', 'field': 'content',
        })
        assert db.delete_annotation('a1') is True
        assert db.delete_annotation('a1') is False
        assert len(db.get_annotations('1')) == 0


class TestAuthorsAndXueqiuQueue:
    def test_insert_tweet_can_skip_xueqiu_comment_queue(self, db):
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '100',
            'content': 'backfill post', 'created_at': '2020-01-01 10:00:00',
            'platform': 'xueqiu', 'screen_name': '雪球甲',
        }, queue_comment=False)
        db.insert_tweet({
            '_id': 'xq2', 'mblogid': '2', 'user_id': '100',
            'content': 'daily post', 'created_at': '2020-01-02 10:00:00',
            'platform': 'xueqiu', 'screen_name': '雪球甲',
        }, queue_comment=True)
        queued = [r[0] for r in db.conn.execute(
            "SELECT tweet_id FROM xueqiu_comment_queue ORDER BY tweet_id"
        ).fetchall()]
        assert queued == ['xq2']

    def test_insert_tweet_updates_non_empty_screen_name_on_conflict(self, db):
        db.insert_tweet({
            '_id': 'xq10', 'mblogid': '10', 'user_id': '100',
            'content': 'hello', 'created_at': '2026-01-01 10:00:00',
            'platform': 'xueqiu', 'screen_name': '旧昵称',
        })
        db.insert_tweet({
            '_id': 'xq10', 'mblogid': '10', 'user_id': '100',
            'content': 'hello', 'created_at': '2026-01-01 10:00:00',
            'platform': 'xueqiu', 'screen_name': '新昵称',
        })
        assert db.get_tweet('xq10')['screen_name'] == '新昵称'
        # Empty screen_name on recrawl should not wipe existing nickname.
        db.insert_tweet({
            '_id': 'xq10', 'mblogid': '10', 'user_id': '100',
            'content': 'hello', 'created_at': '2026-01-01 10:00:00',
            'platform': 'xueqiu', 'screen_name': '',
        })
        assert db.get_tweet('xq10')['screen_name'] == '新昵称'

    def test_get_authors_returns_latest_screen_name_and_active_counts_by_platform(self, db):
        db.insert_tweet({
            '_id': 'w1', 'mblogid': 'Mw1', 'user_id': '111',
            'content': 'wb1', 'created_at': '2026-01-01 10:00:00',
            'platform': 'weibo', 'screen_name': '微博旧名',
        })
        db.insert_tweet({
            '_id': 'w2', 'mblogid': 'Mw2', 'user_id': '111',
            'content': 'wb2', 'created_at': '2026-01-02 10:00:00',
            'platform': 'weibo', 'screen_name': '微博新名',
        })
        db.insert_tweet({
            '_id': 'xq1', 'mblogid': '1', 'user_id': '200',
            'content': 'xq1', 'created_at': '2026-01-01 10:00:00',
            'platform': 'xueqiu', 'screen_name': '雪球甲',
        })
        db.insert_tweet({
            '_id': 'xq2', 'mblogid': '2', 'user_id': '300',
            'content': 'xq2', 'created_at': '2026-01-02 10:00:00',
            'platform': 'xueqiu', 'screen_name': '雪球乙',
        })
        db.insert_tweet({
            '_id': 'xq3', 'mblogid': '3', 'user_id': '300',
            'content': 'xq3', 'created_at': '2026-01-03 10:00:00',
            'platform': 'xueqiu', 'screen_name': '',
        })
        db.batch_delete(['xq1'])

        assert db.get_authors('weibo') == [
            {'user_id': '111', 'screen_name': '微博新名', 'count': 2},
        ]
        assert db.get_authors('xueqiu') == [
            {'user_id': '300', 'screen_name': '雪球乙', 'count': 2},
            {'user_id': '200', 'screen_name': '雪球甲', 'count': 0},
        ]

    def test_xueqiu_article_fields_upgrade_and_protect_against_truncation(self, db):
        # Initially stored as truncated summary
        db.insert_tweet({
            '_id': 'xq500', 'mblogid': '500', 'user_id': '7368170779',
            'content': '文章标题\n开头摘要...', 'created_at': '2026-12-11 15:10:31',
            'platform': 'xueqiu', 'screen_name': '浩然斯坦',
        }, queue_comment=False)
        assert db.has_full_xueqiu_article('xq500') is False

        # Upgraded with full article content + safe HTML + inline pics
        db.insert_tweet({
            '_id': 'xq500', 'mblogid': '500', 'user_id': '7368170779',
            'title': '文章标题',
            'content': '文章标题\n这是非常完整的长文正文内容，包含很多分析和细节。',
            'content_html': '<p>这是非常完整的长文正文内容，包含很多分析和细节。</p>',
            'is_article': True,
            'pic_urls': ['https://xqimg.imedao.com/a.jpg'],
            'pic_num': 1,
            'created_at': '2026-12-11 15:10:31',
            'platform': 'xueqiu', 'screen_name': '浩然斯坦',
        }, queue_comment=False)
        assert db.has_full_xueqiu_article('xq500') is True
        saved = db.get_tweet('xq500')
        assert saved['title'] == '文章标题'
        assert saved['is_article'] is True
        assert '<p>这是非常完整的长文正文内容' in saved['content_html']
        assert saved['pic_urls'] == ['https://xqimg.imedao.com/a.jpg']

        # Re-inserting truncated summary must not overwrite full article
        db.insert_tweet({
            '_id': 'xq500', 'mblogid': '500', 'user_id': '7368170779',
            'content': '文章标题\n开头摘要...', 'created_at': '2026-12-11 15:10:31',
            'platform': 'xueqiu', 'screen_name': '浩然斯坦',
        }, queue_comment=False)
        still = db.get_tweet('xq500')
        assert still['is_article'] is True
        assert '非常完整的长文正文内容' in still['content']
        assert '<p>这是非常完整的长文正文内容' in still['content_html']

    def test_get_xueqiu_tweets_for_comment_crawl_missing_only_and_user_filter(self, db):
        # User A: post 1 has comments, post 2 has 0 comments, post 3 already has comments in DB,
        # post 4 has comments_count>0 but gets marked crawled with empty result.
        for sid, uid, cc in [(1, '7368170779', 10), (2, '7368170779', 0),
                             (3, '7368170779', 5), (4, '7368170779', 2),
                             (5, '8790885129', 9)]:
            db.insert_tweet({
                '_id': f'xq{sid}', 'mblogid': str(sid), 'user_id': uid,
                'content': f'post {sid}', 'comments_count': cc,
                'created_at': f'2026-12-0{sid} 10:00:00', 'platform': 'xueqiu',
            }, queue_comment=False)
        db.insert_comment({
            '_id': 'xc300', 'tweet_id': 'xq3', 'content': '已有评论', 'platform': 'xueqiu',
        })
        assert db.get_xueqiu_tweets_for_comment_crawl(
            ps_only=False, user_id='7368170779', missing_only=True
        ) == [('xq4', '4'), ('xq1', '1')]

        # Confirming an empty valid response marks comment_crawled_at so it won't loop
        db.batch_insert_comments([], xueqiu_tweet_id='xq4')
        assert db.get_xueqiu_tweets_for_comment_crawl(
            ps_only=False, user_id='7368170779', missing_only=True
        ) == [('xq1', '1')]
