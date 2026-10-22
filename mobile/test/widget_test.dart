import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/api/api_client.dart';
import 'package:litepanel_app/core/apps/app_entries.dart';
import 'package:litepanel_app/core/utils/format.dart';

void main() {
  test('ApiError 携带 code 与 message', () {
    final e = ApiError(404, '应用不存在');
    expect(e.code, 404);
    expect(e.toString(), '应用不存在');
  });

  test('formatBytes 输出可读单位', () {
    expect(formatBytes(0), contains('B'));
    expect(formatBytes(1536), contains('KB'));
    expect(formatBytes(5 * 1024 * 1024), contains('MB'));
  });

  test('sanitizeIdList:null/空列表回退默认', () {
    expect(sanitizeIdList(null, kAppEntryIds, kDefaultHomeApps), kDefaultHomeApps);
    expect(
      sanitizeIdList(<String>[], kAppEntryIds, kDefaultHomeApps),
      kDefaultHomeApps,
    );
    expect(sanitizeIdList(null, kTabMetaIds, kDefaultBottomTabs), kDefaultBottomTabs);
  });

  test('sanitizeIdList:过滤未知 id、去重、保序', () {
    expect(
      sanitizeIdList(['files', 'nope', 'files', 'logs'], kAppEntryIds, kDefaultHomeApps),
      ['files', 'logs'],
    );
    expect(
      sanitizeIdList(['sites', 'files', 'sites'], kAppEntryIds, kDefaultHomeApps),
      ['sites', 'files'],
    );
    expect(
      sanitizeIdList(['unknown_only'], kAppEntryIds, kDefaultHomeApps),
      kDefaultHomeApps,
    );
  });

  test('默认首页应用恰 9 个且每个 id 都能命中入口', () {
    expect(kDefaultHomeApps.length, 9);
    for (final id in kDefaultHomeApps) {
      expect(entryById(id), isNotNull, reason: 'entryById($id) 应命中');
    }
  });

  test('已下线入口(processes/users/system-info)不再可命中', () {
    for (final id in ['processes', 'users', 'system-info']) {
      expect(kAppEntries.any((e) => e.id == id), isFalse, reason: '$id 应已下线');
      expect(entryById(id), isNull, reason: 'entryById($id) 应为 null');
    }
  });

  test('默认底部栏 4 项且首为 home,不含 profile', () {
    expect(kDefaultBottomTabs.length, 4);
    expect(kDefaultBottomTabs.first, 'home');
    expect(kDefaultBottomTabs, isNot(contains('profile')));
    for (final id in kDefaultBottomTabs) {
      expect(tabMetaById(id), isNotNull, reason: 'tabMetaById($id) 应命中');
    }
  });

  test('kTabMetas 覆盖全部入口,branch 从 0 连续唯一,path 以 / 开头且唯一', () {
    expect(kTabMetas.length, kAppEntries.length + 1);
    final metaIds = kTabMetas.map((t) => t.id).toSet();
    expect(metaIds, containsAll(kAppEntries.map((e) => e.id)));
    expect(metaIds, contains('home'));
    expect(
      kTabMetas.map((t) => t.branch).toList(),
      [for (var i = 0; i < kTabMetas.length; i++) i],
      reason: 'branch 索引应唯一且从 0 连续',
    );
    final paths = kTabMetas.map((t) => t.path).toList();
    for (final p in paths) {
      expect(p.startsWith('/'), isTrue, reason: 'path($p) 应以 / 开头');
    }
    expect(paths.toSet().length, paths.length, reason: 'path 应唯一');
  });
}
