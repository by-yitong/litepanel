import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/apps/app_entries.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 全部应用:首页应用/底部栏两张预览编辑卡 + 全部功能入口网格。
class AllAppsPage extends ConsumerWidget {
  const AllAppsPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final isAdmin = ref.watch(isAdminProvider);
    // watch 两个列表:编辑页保存返回后预览自动刷新。
    final homeApps = ref.watch(homeAppsProvider);
    final bottomTabs = ref.watch(bottomTabsProvider);
    final entries = kAppEntries.where((e) => isAdmin || !e.adminOnly).toList();
    final homeIcons =
        homeApps.take(8).map((id) => entryById(id)?.icon).whereType<IconData>().toList();
    final tabIcons = bottomTabs.map((id) => tabMetaById(id)?.icon).whereType<IconData>().toList();

    return Scaffold(
      appBar: AppBar(centerTitle: true, title: const Text('全部应用')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [
          PanelCard(
            child: Row(
              children: [
                Text('首页应用', style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(width: 8),
                Expanded(child: _MiniChipPreview(icons: homeIcons)),
                TextButton(
                  onPressed: () => context.push('/edit-home-apps'),
                  child: const Text('编辑'),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          PanelCard(
            child: Row(
              children: [
                Text('首页底部栏', style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(width: 8),
                Expanded(child: _MiniChipPreview(icons: tabIcons)),
                TextButton(
                  onPressed: () => context.push('/edit-bottom-bar'),
                  child: const Text('编辑'),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          PanelCard(
            child: GridView.count(
              crossAxisCount: 4,
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              mainAxisSpacing: 16,
              crossAxisSpacing: 8,
              childAspectRatio: 0.86,
              children: [
                for (final e in entries)
                  IconTile(
                    icon: e.icon,
                    label: e.label,
                    color: e.color,
                    size: 44,
                    onTap: () => openAppEntry(context, e, pinned: bottomTabs.contains(e.id)),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// 小图标重叠预览:30x30 圆角 9 chip,水平重叠 -7px。
class _MiniChipPreview extends StatelessWidget {
  const _MiniChipPreview({required this.icons});

  final List<IconData> icons;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      height: 30,
      child: ClipRect(
        child: Stack(
          clipBehavior: Clip.none,
          children: [
            for (int i = 0; i < icons.length; i++)
              Positioned(left: i * 23.0, child: _MiniChip(icon: icons[i])),
          ],
        ),
      ),
    );
  }
}

class _MiniChip extends StatelessWidget {
  const _MiniChip({required this.icon});

  final IconData icon;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 30,
      height: 30,
      decoration: BoxDecoration(
        color: context.panel.ringTrack,
        borderRadius: BorderRadius.circular(9),
      ),
      child: Icon(icon, size: 16, color: context.panel.textPrimary),
    );
  }
}
