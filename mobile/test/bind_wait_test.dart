import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/scan/bind_wait.dart';

void main() {
  group('decideBindPoll:轮询响应 → 分支处理', () {
    test('pending → 继续等待,下一轮再询', () {
      final d = decideBindPoll({'status': 'pending'});
      expect(d, isA<BindWaitContinue>());
    });

    test('approved 附凭据载荷 → approved,载荷原样携带(只消费一次)', () {
      final d = decideBindPoll({
        'status': 'approved',
        'token': 'jwt-xxx',
        'username': 'admin',
        'role': 'admin',
        'sessionId': 's-1',
      });
      expect(d, isA<BindWaitApproved>());
      final approved = d as BindWaitApproved;
      expect(approved.payload['token'], 'jwt-xxx');
      expect(approved.payload['username'], 'admin');
      expect(approved.payload['role'], 'admin');
      expect(approved.payload['sessionId'], 's-1');
    });

    test('denied → 面板端拒绝', () {
      expect(decideBindPoll({'status': 'denied'}), isA<BindWaitDenied>());
    });

    test('expired(含未知 bindId)→ 过期', () {
      expect(decideBindPoll({'status': 'expired'}), isA<BindWaitExpired>());
    });

    test('approved 但缺 token → 协议违约,不可继续', () {
      final d = decideBindPoll({'status': 'approved'});
      expect(d, isA<BindWaitInvalid>());
      expect((d as BindWaitInvalid).message, isNotEmpty);
    });

    test('异常响应(缺 status/非法取值)→ 视为 pending 继续等待,由 expiresAt 兜底', () {
      expect(decideBindPoll({}), isA<BindWaitContinue>());
      expect(decideBindPoll({'status': 'bogus'}), isA<BindWaitContinue>());
      expect(decideBindPoll({'status': null}), isA<BindWaitContinue>());
    });
  });

  group('parseBindExpiresAt / isBindWaitDeadlinePassed', () {
    test('ISO8601 解析成功;缺失/非法/非字符串返回 null', () {
      expect(parseBindExpiresAt('2026-10-20T12:00:00Z'), isNotNull);
      expect(parseBindExpiresAt('2026-10-20T12:00:00.000+08:00'), isNotNull);
      expect(parseBindExpiresAt('not-a-date'), isNull);
      expect(parseBindExpiresAt(''), isNull);
      expect(parseBindExpiresAt(null), isNull);
      expect(parseBindExpiresAt(123), isNull);
    });

    test('now ≥ deadline 视为过期;无 deadline 永不本地过期', () {
      final now = DateTime(2026, 10, 20, 12, 0, 0);
      // deadline 在未来 1ms:未到截止
      expect(
        isBindWaitDeadlinePassed(now.add(const Duration(milliseconds: 1)), now),
        isFalse,
      );
      // deadline 恰为 now:到达截止
      expect(isBindWaitDeadlinePassed(now, now), isTrue);
      // deadline 已过去 5s:过期
      expect(
        isBindWaitDeadlinePassed(now.subtract(const Duration(seconds: 5)), now),
        isTrue,
      );
      expect(isBindWaitDeadlinePassed(null, now), isFalse);
    });
  });

  group('formatBindCountdown', () {
    test('m:ss 格式;零/负值归一为 0:00', () {
      expect(formatBindCountdown(const Duration(minutes: 4, seconds: 5)), '4:05');
      expect(formatBindCountdown(const Duration(minutes: 5)), '5:00');
      expect(formatBindCountdown(const Duration(seconds: 65)), '1:05');
      expect(formatBindCountdown(const Duration(seconds: 9)), '0:09');
      expect(formatBindCountdown(Duration.zero), '0:00');
      expect(formatBindCountdown(const Duration(seconds: -3)), '0:00');
    });
  });
}
