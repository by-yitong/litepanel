import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/api/sse.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'site_form_page.dart';
import 'shares_page.dart';

/// 站点页:Nginx 状态条 + 类型筛选 + 站点列表(操作 sheet)。
class SitesPage extends ConsumerStatefulWidget {
  const SitesPage({super.key});

  @override
  ConsumerState<SitesPage> createState() => _SitesPageState();
}

class _SitesPageState extends ConsumerState<SitesPage> {
  static const Map<String, String> _filters = <String, String>{
    '': '全部',
    'static': '静态',
    'php': 'PHP',
    'node': 'Node',
    'go': 'Go',
    'python': 'Python',
    'java': 'Java',
    'docker': 'Docker',
    'proxy': '反代',
  };

  List<Map<String, dynamic>>? _sites;
  bool _loading = true;
  String? _error;
  String _filter = '';
  Map<String, dynamic>? _nginx;

  bool get _isAdmin => ref.read(isAdminProvider);
  bool get _nginxInstalled => _nginx?['installed'] == true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) {
      setState(() => _loading = _sites == null);
    }
    final api = ref.read(apiClientProvider);
    try {
      final list = await api.get<List<dynamic>>('/sites');
      if (!mounted) return;
      setState(() {
        _sites = list.cast<Map<String, dynamic>>();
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
    try {
      final st = await api.get<Map<String, dynamic>>('/websites/status');
      if (!mounted) return;
      setState(() => _nginx = (st['nginx'] as Map?)?.cast<String, dynamic>());
    } catch (_) {
      // 状态条失败不阻塞站点列表
    }
  }

  void _toast(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  // ------------------------------------------------------------- Nginx 管理

  Future<void> _nginxOp(String op) async {
    final api = ref.read(apiClientProvider);
    try {
      await api.post('/websites/operations', body: {'operation': op});
      _toast('Nginx ${_opLabel(op)}成功');
      _load(silent: true);
    } catch (e) {
      _toast(e.toString());
    }
  }

  String _opLabel(String op) =>
      op == 'start' ? '启动' : (op == 'stop' ? '停止' : '重启');

  Future<void> _installNginx() async {
    final api = ref.read(apiClientProvider);
    try {
      await api.post<Map<String, dynamic>>('/websites/install');
      _toast('Nginx 安装任务已创建,请在「任务」页查看进度');
      _load(silent: true);
    } catch (e) {
      _toast(e.toString());
    }
  }

  void _openNginxLogs() {
    final api = ref.read(apiClientProvider);
    pushRoot<void>(
      context,
      (_) => LogViewPage(
        title: 'Nginx 日志',
        // 历史行由 SSE 流尾部携带(tail=200),initialLines 置空避免重复
        initialLines: Future.value(const <String>[]),
        follow: api.sseLines(path: '/websites/logs',
            query: const {'tail': 200, 'follow': 1}),
      ),
    );
  }

  void _openNginxConf() {
    final api = ref.read(apiClientProvider);
    pushRoot<void>(
      context,
      (_) => LogViewPage(
        title: 'nginx.conf',
        initialLines: api.get<Map<String, dynamic>>('/websites/config').then((m) {
          final content = (m['content'] as String?) ?? '';
          return content.isEmpty ? const <String>[] : content.split('\n');
        }),
      ),
    );
  }

  void _onNginxMenu(String value) {
    if (value == 'logs') {
      _openNginxLogs();
    } else if (value == 'config') {
      _openNginxConf();
    } else {
      _nginxOp(value);
    }
  }

  // ------------------------------------------------------------- 页面骨架

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('站点'),
        actions: [
          if (_isAdmin)
            PopupMenuButton<String>(
              tooltip: 'Nginx 管理',
              icon: const Icon(Icons.tune),
              onSelected: _onNginxMenu,
              itemBuilder: (_) => [
                if (_nginxInstalled) ...[
                  const PopupMenuItem(value: 'start', child: Text('启动 Nginx')),
                  const PopupMenuItem(value: 'stop', child: Text('停止 Nginx')),
                  const PopupMenuItem(value: 'restart', child: Text('重启 Nginx')),
                ],
                const PopupMenuItem(value: 'logs', child: Text('Nginx 日志')),
                const PopupMenuItem(value: 'config', child: Text('查看 nginx.conf')),
              ],
            ),
          const SizedBox(width: 4),
        ],
      ),
      floatingActionButton: FloatingActionButton.extended(
        backgroundColor: context.panel.primary,
        foregroundColor: Colors.white,
        elevation: 0,
        onPressed: _openCreate,
        icon: const Icon(Icons.add),
        label: const Text('创建站点'),
      ),
      body: _buildBody(),
    );
  }

  Future<void> _openCreate() async {
    final created = await pushRoot<bool>(context, (_) => const SiteFormPage());
    if (created == true) _load(silent: true);
  }

  Widget _buildBody() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    final sites = _sites ?? const <Map<String, dynamic>>[];
    final filtered = _filter.isEmpty
        ? sites
        : sites.where((s) => s['type'] == _filter).toList();

    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 96),
        children: [
          _nginxBar(),
          if (!_isAdmin && _nginx != null && !_nginxInstalled) ...[
            const SizedBox(height: 12),
            const WarnBar(text: '站点功能需要管理员安装 Nginx'),
          ],
          const SizedBox(height: 12),
          _filterBar(),
          const SizedBox(height: 12),
          if (filtered.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 60),
              child: EmptyState(text: '暂无站点,点击右下角创建'),
            )
          else
            for (final s in filtered)
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: _siteCard(s),
              ),
        ],
      ),
    );
  }

  Widget _nginxBar() {
    final c = _nginx;
    final installed = c?['installed'] == true;
    final running = c?['running'] == true;
    final version = (c?['version'] as String?) ?? '';
    final httpPort = (c?['httpPort'] as num?)?.toInt() ?? 80;
    final httpsPort = (c?['httpsPort'] as num?)?.toInt() ?? 443;
    return PanelCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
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
            child: const Icon(Icons.language, size: 20, color: Color(0xFF7DA2FF)),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    const Text('Nginx',
                        style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600)),
                    const SizedBox(width: 8),
                    Container(
                      width: 7,
                      height: 7,
                      decoration: BoxDecoration(
                        color: running ? context.panel.success : context.panel.stopped,
                        shape: BoxShape.circle,
                      ),
                    ),
                    const SizedBox(width: 5),
                    Text(
                      installed ? (running ? '运行中' : '未运行') : '未安装',
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                    ),
                  ],
                ),
                const SizedBox(height: 2),
                Text(
                  installed
                      ? 'v${version.isEmpty ? '?' : version} · HTTP $httpPort / HTTPS $httpsPort'
                      : '反向代理与静态托管核心组件',
                  style: TextStyle(fontSize: 11.5, color: context.panel.textMuted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ],
            ),
          ),
          if (_isAdmin && !installed)
            FilledButton.tonal(
              onPressed: _installNginx,
              style: FilledButton.styleFrom(
                backgroundColor: context.panel.primary.withValues(alpha: 0.15),
                foregroundColor: context.panel.primary,
                minimumSize: const Size(0, 36),
                padding: const EdgeInsets.symmetric(horizontal: 14),
                textStyle:
                    const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
              ),
              child: const Text('安装 Nginx'),
            ),
        ],
      ),
    );
  }

  Widget _filterBar() {
    return SizedBox(
      height: 34,
      child: ListView(
        scrollDirection: Axis.horizontal,
        children: [
          for (final e in _filters.entries)
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: ChoiceChip(
                label: Text(e.value,
                    style: TextStyle(
                        fontSize: 12.5,
                        color: _filter == e.key ? Colors.white : context.panel.textMuted)),
                selected: _filter == e.key,
                onSelected: (_) => setState(() => _filter = e.key),
                selectedColor: context.panel.primary,
                showCheckmark: false,
                visualDensity: VisualDensity.compact,
                backgroundColor: context.panel.inputFill,
                side: BorderSide(color: context.panel.cardBorder),
              ),
            ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 站点卡片

  Widget _siteCard(Map<String, dynamic> site) {
    final domains = (site['domains'] as List?)?.cast<String>() ?? const <String>[];
    final primary = domains.isNotEmpty ? domains.first : '--';
    final enabled = site['enabled'] == true;
    final shared = site['shared'] == true;
    final type = (site['type'] as String?) ?? '';
    final httpsMode = (site['httpsMode'] as String?) ?? 'auto';
    final httpsLabel =
        httpsMode == 'auto' ? 'HTTPS' : (httpsMode == 'http' ? 'HTTP' : '证书');
    final remark = ((site['remark'] as String?) ?? '').trim();
    return PanelCard(
      onTap: () => _siteActions(site),
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                width: 8,
                height: 8,
                decoration: BoxDecoration(
                  color: enabled ? context.panel.success : context.panel.stopped,
                  shape: BoxShape.circle,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(primary,
                    style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
              if (domains.length > 1)
                Text('+${domains.length - 1}',
                    style:
                        TextStyle(fontSize: 12, color: context.panel.textMuted)),
              const SizedBox(width: 6),
              Icon(Icons.chevron_right, size: 18, color: context.panel.textMuted),
            ],
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            runSpacing: 4,
            children: [
              _MiniChip(kSiteTypeLabels[type] ?? type, color: context.panel.primary),
              _MiniChip(httpsLabel),
              if (shared) _MiniChip('共享${_permsLabel(site)}', color: context.panel.pending),
              if (_isAdmin)
                _MiniChip('owner:${(site['ownerUsername'] as String?) ?? '--'}'),
            ],
          ),
          if (remark.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(remark,
                style:
                    TextStyle(fontSize: 12, color: context.panel.textMuted),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ],
        ],
      ),
    );
  }

  String _permsLabel(Map<String, dynamic> site) {
    final perms = ((site['sharedPerms'] as List?) ?? const []).cast<String>();
    final names = <String>[];
    if (perms.contains('view')) names.add('查看');
    if (perms.contains('manage')) names.add('管理');
    if (perms.contains('delete')) names.add('删除');
    return names.isEmpty ? '' : '(${names.join(',')})';
  }

  // ------------------------------------------------------------- 操作 sheet

  Future<void> _siteActions(Map<String, dynamic> site) async {
    final id = (site['id'] as num).toInt();
    final shared = site['shared'] == true;
    final perms = ((site['sharedPerms'] as List?) ?? const []).cast<String>();
    final canManage = !shared || perms.contains('manage');
    final canDelete = !shared || perms.contains('delete');
    final canShare = !shared; // 归属人或 admin
    final enabled = site['enabled'] == true;
    final domains = (site['domains'] as List?)?.cast<String>() ?? const <String>[];
    final primary = domains.isNotEmpty ? domains.first : '--';

    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheetCtx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(primary,
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            if (canManage)
              ListTile(
                leading: Icon(enabled
                    ? Icons.visibility_off_outlined
                    : Icons.check_circle_outline),
                title: Text(enabled ? '禁用' : '启用'),
                onTap: () => Navigator.pop(sheetCtx, enabled ? 'disable' : 'enable'),
              ),
            if (canManage)
              ListTile(
                leading: const Icon(Icons.edit_outlined),
                title: const Text('编辑'),
                onTap: () => Navigator.pop(sheetCtx, 'edit'),
              ),
            if (canShare)
              ListTile(
                leading: const Icon(Icons.share_outlined),
                title: const Text('共享管理'),
                onTap: () => Navigator.pop(sheetCtx, 'share'),
              ),
            if (canDelete)
              ListTile(
                leading: Icon(Icons.delete_outline, color: context.panel.error),
                title: Text('删除',
                    style: TextStyle(color: context.panel.error)),
                onTap: () => Navigator.pop(sheetCtx, 'delete'),
              ),
            const SizedBox(height: 6),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    final api = ref.read(apiClientProvider);
    switch (action) {
      case 'enable':
      case 'disable':
        try {
          await api.post('/sites/$id/operations', body: {'operation': action});
          _toast(action == 'enable' ? '站点已启用' : '站点已禁用');
          _load(silent: true);
        } catch (e) {
          _toast(e.toString());
        }
      case 'edit':
        final saved =
            await pushRoot<bool>(context, (_) => SiteFormPage(site: site));
        if (saved == true) _load(silent: true);
      case 'share':
        await pushRoot<void>(
          context,
          (_) => SharesPage(siteId: id, siteName: primary),
        );
        _load(silent: true);
      case 'delete':
        final ok = await ConfirmSheet.show(
          context,
          title: '删除站点 $primary?其共享授权将一并清理',
          danger: true,
          confirmLabel: '删除',
        );
        if (!ok || !mounted) return;
        try {
          await api.delete('/sites/$id');
          _toast('站点已删除');
        } on ApiError catch (e) {
          // 跨用户不可见(404)按删除后刷新处理
          _toast(e.code == 404 ? '站点已不存在' : e.message);
        } catch (e) {
          _toast(e.toString());
        }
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
