import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/database/db_redis_models.dart';
import 'package:litepanel_app/features/database/db_sqlite_models.dart';

void main() {
  test('RedisServer.fromMap 完整字段解析,缺省字段回退默认值', () {
    final s = RedisServer.fromMap({
      'id': 3,
      'name': '本机缓存',
      'type': 'redis',
      'kind': 'docker',
      'host': '',
      'port': 0,
      'containerName': 'redis7',
      'username': '',
      'remark': '面板内置缓存',
    });
    expect(s.id, 3);
    expect(s.name, '本机缓存');
    expect(s.kind, 'docker');
    expect(s.containerName, 'redis7');
    expect(s.remark, '面板内置缓存');

    final empty = RedisServer.fromMap({});
    expect(empty.id, 0);
    expect(empty.kind, 'docker');
    expect(empty.port, 0);
    expect(empty.containerName, '');
    expect(empty.remark, '');
  });

  test('RedisServer subtitle 按三种接入方式区分(local port 0 回退 6379)', () {
    final docker = RedisServer.fromMap({'kind': 'docker', 'containerName': 'redis7'});
    expect(docker.kindLabel, 'Docker');
    expect(docker.subtitle, 'redis7');

    final remote = RedisServer.fromMap({'kind': 'remote', 'host': '10.0.0.5', 'port': 6380});
    expect(remote.kindLabel, '远程');
    expect(remote.subtitle, '10.0.0.5:6380');

    final local = RedisServer.fromMap({'kind': 'local', 'port': 6380});
    expect(local.kindLabel, '本机');
    expect(local.subtitle, '127.0.0.1:6380');

    // port 0 时 local 副标题回退默认端口 6379
    expect(RedisServer.fromMap({'kind': 'local', 'port': 0}).subtitle, '127.0.0.1:6379');
  });

  test('RedisStats.fromMap 解析 INFO 概览与 keysPerDb 徽标', () {
    final s = RedisStats.fromMap({
      'version': '7.2.4',
      'uptimeSeconds': 90061,
      'connectedClients': 8,
      'usedMemoryBytes': 2097152,
      'maxMemoryBytes': 0,
      'maxMemoryPolicy': 'allkeys-lru',
      'totalKeys': 16,
      'keysPerDb': [
        {'db': 0, 'keys': 3},
        {'db': 1, 'keys': 12},
      ],
      'aofEnabled': true,
    });
    expect(s.version, '7.2.4');
    expect(s.uptimeSeconds, 90061);
    expect(s.connectedClients, 8);
    expect(s.usedMemoryBytes, 2097152);
    expect(s.maxMemoryBytes, 0); // 0 = 未设置 maxmemory
    expect(s.maxMemoryPolicy, 'allkeys-lru');
    expect(s.totalKeys, 16);
    expect(s.keysPerDb.length, 2);
    expect(s.keysPerDb[0].label, 'db0:3');
    expect(s.keysPerDb[1].label, 'db1:12');
    expect(s.aofEnabled, isTrue);

    final empty = RedisStats.fromMap({});
    expect(empty.maxMemoryBytes, 0);
    expect(empty.keysPerDb, isEmpty);
    expect(empty.aofEnabled, isFalse);
  });

  test('RedisKeyScanPage 游标翻页与 TTL 文案(-1 = 永久)', () {
    final page = RedisKeyScanPage.fromMap({
      'cursor': '17',
      'keys': [
        {'name': 'user:1', 'type': 'string', 'ttlSeconds': -1},
        {'name': 'sess:abc', 'type': 'hash', 'ttlSeconds': 300},
      ],
    });
    expect(page.cursor, '17');
    expect(page.hasMore, isTrue);
    expect(page.keys.length, 2);
    expect(page.keys[0].name, 'user:1');
    expect(page.keys[0].type, 'string');

    expect(redisTtlLabel(-1), '永久');
    expect(redisTtlLabel(300), '300 秒');
    expect(redisTtlLabel(0), '0 秒');

    // cursor "0" = 遍历结束
    final last = RedisKeyScanPage.fromMap({'cursor': '0', 'keys': []});
    expect(last.hasMore, isFalse);
  });

  test('SqliteFile.fromMap 与统计失败(-1)展示回退「—」', () {
    final ok = SqliteFile.fromMap({
      'id': 1,
      'name': 'blog',
      'sizeBytes': 1536,
      'tables': 8,
      'ownerId': 1,
      'ownerName': 'admin',
    });
    expect(ok.id, 1);
    expect(ok.name, 'blog');
    expect(ok.sizeLabel, '1.5 KB');
    expect(ok.tablesLabel, '8 表');
    expect(ok.ownerName, 'admin');

    // sizeBytes/tables = -1:磁盘统计失败,展示「—」
    final broken = SqliteFile.fromMap(
        {'id': 2, 'name': 'shop', 'sizeBytes': -1, 'tables': -1, 'ownerName': 'alice'});
    expect(broken.sizeLabel, '—');
    expect(broken.tablesLabel, '—');

    expect(SqliteFile.fromMap({}).sizeBytes, -1);
  });

  test('sqliteNameValidator 按契约白名单拦截(字母数字下划线,1-64)', () {
    expect(sqliteNameValidator('blog_2'), isNull);
    expect(sqliteNameValidator('a' * 64), isNull);
    expect(sqliteNameValidator(null), isNotNull);
    expect(sqliteNameValidator(''), isNotNull);
    expect(sqliteNameValidator('a' * 65), isNotNull); // 超长
    expect(sqliteNameValidator('blog-db'), isNotNull); // 连字符
    expect(sqliteNameValidator('博客'), isNotNull); // 非 ASCII
    expect(sqliteNameValidator('a b'), isNotNull); // 空格
  });
}
