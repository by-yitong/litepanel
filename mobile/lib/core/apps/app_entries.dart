import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

/// 功能入口注册表:首页网格 / 全部应用页 / 编辑页 / 底部导航的唯一事实源。
/// 图标、颜色与路由自 home_page / main_shell 原样迁移。

/// 一个可展示的功能入口。
class AppEntry {
  const AppEntry(
    this.id,
    this.icon,
    this.label,
    this.color, {
    this.route,
    this.adminOnly = false,
  });

  /// 稳定 id,持久化用。
  final String id;
  final String label;
  final IconData icon;
  final Color color;
  final String? route; // 未固定到底部栏时全屏 push 的路由
  final bool adminOnly;
}

const kAppEntries = <AppEntry>[
  AppEntry('containers', Icons.view_in_ar_outlined, 'Docker', Color(0xFF14B8A6),
      route: '/containers'),
  AppEntry('resources', Icons.monitor_heart_outlined, '资源', Color(0xFF06B6D4),
      route: '/resources', adminOnly: true),
  AppEntry('tasks', Icons.task_outlined, '任务', Color(0xFF34C77B), route: '/tasks'),
  AppEntry('sites', Icons.language, '站点', Color(0xFF0EA5E9), route: '/sites'),
  AppEntry('files', Icons.folder_outlined, '文件', Color(0xFF38BDF8), route: '/files'),
  AppEntry('runtimes', Icons.memory_outlined, '运行环境', Color(0xFF2DD4BF), route: '/runtimes'),
  AppEntry('crons', Icons.schedule_outlined, '计划任务', Color(0xFF4ADE80), route: '/crons'),
  AppEntry('database', Icons.storage_outlined, '数据库', Color(0xFF5B8DEF), route: '/database'),
  AppEntry('firewall', Icons.local_fire_department_outlined, '防火墙', Color(0xFFE5484D), route: '/firewall'),
  AppEntry('store', Icons.storefront_outlined, '软件商店', Color(0xFF34C77B), route: '/store'),
  AppEntry('sysstore', Icons.settings_applications_outlined, '系统商店', Color(0xFF2563EB), route: '/sysstore'),
  AppEntry('terminal', Icons.terminal_outlined, '终端', Color(0xFF64748B), route: '/terminal'),
  AppEntry('logs', Icons.article_outlined, '操作日志', Color(0xFF7DA2FF), route: '/logs'),
  AppEntry('trash', Icons.auto_delete_outlined, '回收站', Color(0xFF64748B), route: '/trash'),
];

AppEntry? entryById(String id) {
  for (final e in kAppEntries) {
    if (e.id == id) return e;
  }
  return null;
}

/// 打开一个入口:已固定到底部栏时切对应分支,未固定时全屏 push 其路由。
void openAppEntry(BuildContext context, AppEntry e, {bool pinned = false}) {
  if (pinned) {
    final meta = tabMetaById(e.id);
    if (meta != null) {
      context.go(meta.path); // 用路径 go,勿用 StatefulNavigationShell.of——全部应用页在根导航器上,取不到 shell
      return;
    }
  }
  final route = e.route;
  if (route != null) context.push(route);
}

/// 底部导航项元数据(每个功能入口一个分支,由 bottomTabsProvider 决定展示哪些)。
class TabMeta {
  const TabMeta(
    this.id,
    this.label,
    this.icon,
    this.selectedIcon,
    this.branch,
    this.path,
  );

  final String id;
  final String label;
  final IconData icon;
  final IconData selectedIcon;
  final int branch;
  final String path; // 分支路由路径
}

/// 旧 tab 的差异化选中态图标;其余入口用同款图标。
const _kLegacyTabSelectedIcons = <String, IconData>{
  'containers': Icons.view_in_ar_rounded,
  'tasks': Icons.task_alt_rounded,
};

/// home 首位 + 全部功能入口(分支索引 = 列表序,从 0 连续)。
final kTabMetas = <TabMeta>[
  const TabMeta('home', '首页', Icons.home_outlined, Icons.home_rounded, 0, '/home'),
  for (var i = 0; i < kAppEntries.length; i++)
    TabMeta(
      kAppEntries[i].id,
      kAppEntries[i].label,
      kAppEntries[i].icon,
      _kLegacyTabSelectedIcons[kAppEntries[i].id] ?? kAppEntries[i].icon,
      i + 1,
      '/t/${kAppEntries[i].id}',
    ),
];

TabMeta? tabMetaById(String id) {
  for (final t in kTabMetas) {
    if (t.id == id) return t;
  }
  return null;
}

/// 全部入口 id 集(持久化清洗用)。
final Set<String> kAppEntryIds = kAppEntries.map((e) => e.id).toSet();

/// 全部底部导航 id 集(持久化清洗用)。
final Set<String> kTabMetaIds = kTabMetas.map((t) => t.id).toSet();

/// 首页默认 9 个常用应用(页面末尾恒追加「更多」)。
const kDefaultHomeApps = <String>[
  'files', 'terminal', 'sysstore', 'database', 'logs',
  'store', 'crons', 'firewall', 'runtimes',
];

/// 底部栏默认 4 项(home 固定首位)。
const kDefaultBottomTabs = <String>['home', 'sites', 'containers', 'tasks'];

/// 清洗持久化 id 列表:null/空 → defaults;过滤未知 id;去重;保序。
List<String> sanitizeIdList(List<String>? raw, Set<String> known, List<String> defaults) {
  if (raw == null || raw.isEmpty) return List.of(defaults);
  final seen = <String>{};
  final out = <String>[];
  for (final id in raw) {
    if (!known.contains(id)) continue; // 未知 id
    if (!seen.add(id)) continue; // 去重
    out.add(id);
  }
  if (out.isEmpty) return List.of(defaults);
  return out;
}

/// 首页应用数量上限(编辑页与归一同口径)。
const kMaxHomeApps = 9;

/// 归一首页应用与底部导航(互斥规则):
/// - 两边先各自 sanitizeIdList(未知 id/去重/空回退默认);
/// - 互斥:同一应用不允许同时出现在首页与底栏,重复时**底栏优先**(从首页剔除);
/// - 首页最多保留前 [kMaxHomeApps](9) 个,保序截断;
/// - home 恒在底栏首位(缺失则插入首位,错位则归位)。
///
/// 旧版本持久化数据(含已下线的 profile 项或互斥重复项)经此函数自动完成迁移。
/// 已下线 id:processes / users / system-info / apps(入口已删除),持久化里残留的
/// 这些 id 属未知 id,经 sanitizeIdList 自动清洗。
({List<String> homeApps, List<String> bottomTabs}) normalizeHomeTabs({
  required List<String>? homeApps,
  required List<String>? bottomTabs,
}) {
  var tabs = sanitizeIdList(bottomTabs, kTabMetaIds, kDefaultBottomTabs);
  // 互斥:底栏优先,重复 id 从首页剔除
  var apps = sanitizeIdList(homeApps, kAppEntryIds, kDefaultHomeApps)
      .where((id) => !tabs.contains(id))
      .toList();
  if (apps.length > kMaxHomeApps) apps = apps.sublist(0, kMaxHomeApps);
  // home 固定首位
  if (tabs.first != 'home') {
    tabs = ['home', ...tabs.where((id) => id != 'home')];
  }
  return (homeApps: apps, bottomTabs: tabs);
}
