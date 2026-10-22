import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/home/home_page.dart';

/// GET /system/summary 契约样例(data 部分)。
const _summaryJson = {
  'hostname': 'nas',
  'os': 'linux',
  'platform': 'debian',
  'platformVersion': '12',
  'kernel': '6.1.0',
  'arch': 'amd64',
  'ip': '192.168.1.10',
  'bootTime': 1717000000,
  'uptime': 86400,
  'panelVersion': '0.7.3',
};

void main() {
  group('parseSummary', () {
    test('正常 json:8 个展示字段全部落位', () {
      final s = parseSummary(_summaryJson);
      expect(s.hostname, 'nas');
      expect(s.distro, 'debian 12');
      expect(s.kernel, '6.1.0');
      expect(s.osArch, 'linux · amd64');
      expect(s.ip, '192.168.1.10');
      expect(s.bootTime, 1717000000);
      expect(s.uptime, 86400);
      expect(s.panelVersion, 'v0.7.3');
    });

    test('空 json:字符串缺项回退 --,数值缺项回退 null', () {
      final s = parseSummary(const {});
      expect(s.hostname, '--');
      expect(s.distro, '--');
      expect(s.kernel, '--');
      expect(s.osArch, '--');
      expect(s.ip, '--');
      expect(s.bootTime, isNull);
      expect(s.uptime, isNull);
      expect(s.panelVersion, '--');
    });

    test('类型错容错:非字符串按缺失、非数值按 null', () {
      final s = parseSummary({
        'hostname': 123,
        'os': 'linux',
        'platform': 12,
        'platformVersion': '12',
        'kernel': true,
        'arch': 'amd64',
        'ip': <String>[],
        'bootTime': 'not-a-number',
        'uptime': '86400',
        'panelVersion': 0.73,
      });
      expect(s.hostname, '--');
      // platform 非字符串视为空 → 发行版本回退用 os
      expect(s.distro, 'linux');
      expect(s.kernel, '--');
      expect(s.osArch, 'linux · amd64');
      expect(s.ip, '--');
      expect(s.bootTime, isNull);
      expect(s.uptime, isNull);
      expect(s.panelVersion, '--');
    });

    test('platform 空则发行版本用 os;os/arch 单缺时系统类型取存在项', () {
      final s = parseSummary({
        'os': 'linux',
        'arch': '',
      });
      expect(s.distro, 'linux');
      expect(s.osArch, 'linux');
    });
  });

  group('parseSummaryFromInfo', () {
    test('旧 /system/info 字段映射:ip/启动时间/运行时间为 -- 与 null', () {
      final s = parseSummaryFromInfo({
        'hostname': 'nas',
        'os': 'linux',
        'platform': 'debian',
        'platformVersion': '12',
        'kernel': '6.1.0',
        'arch': 'amd64',
        'panelVersion': '0.7.3',
      });
      expect(s.hostname, 'nas');
      expect(s.distro, 'debian 12');
      expect(s.kernel, '6.1.0');
      expect(s.osArch, 'linux · amd64');
      expect(s.panelVersion, 'v0.7.3');
      expect(s.ip, '--');
      expect(s.bootTime, isNull);
      expect(s.uptime, isNull);
    });
  });

  group('formatBootTime', () {
    test('null 与非正数返回 --', () {
      expect(formatBootTime(null), '--');
      expect(formatBootTime(0), '--');
      expect(formatBootTime(-1), '--');
    });

    test('固定 epoch:输出本地 yyyy-MM-dd HH:mm(断言形状,规避时区抖动)', () {
      final out = formatBootTime(1717000000);
      expect(out, matches(RegExp(r'^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$')));
      // 与独立拼装的本地时间逐位对照(含补零逻辑)
      final t = DateTime.fromMillisecondsSinceEpoch(1717000000000).toLocal();
      String p(int n) => n.toString().padLeft(2, '0');
      expect(
        out,
        '${t.year.toString().padLeft(4, '0')}-${p(t.month)}-${p(t.day)} '
        '${p(t.hour)}:${p(t.minute)}',
      );
    });
  });
}
