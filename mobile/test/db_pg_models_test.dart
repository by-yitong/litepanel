import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/database/db_pg_models.dart';

void main() {
  test('PgServer.fromMap 完整字段解析,缺省字段回退默认值', () {
    final s = PgServer.fromMap({
      'id': 2,
      'name': '本机 PostgreSQL',
      'type': 'postgres',
      'kind': 'local',
      'host': '127.0.0.1',
      'port': 5432,
      'containerName': '',
      'username': 'postgres',
      'remark': '面板内置',
    });
    expect(s.id, 2);
    expect(s.name, '本机 PostgreSQL');
    expect(s.kind, 'local');
    expect(s.host, '127.0.0.1');
    expect(s.port, 5432);
    expect(s.containerName, '');
    expect(s.username, 'postgres');
    expect(s.remark, '面板内置');

    final empty = PgServer.fromMap({});
    expect(empty.id, 0);
    expect(empty.kind, 'docker');
    expect(empty.port, 0);
    expect(empty.host, '');
    expect(empty.remark, '');
  });

  test('PgServer kindLabel 与 subtitle 按三种接入方式区分', () {
    final docker = PgServer.fromMap({'kind': 'docker', 'containerName': 'pg16'});
    expect(docker.kindLabel, 'Docker');
    expect(docker.subtitle, 'pg16');

    final remote = PgServer.fromMap({'kind': 'remote', 'host': '10.0.0.5', 'port': 6543});
    expect(remote.kindLabel, '远程');
    expect(remote.subtitle, '10.0.0.5:6543');

    final local = PgServer.fromMap({'kind': 'local', 'port': 5432});
    expect(local.kindLabel, '本机');
    expect(local.subtitle, '127.0.0.1:5432');

    // port 0 时 local 副标题回退默认端口 5432
    expect(PgServer.fromMap({'kind': 'local', 'port': 0}).subtitle, '127.0.0.1:5432');
  });

  test('PgDatabase.fromMap 解析库与专属账号凭据,缺失凭据回退空串', () {
    final db = PgDatabase.fromMap({
      'name': 'alice_shop',
      'sizeMB': 12.3,
      'encoding': 'UTF8',
      'username': 'alice_shop',
      'password': 'Xk3fP9mQaZ2wB7cR',
    });
    expect(db.name, 'alice_shop');
    expect(db.sizeMB, 12.3);
    expect(db.encoding, 'UTF8');
    expect(db.username, 'alice_shop');
    expect(db.password, 'Xk3fP9mQaZ2wB7cR');
    expect(db.hasAccount, isTrue);

    final legacy = PgDatabase.fromMap({'name': 'shop_1', 'sizeMB': 0, 'encoding': 'UTF8'});
    expect(legacy.username, '');
    expect(legacy.password, '');
    expect(legacy.hasAccount, isFalse);
  });

  test('PgTestResult.fromMap 按新契约解析 ok/message/version', () {
    final ok = PgTestResult.fromMap({'ok': true, 'message': '连接成功', 'version': '16.2'});
    expect(ok.ok, isTrue);
    expect(ok.message, '连接成功');
    expect(ok.version, '16.2');

    final fail = PgTestResult.fromMap({'ok': false, 'message': '连接失败'});
    expect(fail.ok, isFalse);
    expect(fail.version, '');

    // 缺省字段回退默认值
    final empty = PgTestResult.fromMap({});
    expect(empty.ok, isFalse);
    expect(empty.message, '');
    expect(empty.version, '');
  });

  test('pgPasswordValidator 按契约白名单拦截', () {
    expect(pgPasswordValidator('P@ss w0rd#1'), isNull); // 可打印 ASCII(含空格)通过
    expect(pgPasswordValidator(null), isNotNull);
    expect(pgPasswordValidator(''), isNotNull);
    expect(pgPasswordValidator("a'b"), isNotNull); // 单引号
    expect(pgPasswordValidator('a"b'), isNotNull); // 双引号
    expect(pgPasswordValidator(r'a\b'), isNotNull); // 反斜杠
    expect(pgPasswordValidator('密码123'), isNotNull); // 非 ASCII
  });
}
