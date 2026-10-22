import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 管理后台页:集中全部 admin 独有入口(用户管理 / 系统信息)。
/// 首页应用池不再展示这些入口;非 admin 打开(兜底)仅提示无权限。
class AdminPage extends ConsumerWidget {
  const AdminPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(title: const Text('管理后台')),
      body: isAdmin ? const _AdminGrid() : const _Forbidden(),
    );
  }
}

class _Forbidden extends StatelessWidget {
  const _Forbidden();

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Text('需要管理员权限',
          style: TextStyle(fontSize: 14, color: context.panel.textMuted)),
    );
  }
}

class _AdminGrid extends StatelessWidget {
  const _AdminGrid();

  static const _items = <({String title, String subtitle, IconData icon, Color color, String route})>[
    (
      title: '用户管理',
      subtitle: '账号与权限',
      icon: Icons.group_outlined,
      color: Color(0xFF14B8A6),
      route: '/users',
    ),
    (
      title: '系统信息',
      subtitle: '硬件与系统',
      icon: Icons.developer_board,
      color: Color(0xFF3D7FFF),
      route: '/system-info',
    ),
  ];

  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        Text('管理员专属功能集中在此,首页应用不再重复展示',
            style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
        const SizedBox(height: 12),
        GridView.count(
          crossAxisCount: 2,
          shrinkWrap: true,
          physics: const NeverScrollableScrollPhysics(),
          mainAxisSpacing: 12,
          crossAxisSpacing: 12,
          childAspectRatio: 1.25,
          children: [
            for (final item in _items)
              PanelCard(
                onTap: () => context.push(item.route),
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  crossAxisAlignment: CrossAxisAlignment.center,
                  children: [
                    Icon(item.icon, size: 32, color: item.color),
                    const SizedBox(height: 8),
                    Text(item.title,
                        style: const TextStyle(
                            fontSize: 14, fontWeight: FontWeight.w600)),
                    const SizedBox(height: 2),
                    Text(item.subtitle,
                        style: TextStyle(
                            fontSize: 11, color: context.panel.textMuted)),
                  ],
                ),
              ),
          ],
        ),
      ],
    );
  }
}
