import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/database/db_redis_models.dart';

void main() {
  group('RedisConnInfo / redisPasswordValidator', () {
    test('conn-info fromMap:字段与 null 安全回退', () {
      final info = RedisConnInfo.fromMap({
        'kind': 'local',
        'host': '127.0.0.1',
        'port': 6379,
        'password': 'pw',
        'username': '',
        'dockerHost': '172.17.0.1',
        'externalHost': null,
      });
      expect(info.kind, 'local');
      expect(info.host, '127.0.0.1');
      expect(info.port, 6379);
      expect(info.password, 'pw');
      expect(info.dockerHost, '172.17.0.1');
      expect(info.externalHost, isNull);
    });

    test('实例密码校验:空 = 取消密码合法;空白字符与超长拦截', () {
      expect(redisPasswordValidator(null), isNull);
      expect(redisPasswordValidator(''), isNull);
      expect(redisPasswordValidator('Pw 123'), isNotNull);
      expect(redisPasswordValidator('a' * 129), isNotNull);
      expect(redisPasswordValidator('Pw123456'), isNull);
    });
  });
}
