import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/apps/app_entries.dart';

void main() {
  test('默认值直通:底栏默认直通,重复项按底栏优先剔除', () {
    final r = normalizeHomeTabs(homeApps: null, bottomTabs: null);
    expect(r.bottomTabs, kDefaultBottomTabs);
    // 默认首页与底栏无重复 → 首页默认直通
    expect(r.homeApps, kDefaultHomeApps);
    // 归一结果两侧互斥(前置条件,防默认值漂移后本组测试失真)
    for (final id in r.homeApps) {
      expect(r.bottomTabs, isNot(contains(id)),
          reason: '$id 不应同时在归一后的首页与底栏');
    }
  });

  test('旧持久化含 profile → 自动剔除(迁移)', () {
    final r = normalizeHomeTabs(
      homeApps: ['files', 'profile', 'logs'],
      bottomTabs: ['home', 'sites', 'profile'],
    );
    expect(r.homeApps, ['files', 'logs']);
    expect(r.bottomTabs, ['home', 'sites']);
  });

  test('旧持久化含已下线 processes/users/system-info/apps → 自动清洗', () {
    final r = normalizeHomeTabs(
      homeApps: ['files', 'processes', 'users', 'system-info', 'logs'],
      bottomTabs: ['home', 'apps', 'system-info'],
    );
    expect(r.homeApps, isNot(contains('processes')));
    expect(r.homeApps, isNot(contains('users')));
    expect(r.homeApps, isNot(contains('system-info')));
    expect(r.homeApps, ['files', 'logs']);
    expect(r.bottomTabs, isNot(contains('apps')));
    expect(r.bottomTabs, ['home']);
  });

  test('homeApps 与 bottomTabs 重复 → 重复项归底栏(底栏优先)', () {
    final r = normalizeHomeTabs(
      homeApps: ['files', 'sites', 'containers'],
      bottomTabs: ['home', 'sites', 'containers', 'tasks'],
    );
    expect(r.homeApps, ['files']);
    expect(r.bottomTabs, ['home', 'sites', 'containers', 'tasks']);
  });

  test('homeApps 超 9 个 → 截前 9 且保序', () {
    final r = normalizeHomeTabs(
      homeApps: [
        'files', 'terminal', 'sites', 'database', 'logs',
        'firewall', 'containers', 'tasks', 'store', 'sysstore', 'crons',
      ],
      bottomTabs: ['home', 'store'],
    );
    expect(r.homeApps.length, 9);
    expect(r.homeApps.first, 'files');
    expect(r.homeApps, [
      'files', 'terminal', 'sites', 'database', 'logs',
      'firewall', 'containers', 'tasks', 'sysstore',
    ]);
    expect(r.bottomTabs, ['home', 'store']);
  });

  test('未知 id 过滤(两侧独立清洗)', () {
    final r = normalizeHomeTabs(
      homeApps: ['files', 'nope'],
      bottomTabs: ['home', 'nope'],
    );
    expect(r.homeApps, ['files']);
    expect(r.bottomTabs, ['home']);
  });

  test('home 不在底栏首位 → 归位首位;缺失 → 插入首位', () {
    final r = normalizeHomeTabs(
      homeApps: null,
      bottomTabs: ['sites', 'home', 'tasks'],
    );
    expect(r.bottomTabs, ['home', 'sites', 'tasks']);

    final r2 = normalizeHomeTabs(homeApps: null, bottomTabs: ['sites']);
    expect(r2.bottomTabs, ['home', 'sites']);
  });

  test('默认首页应用 9 项,底栏默认 4 项不变', () {
    expect(kDefaultHomeApps, [
      'files', 'terminal', 'sysstore', 'database', 'logs',
      'store', 'crons', 'firewall', 'runtimes',
    ]);
    expect(kDefaultHomeApps.length, 9);
    expect(kDefaultBottomTabs, ['home', 'sites', 'containers', 'tasks']);
  });

  test('已下线入口(processes/users/system-info/apps)不在 kAppEntries', () {
    final ids = kAppEntries.map((e) => e.id).toSet();
    expect(ids, isNot(contains('processes')));
    expect(ids, isNot(contains('users')));
    expect(ids, isNot(contains('system-info')));
    expect(ids, isNot(contains('apps')));
  });

  test('resources 入口存在、admin-only、路由 /resources', () {
    expect(kAppEntries.any((e) => e.id == 'resources'), isTrue);
    final entry = entryById('resources');
    expect(entry, isNotNull, reason: 'entryById(resources) 应命中');
    expect(entry!.adminOnly, isTrue);
    expect(entry.route, '/resources');
  });

  test('kTabMetas 长度 = kAppEntries 长度 + 1(home 固定首位)', () {
    expect(kTabMetas.length, kAppEntries.length + 1);
    expect(kTabMetas.first.id, 'home');
  });
}
