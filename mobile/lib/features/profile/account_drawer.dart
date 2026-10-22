import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import '../scan/scan_page.dart';
import '../servers/servers_page.dart';
import 'settings_page.dart';

/// 左侧个人抽屉:头像/账号信息 + fnOS 风格菜单卡
/// (个人设置 / 管理后台 / 切换服务器 / 退出登录)。
/// 修改密码、登录设备、头像更换已迁至个人设置页(settings_page.dart);
/// 用户管理、系统信息迁至管理后台页(admin_page.dart)。
/// 打开时经 [AccountDrawerState.refresh] 轻量拉取 /auth/me 刷新本地值。
class AccountDrawer extends ConsumerStatefulWidget {
  const AccountDrawer({super.key});

  @override
  ConsumerState<AccountDrawer> createState() => AccountDrawerState();
}

class AccountDrawerState extends ConsumerState<AccountDrawer> {
  /// 打开抽屉时轻量刷新:/auth/me 成功回写 username/role/avatar,失败静默用本地值。
  Future<void> refresh() async {
    try {
      final me = await ref.read(apiClientProvider).get<Map<String, dynamic>>('/auth/me');
      final store = ref.read(appStoreProvider);
      await store.setUsername(me['username'] as String?);
      await store.setRole(me['role'] as String?);
      await store.setAvatar((me['avatar'] as String?) ?? '');
      if (!mounted) return;
      // meProvider 非响应式(store 普通对象):写回后手动失效,首页头像/角色即时刷新
      ref.invalidate(meProvider);
      setState(() {});
    } catch (_) {
      // 静默:沿用本地值
    }
  }

  /// 打开子页但**不关抽屉**:全屏页盖住抽屉,pop 返回后抽屉仍在原处。
  /// 注意:关闭抽屉(如确需)必须用 ScaffoldState.closeDrawer()——抽屉的
  /// 历史项挂在分支路由上,裸 Navigator.pop 会误弹根导航器的
  /// StatefulShellRoute。
  Future<void> _openPage(WidgetBuilder builder) async {
    await pushRoot(context, builder);
    if (mounted) setState(() {}); // 返回后刷新(服务器切换等)
  }

  Future<void> _logout() async {
    final ok = await ConfirmSheet.show(
      context,
      title: '确定退出登录?',
      danger: true,
      confirmLabel: '退出',
    );
    if (!ok || !mounted) return;
    // 先吊销当前会话(fire-and-forget,失败不阻断),再清本地凭据
    unawaited(ref
        .read(apiClientProvider)
        .post('/auth/logout')
        .then<void>((_) {}, onError: (Object _) {}));
    await ref.read(appStoreProvider).clear();
    if (mounted) context.go('/login');
  }

  /// 打开 go_router 顶层路由(如 /admin),不关抽屉(返回后仍在)。
  Future<void> _openRoute(String path) async {
    await context.push(path);
    if (mounted) setState(() {});
  }

  /// 头部信息行的短服务器名(名称或 host,不放完整 url)。
  String _serverShortLabel() {
    final store = ref.read(appStoreProvider);
    final active =
        store.servers.where((s) => s.id == store.activeServerId).firstOrNull;
    if (active != null) return active.name;
    final host = Uri.tryParse(store.serverUrl ?? '')?.host ?? '';
    return host.isNotEmpty ? host : '未连接';
  }

  /// 头部右上角扫码入口:直接进扫码页(绑定服务器 / 扫码登录),不关抽屉。
  Future<void> _openScan() async {
    await pushRoot(context, (_) => const ScanPage());
  }

  @override
  Widget build(BuildContext context) {
    final store = ref.watch(appStoreProvider);
    final isAdmin = store.role == 'admin';
    final name = store.username ?? '--';

    return Drawer(
      width: 300,
      backgroundColor: context.panel.bg,
      child: SafeArea(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(12, 16, 12, 20),
          children: [
            // ---- 头部:右上角设置 + 扫码入口;整行(头像 + 昵称/角色|服务器)点击进个人设置 ----
            Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Align(
                  alignment: Alignment.centerRight,
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      _RoundEntryButton(
                        icon: Icons.settings_outlined,
                        onTap: () => _openRoute('/settings/app'),
                      ),
                      const SizedBox(width: 8),
                      _RoundEntryButton(
                          icon: Icons.qr_code_scanner, onTap: _openScan),
                    ],
                  ),
                ),
                const SizedBox(height: 4),
                InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: () => _openPage((_) => const ProfileSettingsPage()),
                  child: Row(
                    children: [
                      PanelAvatar(store.avatar, store.username ?? '', 56),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(name,
                                style: Theme.of(context).textTheme.titleLarge),
                            const SizedBox(height: 4),
                            Text(
                              '${isAdmin ? '管理员' : '普通用户'} | ${_serverShortLabel()}',
                              style: TextStyle(
                                  fontSize: 12, color: context.panel.textMuted),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            // ---- fnOS 风格菜单卡:无图标列表项 + 右侧 chevron ----
            _MenuCard(children: [
              _MenuCard.item(
                title: '个人设置',
                chevronColor: context.panel.textMuted,
                onTap: () => _openPage((_) => const ProfileSettingsPage()),
              ),
            ]),
            const SizedBox(height: 12),
            _MenuCard(children: [
              if (isAdmin)
                _MenuCard.item(
                  title: '管理后台',
                  chevronColor: context.panel.textMuted,
                  onTap: () => _openRoute('/admin'),
                ),
              _MenuCard.item(
                title: '切换服务器',
                chevronColor: context.panel.textMuted,
                trailing: Text('${store.servers.length} 台',
                    style: TextStyle(
                        fontSize: 13, color: context.panel.textMuted)),
                onTap: () => _openPage((_) => const ServersPage()),
              ),
            ]),
            const SizedBox(height: 12),
            _MenuCard(children: [
              _MenuCard.item(
                title: '退出登录',
                titleColor: context.panel.error,
                chevronColor: context.panel.textMuted,
                onTap: _logout,
              ),
            ]),
          ],
        ),
      ),
    );
  }
}

/// fnOS 风格抽屉菜单卡:圆角 16 卡片,内纵排无图标列表项(项间无 divider)。
class _MenuCard extends StatelessWidget {
  const _MenuCard({required this.children});

  /// 生成一个标准列表项:title 16 号,默认 trailing chevron_right 20 textMuted。
  static ListTile item({
    required String title,
    required VoidCallback onTap,
    Color? titleColor,
    Color? chevronColor,
    Widget? trailing,
  }) {
    return ListTile(
      contentPadding: const EdgeInsets.symmetric(horizontal: 16),
      title: Text(title,
          style: TextStyle(fontSize: 16, color: titleColor)),
      trailing: trailing ??
          Icon(Icons.chevron_right, size: 20, color: chevronColor),
      onTap: onTap,
    );
  }

  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Container(
      decoration: BoxDecoration(
        color: context.panel.inputFill,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: context.panel.cardBorder),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(children: children),
    );
  }
}

/// 头部右上角圆钮(设置 / 扫码共用同款容器):深色圆角方块 + 图标
/// (对齐参考设计的圆钮形态)。
class _RoundEntryButton extends StatelessWidget {
  const _RoundEntryButton({required this.icon, required this.onTap});

  final IconData icon;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        width: 38,
        height: 38,
        decoration: BoxDecoration(
          color: context.panel.ringTrack,
          shape: BoxShape.circle,
          border: Border.all(color: context.panel.cardBorder),
        ),
        child: Icon(icon, size: 20, color: context.panel.textPrimary),
      ),
    );
  }
}
