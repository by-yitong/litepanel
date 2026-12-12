import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import 'features/admin/admin_page.dart';
import 'features/auth/boot_page.dart';
import 'features/auth/login_page.dart';
import 'features/crons/crons_page.dart';
import 'features/database/database_page.dart';
import 'features/docker/docker_hub_page.dart';
import 'features/files/files_page.dart';
import 'features/firewall/firewall_page.dart';
import 'features/home/all_apps_page.dart';
import 'features/home/edit_bottom_bar_page.dart';
import 'features/home/edit_home_apps_page.dart';
import 'features/home/home_page.dart';
import 'features/logs/logs_page.dart';
import 'features/profile/settings_page.dart';
import 'features/resources/resources_page.dart';
import 'features/runtimes/runtimes_page.dart';
import 'features/servers/servers_page.dart';
import 'features/settings/app_settings_page.dart';
import 'features/shell/main_shell.dart';
import 'features/sites/sites_page.dart';
import 'features/store/store_page.dart';
import 'features/sysstore/sysstore_page.dart';
import 'features/system/system_info_page.dart';
import 'features/tasks/tasks_page.dart';
import 'features/terminal/terminal_page.dart';
import 'features/trash/trash_page.dart';
import 'features/users/users_page.dart';

final _rootKey = GlobalKey<NavigatorState>(debugLabel: 'root');

/// 各分支导航器(下标 = StatefulShellRoute 分支索引,由 [_branch] 按序填充)。
final List<GlobalKey<NavigatorState>> _branchNavigatorKeys = [];

/// 取分支导航器(main_shell 返回键逻辑用:子页先在分支内 pop)。
GlobalKey<NavigatorState> branchNavigatorKey(int index) => _branchNavigatorKeys[index];

/// 顶层全屏路由统一转场(go_router 官方 CustomTransitionPage 模式):
/// iOS 风右滑入场 + 下层页 30% 视差左移。go_router 18 的默认页面是
/// _CustomTransitionPageRoute(首帧 anim=1.0,不读 PageTransitionsTheme),
/// theme.dart 的转场配置对它无效——见 test/transition_probe_test.dart 实证;
/// pushRoot 的 MaterialPageRoute(子页→子页)仍走 theme 配置,视觉一致。
CustomTransitionPage<void> _slidePage(GoRouterState state, Widget child) {
  const curve = Curves.linearToEaseOut;
  return CustomTransitionPage<void>(
    key: state.pageKey,
    transitionDuration: const Duration(milliseconds: 300),
    child: child,
    transitionsBuilder: (context, animation, secondaryAnimation, child) {
      return SlideTransition(
        position: Tween<Offset>(begin: const Offset(1, 0), end: Offset.zero)
            .animate(CurvedAnimation(parent: animation, curve: curve)),
        child: SlideTransition(
          position: Tween<Offset>(begin: Offset.zero, end: const Offset(-0.3, 0))
              .animate(
                  CurvedAnimation(parent: secondaryAnimation, curve: curve)),
          child: child,
        ),
      );
    },
  );
}

