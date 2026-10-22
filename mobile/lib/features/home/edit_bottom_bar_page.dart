import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/apps/app_entries.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 编辑底部导航项:home 固定首位不可移除,其余可增删与排序。
/// 与首页应用互斥:添加已在首页的应用会同步从首页移除。
class EditBottomBarPage extends ConsumerStatefulWidget {
  const EditBottomBarPage({super.key});

  /// 固定项:不可移除、位置归一化(首页恒首位)。
  static const _fixedIds = {'home'};

  @override
  ConsumerState<EditBottomBarPage> createState() => _EditBottomBarPageState();
}

class _EditBottomBarPageState extends ConsumerState<EditBottomBarPage> {
  late List<String> _selected;

  @override
  void initState() {
    super.initState();
    _selected = List.of(ref.read(bottomTabsProvider));
  }

  Future<void> _save() async {
    await ref.read(appStoreProvider).setBottomTabs(_selected);
    ref.read(bottomTabsProvider.notifier).state = List.of(_selected);
    if (mounted) Navigator.pop(context);
  }

  Future<void> _add(TabMeta t) async {
    setState(() => _selected.add(t.id));
    // 互斥:该应用已在首页 → 同步从首页移除并持久化
    final apps = ref.read(homeAppsProvider);
    if (apps.contains(t.id)) {
      final next = apps.where((a) => a != t.id).toList();
      await ref.read(appStoreProvider).setHomeApps(next);
      ref.read(homeAppsProvider.notifier).state = next;
      if (mounted) {
        ScaffoldMessenger.of(context)
          ..hideCurrentSnackBar()
          ..showSnackBar(SnackBar(content: Text('已从首页移除“${t.label}”')));
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    // 候选 = 全部 tab 减去已选;adminOnly 项对非 admin 隐藏(与 main_shell 同口径)。
    final available = [
      for (final t in kTabMetas)
        if (!_selected.contains(t.id))
          if (isAdmin || !(entryById(t.id)?.adminOnly ?? false)) t,
    ];

    return Scaffold(
      appBar: AppBar(
        automaticallyImplyLeading: false,
        leadingWidth: 72,
        leading: TextButton(
          onPressed: () => Navigator.pop(context), // 取消:不保存
          child: const Text('取消'),
        ),
        centerTitle: true,
        title: const Text('编辑底部栏'),
        actions: [
          TextButton(onPressed: _save, child: const Text('保存')),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [
          PanelCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Text('底部导航项', style: Theme.of(context).textTheme.titleMedium),
                    const Spacer(),
                    Text(
                      '长按可以拖动顺序',
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                ReorderableWrap(
                  itemCount: _selected.length,
                  itemBuilder: (context, i) {
                    final meta = tabMetaById(_selected[i]);
                    if (meta == null) return const SizedBox.shrink();
                    final fixed = EditBottomBarPage._fixedIds.contains(meta.id);
                    return IconTile(
                      icon: meta.icon,
                      label: meta.label,
                      color: context.panel.primary,
                      size: 44,
                      onTap: () {},
                      badge: fixed
                          ? null
                          : GestureDetector(
                              onTap: () => setState(() => _selected.removeAt(i)),
                              child: Container(
                                width: 18,
                                height: 18,
                                decoration: const BoxDecoration(
                                  color: Color(0xFF3F4A5E),
                                  shape: BoxShape.circle,
                                ),
                                child: const Icon(Icons.remove, size: 12, color: Colors.white),
                              ),
                            ),
                    );
                  },
                  onReorder: (from, to) => setState(() {
                    if (to > from) to--;
                    _selected.insert(to, _selected.removeAt(from));
                    // home 固定首位:拖动后立即归一化(会弹回)。
                    final hi = _selected.indexOf('home');
                    if (hi > 0) {
                      _selected.removeAt(hi);
                      _selected.insert(0, 'home');
                    }
                  }),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          PanelCard(
            child: _selected.length >= 5
                ? Padding(
                    padding: EdgeInsets.symmetric(vertical: 28),
                    child: Center(
                      child: Text(
                        '首页固定,其余可增删',
                        style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                      ),
                    ),
                  )
                : GridView.count(
                    crossAxisCount: 4,
                    shrinkWrap: true,
                    physics: const NeverScrollableScrollPhysics(),
                    mainAxisSpacing: 16,
                    crossAxisSpacing: 8,
                    childAspectRatio: 0.86,
                    children: [
                      for (final t in available)
                        IconTile(
                          icon: t.icon,
                          label: t.label,
                          color: context.panel.primary,
                          size: 44,
                          onTap: () => _add(t),
                          badge: Container(
                            width: 18,
                            height: 18,
                            decoration: BoxDecoration(
                              color: context.panel.primary,
                              shape: BoxShape.circle,
                            ),
                            child: const Icon(Icons.add, size: 12, color: Colors.white),
                          ),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }
}
