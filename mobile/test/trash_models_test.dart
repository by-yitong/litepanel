import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/trash/trash_models.dart';

void main() {
  test('TrashFileItem.fromMap 完整字段解析,缺省字段回退默认值', () {
    final item = TrashFileItem.fromMap({
      'id': 7,
      'name': 'backup.tar.gz',
      'origPathView': '/home/alice/backup.tar.gz',
      'isDir': false,
      'size': 1536,
      'ownerId': 2,
      'ownerUsername': 'alice',
      'deletedAt': '2026-10-21T08:30:00Z',
      'expiresAt': '2026-11-20T08:30:00Z',
    });
    expect(item.id, 7);
    expect(item.name, 'backup.tar.gz');
    expect(item.origPathView, '/home/alice/backup.tar.gz');
    expect(item.isDir, false);
    expect(item.size, 1536);
    expect(item.ownerUsername, 'alice');
    expect(item.sizeLabel, contains('KB'));
    // RFC3339 → 本地「MM-dd HH:mm」
    expect(item.deletedLabel, matches(RegExp(r'^\d{2}-\d{2} \d{2}:\d{2}$')));
    expect(item.expiresLabel, matches(RegExp(r'^\d{2}-\d{2} \d{2}:\d{2}$')));

    final empty = TrashFileItem.fromMap({});
    expect(empty.id, 0);
    expect(empty.name, '');
    expect(empty.isDir, false);
    expect(empty.size, -1);
    expect(empty.sizeLabel, '—');
    expect(empty.deletedLabel, '—');
    expect(empty.expiresLabel, '—');

    final dir = TrashFileItem.fromMap({'name': 'sites', 'isDir': true});
    expect(dir.isDir, true);
  });

  test('TrashDbItem.fromMap 解析 + engineLabel 映射', () {
    final pg = TrashDbItem.fromMap({
      'id': 3,
      'serverId': 1,
      'serverName': '本机 PostgreSQL',
      'dbType': 'postgres',
      'name': 'alice_blog',
      'size': 5 * 1024 * 1024,
      'ownerId': 2,
      'ownerUsername': 'alice',
      'deletedAt': '2026-10-21T08:30:00Z',
      'expiresAt': '2026-11-20T08:30:00Z',
    });
    expect(pg.id, 3);
    expect(pg.serverId, 1);
    expect(pg.serverName, '本机 PostgreSQL');
    expect(pg.dbType, 'postgres');
    expect(pg.engineLabel, 'PostgreSQL');
    expect(pg.sizeLabel, contains('MB'));
    expect(pg.ownerUsername, 'alice');

    final mysql = TrashDbItem.fromMap({'dbType': 'mysql', 'name': 'shop'});
    expect(mysql.engineLabel, 'MySQL');
    expect(TrashDbItem.fromMap({'dbType': 'sqlite'}).engineLabel, 'SQLite');
    // 未知 dbType 回退 MySQL
    expect(TrashDbItem.fromMap({'dbType': 'future'}).engineLabel, 'MySQL');

    final empty = TrashDbItem.fromMap({});
    expect(empty.id, 0);
    expect(empty.size, -1);
    expect(empty.sizeLabel, '—');
    expect(empty.deletedLabel, '—');
    expect(empty.expiresLabel, '—');
  });
}
