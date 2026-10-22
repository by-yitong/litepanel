import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/database/db_models.dart';

void main() {
  test('DbServer.fromMap 完整字段解析,缺省字段回退默认值', () {
    final s = DbServer.fromMap({
      'id': 1,
      'name': '本机 MySQL',
      'type': 'mysql',
      'kind': 'local',
      'host': '127.0.0.1',
      'port': 3306,
      'containerName': '',
      'username': 'root',
      'remark': '面板内置',
    });
    expect(s.id, 1);
    expect(s.name, '本机 MySQL');
    expect(s.kind, 'local');
    expect(s.host, '127.0.0.1');
    expect(s.port, 3306);
    expect(s.containerName, '');
    expect(s.username, 'root');
    expect(s.remark, '面板内置');

    final empty = DbServer.fromMap({});
    expect(empty.id, 0);
    expect(empty.kind, 'docker');
    expect(empty.port, 0);
    expect(empty.host, '');
    expect(empty.remark, '');
  });

  test('DbServer subtitle 按三种接入方式区分(local port 0 回退 3306)', () {
    final docker = DbServer.fromMap({'kind': 'docker', 'containerName': 'mysql8'});
    expect(docker.subtitle, 'mysql8');

    final remote = DbServer.fromMap({'kind': 'remote', 'host': '10.0.0.5', 'port': 3307});
    expect(remote.subtitle, '10.0.0.5:3307');

    final local = DbServer.fromMap({'kind': 'local', 'port': 3306});
    expect(local.subtitle, '127.0.0.1:3306');

    // port 0 时 local 副标题回退默认端口 3306
    expect(DbServer.fromMap({'kind': 'local', 'port': 0}).subtitle, '127.0.0.1:3306');
  });

  test('DbDatabase.fromMap 解析库与专属账号凭据,缺失凭据回退空串', () {
    final db = DbDatabase.fromMap({
      'name': 'mydb',
      'sizeMB': 12.3,
      'charset': 'utf8mb4',
      'username': 'mydb',
      'password': 'Xk3fP9mQaZ2wB7cR',
    });
    expect(db.name, 'mydb');
    expect(db.sizeMB, 12.3);
    expect(db.charset, 'utf8mb4');
    expect(db.username, 'mydb');
    expect(db.password, 'Xk3fP9mQaZ2wB7cR');
    expect(db.hasAccount, isTrue);

    final legacy = DbDatabase.fromMap({'name': 'shop_1', 'sizeMB': 0, 'charset': 'utf8mb4'});
    expect(legacy.username, '');
    expect(legacy.password, '');
    expect(legacy.hasAccount, isFalse);
  });

  test('dbPasswordValidator 按契约白名单拦截', () {
    expect(dbPasswordValidator('P@ss w0rd#1'), isNull); // 可打印 ASCII(含空格)通过
    expect(dbPasswordValidator(null), isNotNull);
    expect(dbPasswordValidator(''), isNotNull);
    expect(dbPasswordValidator("a'b"), isNotNull); // 单引号
    expect(dbPasswordValidator('a"b'), isNotNull); // 双引号
    expect(dbPasswordValidator(r'a\b'), isNotNull); // 反斜杠
    expect(dbPasswordValidator('密码123'), isNotNull); // 非 ASCII
  });
}
