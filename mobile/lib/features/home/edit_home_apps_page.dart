import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/apps/app_entries.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 编辑首页应用:上卡已选(减号移除 + 长按拖动排序),下卡可添加(加号)。
/// 规则:最多 9 个;与底栏互斥(添加已在底栏的应用会同步从底栏移除)。
class EditHomeAppsPage extends ConsumerStatefulWidget {
  const EditHomeAppsPage({super.key});

  @override
  ConsumerState<EditHomeAppsPage> createState() => _EditHomeAppsPageState();
}

class _EditHomeAppsPageState extends ConsumerState<EditHomeAppsPage> {
  late List<String> _selected;

  @override
  void initState() {
    super.initState();
    _selected = List.of(ref.read(homeAppsProvider));
  }

  Future<void> _save() async {
    await ref.read(appStoreProvider).setHomeApps(_selected);
    ref.read(homeAppsProvider.notifier).state = List.of(_selected);
    if (mounted) Navigator.pop(context);
  }

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _add(AppEntry e) async {
    if (_selected.length >= kMaxHomeApps) {
      _toast('最多添加 $kMaxHomeApps 个应用');
      return;
    }
    setState(() => _selected.add(e.id));
    // 互斥:该应用已在底栏 → 同步从底栏移除并持久化
    final tabs = ref.read(bottomTabsProvider);
    if (tabs.contains(e.id)) {
      final next = tabs.where((t) => t != e.id).toList();
      await ref.read(appStoreProvider).setBottomTabs(next);
      ref.read(bottomTabsProvider.notifier).state = next;
      if (mounted) _toast('已从底部栏移除“${e.label}”');
    }
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    final pool = kAppEntries.where((e) => isAdmin || !e.adminOnly).toList();
    final available = pool.where((e) => !_selected.contains(e.id)).toList();

    return Scaffold(
      appBar: AppBar(
        automaticallyImplyLeading: false,
        leadingWidth: 72,
        leading: TextButton(
          onPressed: () => Navigator.pop(context), // 取消:不保存
          child: const Text('取消'),
        ),
        centerTitle: true,
        title: const Text('编辑应用'),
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
                    Text('首页应用', style: Theme.of(context).textTheme.titleMedium),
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
                    final e = entryById(_selected[i]);
                    if (e == null) return const SizedBox.shrink();
                    return IconTile(
                      icon: e.icon,
                      label: e.label,
                      color: e.color,
                      size: 44,
                      onTap: () {},
                      // 仅多于 1 个时显示减号,避免清空首页网格。
                      badge: _selected.length > 1
                          ? GestureDetector(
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
                            )
                          : null,
                    );
                  },
                  onReorder: (from, to) => setState(() {
                    if (to > from) to--;
                    _selected.insert(to, _selected.removeAt(from));
                  }),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          PanelCard(
            child: GridView.count(
              crossAxisCount: 5,
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              mainAxisSpacing: 16,
              crossAxisSpacing: 8,
              childAspectRatio: 0.86,
              children: [
                for (final e in available)
                  IconTile(
                    icon: e.icon,
                    label: e.label,
                    color: e.color,
                    size: 44,
                    onTap: () => _add(e),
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