/// 导航架构(路由规则):
/// - StatefulShellRoute 15 个分支(home + 全部 14 个功能入口,路径 `/t/<id>`,
///   顺序与 kAppEntries 严格一致,branch 索引 = 列表序 + 1)
///   → 分支导航器,底部栏仅在此层;显示哪些 destination 由 bottomTabsProvider 决定;
/// - 已固定入口:context.go 切分支(如 `/t/containers`,底部栏保持);未固定入口:
///   顶层同名路由(/apps、/containers、/tasks 等)全屏 push,无底部栏;
/// - 顶层路由(login + 未固定全屏版 + 其余功能目的地)→ 根导航器;
/// - 带参详情/表单页 → MaterialPageRoute,但必须经 core/navigation.dart 的
///   pushRoot 压到根导航器;在 tab 分支内裸用 Navigator.of(context).push
///   会压进分支导航器,导致底部栏残留在页面上。
GoRouter createRouter({required String initialLocation}) {
  _branchNavigatorKeys.clear(); // 支持重复建 router(测试):按本次分支顺序重建
  return GoRouter(
    navigatorKey: _rootKey,
    initialLocation: initialLocation,
    routes: [
      GoRoute(
        path: '/boot',
        pageBuilder: (context, state) => _slidePage(state, const BootPage()),
      ),
      GoRoute(
        path: '/login',
        pageBuilder: (context, state) => _slidePage(state, const LoginPage()),
      ),
      StatefulShellRoute.indexedStack(
        builder: (context, state, shell) => MainShell(shell: shell),
        branches: [
          _branch('/home', const HomePage()),
          _branch('/t/containers', const DockerHubPage()),
          _branch('/t/resources', const ResourcesPage()),
          _branch('/t/tasks', const TasksPage()),
          _branch('/t/sites', const SitesPage()),
          _branch('/t/files', const FilesPage()),
          _branch('/t/runtimes', const RuntimesPage()),
          _branch('/t/crons', const CronsPage()),
          _branch('/t/database', const DatabasePage()),
          _branch('/t/firewall', const FirewallPage()),
          _branch('/t/store', const StorePage()),
          _branch('/t/sysstore', const SysstorePage()),
          _branch('/t/terminal', const TerminalPage()),
          _branch('/t/logs', const LogsPage()),
          _branch('/t/trash', const TrashPage()),
        ],
      ),
      // 未固定入口的全屏版(与 /t/<id> 分支同一页面 widget)。
      GoRoute(
          path: '/containers', pageBuilder: (_, s) => _slidePage(s, const DockerHubPage())),
      GoRoute(
          path: '/resources', pageBuilder: (_, s) => _slidePage(s, const ResourcesPage())),
      GoRoute(path: '/tasks', pageBuilder: (_, s) => _slidePage(s, const TasksPage())),
      GoRoute(path: '/sites', pageBuilder: (_, s) => _slidePage(s, const SitesPage())),
      GoRoute(
          path: '/runtimes', pageBuilder: (_, s) => _slidePage(s, const RuntimesPage())),
      GoRoute(path: '/files', pageBuilder: (_, s) => _slidePage(s, const FilesPage())),
      GoRoute(path: '/crons', pageBuilder: (_, s) => _slidePage(s, const CronsPage())),
      GoRoute(
          path: '/database', pageBuilder: (_, s) => _slidePage(s, const DatabasePage())),
      GoRoute(
          path: '/firewall', pageBuilder: (_, s) => _slidePage(s, const FirewallPage())),
      GoRoute(path: '/store', pageBuilder: (_, s) => _slidePage(s, const StorePage())),
      GoRoute(
          path: '/sysstore', pageBuilder: (_, s) => _slidePage(s, const SysstorePage())),
      GoRoute(
          path: '/terminal', pageBuilder: (_, s) => _slidePage(s, const TerminalPage())),
      GoRoute(path: '/logs', pageBuilder: (_, s) => _slidePage(s, const LogsPage())),
      GoRoute(path: '/trash', pageBuilder: (_, s) => _slidePage(s, const TrashPage())),
      GoRoute(path: '/servers', pageBuilder: (_, s) => _slidePage(s, const ServersPage())),
      GoRoute(path: '/users', pageBuilder: (_, s) => _slidePage(s, const UsersPage())),
      GoRoute(
          path: '/system-info', pageBuilder: (_, s) => _slidePage(s, const SystemInfoPage())),
      GoRoute(path: '/admin', pageBuilder: (_, s) => _slidePage(s, const AdminPage())),
      GoRoute(
        path: '/settings/profile',
        pageBuilder: (_, s) => _slidePage(s, const ProfileSettingsPage())),
      GoRoute(
          path: '/settings/app',
          pageBuilder: (_, s) => _slidePage(s, const AppSettingsPage())),
      GoRoute(
          path: '/all-apps', pageBuilder: (_, s) => _slidePage(s, const AllAppsPage())),
      GoRoute(
          path: '/edit-home-apps',
          pageBuilder: (_, s) => _slidePage(s, const EditHomeAppsPage())),
      GoRoute(
          path: '/edit-bottom-bar',
          pageBuilder: (_, s) => _slidePage(s, const EditBottomBarPage())),
    ],
  );
}

StatefulShellBranch _branch(String path, Widget child) {
  final key = GlobalKey<NavigatorState>(debugLabel: path);
  _branchNavigatorKeys.add(key);
  return StatefulShellBranch(
    navigatorKey: key,
    routes: [GoRoute(path: path, builder: (_, _) => child)],
  );
}
