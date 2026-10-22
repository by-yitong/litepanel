import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/apps/app_entries.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../router.dart';
import '../profile/account_drawer.dart';

/// 主壳 Scaffold 的 key:首页头像在分支内,经它开外层抽屉
/// (抽屉必须挂外层 Scaffold,否则画在内层、被底部导航栏遮挡)。
final mainShellScaffoldKey = GlobalKey<ScaffoldState>(debugLabel: 'mainShell');

/// 抽屉句柄:Scaffold 与刷新触发共用(onDrawerChanged 时轻量刷新)。
final _accountDrawerKey = GlobalKey<AccountDrawerState>();

/// 主壳:底部导航由 bottomTabsProvider 驱动(编辑底部栏可增删排序),
/// StatefulShellRoute.indexedStack 保持各 tab 状态。
/// 抽屉挂在本层 Scaffold(全高、盖住底部栏);系统返回:子页先在当前
/// 分支内 pop;已在分支根时 2 秒内再按一次退出应用。
class MainShell extends ConsumerStatefulWidget {
  const MainShell({super.key, required this.shell});

  final StatefulNavigationShell shell;

  @override
  ConsumerState<MainShell> createState() => _MainShellState();
}

class _MainShellState extends ConsumerState<MainShell>
    with SingleTickerProviderStateMixin {
  DateTime? _lastBackAt;

  // tab 切换动画:方向感知横移 + 淡入(对同一 shell Element 施加,不重建、不毁分支状态)
  late final AnimationController _tabAnim = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 260),
    value: 1, // 首帧不闪
  );
  // 本次切换的入场方向:index 增大 → 新页从右进(+x);减小 → 从左进(-x)
  double _slideFrom = 0;

  @override
  void didUpdateWidget(MainShell oldWidget) {
    super.didUpdateWidget(oldWidget);
    final next = widget.shell.currentIndex;
    final prev = oldWidget.shell.currentIndex;
    if (next != prev) {
      _slideFrom = next > prev ? 0.18 : -0.18;
      _tabAnim.forward(from: 0);
    }
  }

  @override
  void dispose() {
    _tabAnim.dispose();
    super.dispose();
  }

  void _onPopInvokedWithResult(bool didPop, Object? result) {
    if (didPop) return;
    // ① 当前分支还有子页 → 分支导航器内正常返回
    final branchNavigator = branchNavigatorKey(
      widget.shell.currentIndex,
    ).currentState;
    if (branchNavigator != null && branchNavigator.canPop()) {
      branchNavigator.pop();
      return;
    }
    // ② 已在分支根:2 秒内第二次返回 → 退出应用;第一次 → 提示
    final now = DateTime.now();
    if (_lastBackAt != null &&
        now.difference(_lastBackAt!) < const Duration(seconds: 2)) {
      SystemNavigator.pop();
      return;
    }
    _lastBackAt = now;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        const SnackBar(
          content: Text('再按一次退出应用'),
          duration: Duration(seconds: 2),
        ),
      );
  }

  @override
  Widget build(BuildContext context) {
    final ids = ref.watch(bottomTabsProvider);
    final isAdmin = ref.watch(isAdminProvider);
    final visible = <TabMeta>[];
    for (final id in ids) {
      final meta = tabMetaById(id);
      if (meta == null) continue;
      final entry = entryById(meta.id);
      if (entry != null && entry.adminOnly && !isAdmin) {
        continue; // adminOnly 仅 admin 可见
      }
      visible.add(meta);
    }
    final shell = widget.shell;
    final selected = visible.indexWhere((m) => m.branch == shell.currentIndex);
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: _onPopInvokedWithResult,
      child: Scaffold(
        key: mainShellScaffoldKey,
        drawer: AccountDrawer(key: _accountDrawerKey),
        drawerEdgeDragWidth: 0, // 仅点头像打开,避免与列表滑动手势冲突
        onDrawerChanged: (opened) {
          if (opened) _accountDrawerKey.currentState?.refresh();
        },
        extendBody: false,
        // 切换动画只作用于内容区(底栏保持静止,不随页面横移)
        body: SlideTransition(
          position: Tween(begin: Offset(_slideFrom, 0), end: Offset.zero).animate(
            CurvedAnimation(parent: _tabAnim, curve: Curves.easeOutCubic),
          ),
          child: FadeTransition(
            opacity: CurvedAnimation(parent: _tabAnim, curve: Curves.easeOut),
            child: shell,
          ),
        ),
        bottomNavigationBar: NavigationBar(
          selectedIndex: selected < 0 ? 0 : selected,
          onDestinationSelected: (pos) =>
              shell.goBranch(visible[pos].branch),
          destinations: [
            for (final m in visible)
              NavigationDestination(
                icon: Icon(m.icon),
                selectedIcon: Icon(
                  m.selectedIcon,
                  color: context.panel.primary,
                ),
                label: m.label,
              ),
          ],
        ),
      ),
    );
  }
}
