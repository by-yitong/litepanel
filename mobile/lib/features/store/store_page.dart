import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'store_install_page.dart';

/// 软件商店页(Docker 应用目录):分类筛选 + 应用卡(含已装实例)。
class StorePage extends ConsumerStatefulWidget {
  const StorePage({super.key});

  @override
  ConsumerState<StorePage> createState() => _StorePageState();
}

class _StorePageState extends ConsumerState<StorePage> {
  List<Map<String, dynamic>>? _apps;
  bool _loading = true;
  String? _error;
  String _category = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) setState(() => _loading = _apps == null);
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/store/apps');
      if (!mounted) return;
      setState(() {
        _apps = list.cast<Map<String, dynamic>>();
        _error = null;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  void _toast(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('软件商店')),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    final apps = _apps ?? const <Map<String, dynamic>>[];
    final categories = <String>[];
    for (final a in apps) {
      final c = (a['category'] as String?) ?? '';
      if (c.isNotEmpty && !categories.contains(c)) categories.add(c);
    }
    final filtered = _category.isEmpty
        ? apps
        : apps.where((a) => (a['category'] as String?) == _category).toList();

    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          SizedBox(
            height: 34,
            child: ListView(
              scrollDirection: Axis.horizontal,
              children: [
                for (final c in ['', ...categories])
                  Padding(
                    padding: const EdgeInsets.only(right: 8),
                    child: ChoiceChip(
                      label: Text(c.isEmpty ? '全部' : c,
                          style: TextStyle(
                              fontSize: 12.5,
                              color:
                                  _category == c ? Colors.white : context.panel.textMuted)),
                      selected: _category == c,
                      onSelected: (_) => setState(() => _category = c),
                      selectedColor: context.panel.primary,
                      showCheckmark: false,
                      visualDensity: VisualDensity.compact,
                      backgroundColor: context.panel.inputFill,
                      side: BorderSide(color: context.panel.cardBorder),
                    ),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          if (filtered.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 60),
              child: EmptyState(text: '该分类暂无应用'),
            )
          else
            for (final a in filtered)
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: _appCard(a),
              ),
        ],
      ),
    );
  }

  Widget _appCard(Map<String, dynamic> app) {
    final id = (app['id'] as String?) ?? '';
    final name = (app['name'] as String?) ?? id;
    final description = (app['description'] as String?) ?? '';
    final versions = ((app['versions'] as List?) ?? const []).cast<String>();
    final installed =
        ((app['installed'] as List?) ?? const []).cast<Map<String, dynamic>>();
    return PanelCard(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Flexible(
                          child: Text(name,
                              style: const TextStyle(
                                  fontSize: 15, fontWeight: FontWeight.w600),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis),
                        ),
                        if (versions.isNotEmpty) ...[
                          const SizedBox(width: 8),
                          _MiniChip(
                              'v${versions.join(' / v')}',
                              color: context.panel.primary),
                        ],
                      ],
                    ),
                    if (description.isNotEmpty) ...[
                      const SizedBox(height: 4),
                      Text(description,
                          style: TextStyle(
                              fontSize: 12.5, color: context.panel.textMuted),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis),
                    ],
                  ],
                ),
              ),
              const SizedBox(width: 10),
              FilledButton.tonal(
                onPressed: () => _openInstall(id, name),
                style: FilledButton.styleFrom(
                  backgroundColor: context.panel.primary.withValues(alpha: 0.15),
                  foregroundColor: context.panel.primary,
                  minimumSize: const Size(0, 34),
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  textStyle:
                      const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                ),
                child: const Text('安装'),
              ),
            ],
          ),
          if (installed.isNotEmpty) ...[
            const SizedBox(height: 10),
            Container(height: 1, color: context.panel.cardBorder),
            const SizedBox(height: 8),
            Text('已装实例',
                style: TextStyle(fontSize: 11, color: context.panel.textMuted)),
            const SizedBox(height: 4),
            Wrap(
              spacing: 6,
              runSpacing: 4,
              children: [
                for (final inst in installed)
                  ActionChip(
                    label: Text(
                        '${inst['name']} · ${inst['version']}(#${inst['appId']})',
                        style: TextStyle(
                            fontSize: 11, color: context.panel.textMuted)),
                    backgroundColor: context.panel.inputFill,
                    side: BorderSide(color: context.panel.cardBorder),
                    visualDensity: VisualDensity.compact,
                    onPressed: () => _toast('已安装的应用请在「应用」页管理'),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Future<void> _openInstall(String id, String name) async {
    final installed = await pushRoot<bool>(
      context,
      (_) => StoreInstallPage(appId: id, appName: name),
    );
    if (installed == true) {
      _toast('安装任务已创建,请在「任务」页查看进度');
      _load(silent: true);
    }
  }
}

class _MiniChip extends StatelessWidget {
  const _MiniChip(this.label, {this.color});

  final String label;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final c = color ?? context.panel.stopped;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: c.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label,
          style: TextStyle(fontSize: 11.5, height: 1.3, color: c)),
    );
  }
}
