import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';

/// 站点共享管理(仅归属人 / admin 可进入)。
/// 契约:GET /shares?resourceType=site&resourceKey=<站点ID>、POST /shares(upsert)、DELETE /shares/:id。
class SharesPage extends ConsumerStatefulWidget {
  const SharesPage({super.key, required this.siteId, required this.siteName});

  final int siteId;
  final String siteName;

  @override
  ConsumerState<SharesPage> createState() => _SharesPageState();
}

class _SharesPageState extends ConsumerState<SharesPage> {
  List<Map<String, dynamic>>? _shares;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) setState(() => _loading = _shares == null);
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>(
            '/shares',
            query: {'resourceType': 'site', 'resourceKey': widget.siteId.toString()},
          );
      if (!mounted) return;
      setState(() {
        _shares = list.cast<Map<String, dynamic>>();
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
      appBar: AppBar(title: Text('共享管理 · ${widget.siteName}')),
      floatingActionButton: FloatingActionButton.extended(
        backgroundColor: context.panel.primary,
        foregroundColor: Colors.white,
        elevation: 0,
        onPressed: _addSheet,
        icon: const Icon(Icons.person_add_alt_1),
        label: const Text('新增授权'),
      ),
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
    final shares = _shares ?? const <Map<String, dynamic>>[];
    if (shares.isEmpty) {
      return ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        children: const [
          Padding(
            padding: EdgeInsets.symmetric(vertical: 80),
            child: EmptyState(text: '暂无共享授权'),
          ),
        ],
      );
    }
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 96),
        children: [
          for (final sh in shares)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: _shareCard(sh),
            ),
        ],
      ),
    );
  }

  Widget _shareCard(Map<String, dynamic> sh) {
    final isAll = sh['targetType'] == 'all';
    final target = isAll ? '所有用户' : ((sh['targetUsername'] as String?) ?? '--');
    final perms = ((sh['perms'] as String?) ?? 'view').split(',');
    return PanelCard(
      padding: const EdgeInsets.all(14),
      child: Row(
        children: [
          Container(
            width: 38,
            height: 38,
            decoration: BoxDecoration(
              color: context.panel.inputFill,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: context.panel.cardBorder),
            ),
            child: Icon(
              isAll ? Icons.groups_outlined : Icons.person_outline,
              size: 20,
              color: const Color(0xFF7DA2FF),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(target,
                    style:
                        const TextStyle(fontSize: 14.5, fontWeight: FontWeight.w600)),
                const SizedBox(height: 6),
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: [
                    for (final p in perms)
                      _PermChip(_permLabel(p.trim())),
                    Text('更新于 ${formatTime((sh['updatedAt'] as String?) ?? '')}',
                        style: TextStyle(
                            fontSize: 11, color: context.panel.textMuted)),
                  ],
                ),
              ],
            ),
          ),
          IconButton(
            tooltip: '撤销授权',
            icon: Icon(Icons.delete_outline, size: 20, color: context.panel.error),
            onPressed: () => _revoke(sh),
          ),
        ],
      ),
    );
  }

  String _permLabel(String p) =>
      p == 'manage' ? '管理' : (p == 'delete' ? '删除' : '查看');

  Future<void> _revoke(Map<String, dynamic> sh) async {
    final isAll = sh['targetType'] == 'all';
    final target = isAll ? '所有用户' : ((sh['targetUsername'] as String?) ?? '--');
    final ok = await ConfirmSheet.show(
      context,
      title: '撤销对「$target」的共享授权?撤销后其立即失去访问权限',
      danger: true,
      confirmLabel: '撤销',
    );
    if (!ok || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete('/shares/${(sh['id'] as num).toInt()}');
      _toast('授权已撤销');
      _load(silent: true);
    } catch (e) {
      _toast(e.toString());
    }
  }

  // ------------------------------------------------------------- 新增授权

  Future<void> _addSheet() async {
    // 共享目标候选用户(GET /users/options,所有登录用户可用);失败降级为手输用户名
    List<String> candidates = const [];
    try {
      final r = await ref.read(apiClientProvider).get<Map<String, dynamic>>('/users/options');
      candidates = ((r['users'] as List?) ?? const [])
          .whereType<Map>()
          .map((u) => (u['username'] as String?) ?? '')
          .where((u) => u.isNotEmpty)
          .toList();
    } catch (_) {}

    if (!mounted) return;
    String targetType = 'user';
    String? username;
    bool manage = false;
    bool delete = false;

    var ok = false;
    await FormSheet.show(
      context,
      title: '新增共享授权',
      submitLabel: '授权',
      children: [
        StatefulBuilder(
          builder: (context, setSheetState) => Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Wrap(
                spacing: 8,
                children: [
                  ChoiceChip(
                    label: Text('指定用户',
                        style: TextStyle(
                            fontSize: 12.5,
                            color:
                                targetType == 'user' ? Colors.white : context.panel.textMuted)),
                    selected: targetType == 'user',
                    onSelected: (_) => setSheetState(() => targetType = 'user'),
                    selectedColor: context.panel.primary,
                    showCheckmark: false,
                    visualDensity: VisualDensity.compact,
                    backgroundColor: context.panel.inputFill,
                    side: BorderSide(color: context.panel.cardBorder),
                  ),
                  ChoiceChip(
                    label: Text('所有用户',
                        style: TextStyle(
                            fontSize: 12.5,
                            color:
                                targetType == 'all' ? Colors.white : context.panel.textMuted)),
                    selected: targetType == 'all',
                    onSelected: (_) => setSheetState(() => targetType = 'all'),
                    selectedColor: context.panel.primary,
                    showCheckmark: false,
                    visualDensity: VisualDensity.compact,
                    backgroundColor: context.panel.inputFill,
                    side: BorderSide(color: context.panel.cardBorder),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              if (targetType == 'user')
                (candidates.isNotEmpty
                    ? DropdownButtonFormField<String>(
                        initialValue: candidates.contains(username) ? username : null,
                        decoration: const InputDecoration(labelText: '目标用户'),
                        items: [
                          for (final u in candidates)
                            DropdownMenuItem<String>(value: u, child: Text(u)),
                        ],
                        onChanged: (v) => setSheetState(() => username = v),
                      )
                    : TextFormField(
                        decoration: const InputDecoration(labelText: '目标用户名'),
                        onChanged: (v) => username = v,
                      )),
              CheckboxListTile(
                value: true,
                onChanged: null,
                dense: true,
                contentPadding: EdgeInsets.zero,
                title: const Text('查看(恒有)', style: TextStyle(fontSize: 14)),
              ),
              CheckboxListTile(
                value: manage,
                onChanged: (v) => setSheetState(() => manage = v ?? false),
                dense: true,
                contentPadding: EdgeInsets.zero,
                title: const Text('管理(修改配置、启停)', style: TextStyle(fontSize: 14)),
              ),
              CheckboxListTile(
                value: delete,
                onChanged: (v) => setSheetState(() => delete = v ?? false),
                dense: true,
                contentPadding: EdgeInsets.zero,
                title: const Text('删除(删除站点)', style: TextStyle(fontSize: 14)),
              ),
            ],
          ),
        ),
      ],
      onSubmit: () async {
        final perms = <String>['view'];
        if (manage) perms.add('manage');
        if (delete) perms.add('delete');
        if (targetType == 'user' && (username == null || username!.trim().isEmpty)) {
          throw ApiError(400, '请选择目标用户');
        }
        await ref.read(apiClientProvider).post('/shares', body: {
          'resourceType': 'site',
          'resourceKey': widget.siteId.toString(),
          'targetType': targetType,
          if (targetType == 'user') 'targetUsername': username!.trim(),
          'perms': perms,
        });
        ok = true;
      },
    );
    if (ok) {
      _toast('授权已保存');
      _load(silent: true);
    }
  }
}

class _PermChip extends StatelessWidget {
  const _PermChip(this.label);

  final String label;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: context.panel.pending.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label,
          style:
              TextStyle(fontSize: 11.5, height: 1.3, color: context.panel.pending)),
    );
  }
}
