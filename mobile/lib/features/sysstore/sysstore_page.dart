import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter/services.dart';

import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 系统软件商店(原生安装,全机共用):能力条 + 5 应用卡。
/// 读接口所有人可用;安装/服务/卸载 admin-only。
class SysstorePage extends ConsumerStatefulWidget {
  const SysstorePage({super.key});

  @override
  ConsumerState<SysstorePage> createState() => _SysstorePageState();
}

class _SysstorePageState extends ConsumerState<SysstorePage> {
  Map<String, dynamic>? _cap;
  List<Map<String, dynamic>>? _apps;
  bool _loading = true;
  String? _error;
  Timer? _pollTimer;

  bool get _isAdmin => ref.read(isAdminProvider);

  @override
  void initState() {
    super.initState();
    _load();
    // installing 期间 5s 轮询
    _pollTimer = Timer.periodic(const Duration(seconds: 5), (_) {
      if (_needsPoll) _load(silent: true);
    });
  }

  @override
  void dispose() {
    _pollTimer?.cancel();
    super.dispose();
  }

  bool get _needsPoll => (_apps ?? const <Map<String, dynamic>>[]).any((a) {
    final ins = a['installed'] as Map?;
    return ins != null && ins['status'] == 'installing';
  });

  Future<void> _load({bool silent = false}) async {
    if (!silent) setState(() => _loading = _apps == null);
    final api = ref.read(apiClientProvider);
    try {
      final cap = await api.get<Map<String, dynamic>>('/sysstore/capability');
      if (mounted) setState(() => _cap = cap);
    } catch (_) {
      // 能力探测失败不阻塞列表
    }
    try {
      final list = await api.get<List<dynamic>>('/sysstore/apps');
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

  static String _random16() {
    const chars =
        'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789';
    final r = Random();
    return List.generate(16, (_) => chars[r.nextInt(chars.length)]).join();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('系统软件商店')),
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
    final capBar = _capabilityBar();
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          if (capBar != null) ...[
            capBar,
            const SizedBox(height: 12),
          ],
          if (apps.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 60),
              child: EmptyState(text: '商店目录为空'),
            )
          else
            for (final a in apps)
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: _appCard(a),
              ),
        ],
      ),
    );
  }

  Widget? _capabilityBar() {
    final c = _cap;
    if (c == null) return null;
    final pm = (c['pm'] as String?) ?? 'none';
    final privileged = c['privileged'] == true;
    final warning = ((c['warning'] as String?) ?? '').trim();
    if (pm != 'none' && privileged && warning.isEmpty) return null;
    final text = warning.isNotEmpty
        ? warning
        : (pm == 'none'
            ? '未检测到受支持的包管理器(dnf/yum/apt),无法安装系统软件'
            : '需要 root 权限或免密 sudo 才能安装系统软件');
    return WarnBar(text: text);
  }

  // ------------------------------------------------------------- 应用卡

  (String, Color) _statusOf(Map<String, dynamic> app) {
    final ins = app['installed'] as Map?;
    if (ins == null) return ('未安装', context.panel.stopped);
    switch (ins['status'] as String?) {
      case 'installing':
        return ('安装中', context.panel.pending);
      case 'error':
        return ('异常', context.panel.error);
      case 'installed':
        final active = ins['serviceActive'] == true;
        final enabled = ins['serviceEnabled'] == true;
        return (
          active && enabled ? '运行中' : '已安装',
          active && enabled ? context.panel.success : context.panel.stopped
        );
      default:
        return ((ins['status'] as String?) ?? '未知', context.panel.stopped);
    }
  }

  Widget _appCard(Map<String, dynamic> app) {
    final name = (app['name'] as String?) ?? '';
    final category = (app['category'] as String?) ?? '';
    final description = (app['description'] as String?) ?? '';
    final passwordLabel = (app['passwordLabel'] as String?) ?? '';
    final note = (app['note'] as String?) ?? '';
    final ports = ((app['ports'] as List?) ?? const []).cast<Map>();
    final portText = ports
        .map((p) {
          final n = (p['note'] as String?) ?? '';
          return '${p['port']}/${p['proto']}${n.isEmpty ? '' : '($n)'}';
        })
        .join('  ');
    final ins = app['installed'] as Map?;
    final insStatus = (ins?['status'] as String?) ?? '';
    final canInstall = ins == null || insStatus == 'error';
    final canService = ins != null && insStatus == 'installed';
    final canUninstall = ins != null && insStatus != 'installing';
    final (statusLabel, statusColor) = _statusOf(app);

    return PanelCard(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Row(
                  children: [
                    Flexible(
                      child: Text(name,
                          style: const TextStyle(
                              fontSize: 15, fontWeight: FontWeight.w600),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis),
                    ),
                    const SizedBox(width: 8),
                    _MiniChip(category),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              _StatusChip(label: statusLabel, color: statusColor),
            ],
          ),
          if (description.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(description,
                style:
                    TextStyle(fontSize: 12.5, color: context.panel.textMuted)),
          ],
          if (portText.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text('端口:$portText',
                style: monoStyle(fontSize: 11, color: context.panel.textMuted)),
          ],
          if (passwordLabel.isNotEmpty && ins == null)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text('安装时可设置$passwordLabel,留空由系统随机生成',
                  style:
                      TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
            ),
          if (note.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(note,
                  style:
                      TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
            ),
          if (ins != null) ...[
            const SizedBox(height: 10),
            Container(height: 1, color: context.panel.cardBorder),
            const SizedBox(height: 8),
            _kv('版本', ((ins['version'] as String?) ?? '').isEmpty
                ? '--'
                : (ins['version'] as String)),
            _kv('服务', ins['serviceActive'] == true ? '运行中' : '未运行'),
            _kv('自启', ins['serviceEnabled'] == true ? '已启用' : '未启用'),
            if (((ins['package'] as String?) ?? '').isNotEmpty)
              _kv('实际包名', ins['package'] as String),
            if (((ins['password'] as String?) ?? '').isNotEmpty)
              _passwordRow(ins['password'] as String),
            if (insStatus == 'error' &&
                ((ins['message'] as String?) ?? '').isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 4),
                child: Text(ins['message'] as String,
                    style:
                        TextStyle(fontSize: 11.5, color: context.panel.error)),
              ),
          ],
          if (_isAdmin && (canInstall || canService || canUninstall)) ...[
            const SizedBox(height: 12),
            Row(
              children: [
                if (canInstall)
                  Expanded(
                    child: FilledButton.icon(
                      onPressed: () => _installSheet(app),
                      icon: const Icon(Icons.download_outlined, size: 18),
                      label: Text(insStatus == 'error' ? '重新安装' : '安装'),
                    ),
                  ),
                if (canInstall && canUninstall) const SizedBox(width: 8),
                if (canUninstall)
                  Expanded(
                    child: OutlinedButton(
                      onPressed: () => _uninstallSheet(app),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: context.panel.error,
                        side: BorderSide(color: context.panel.error.withValues(alpha: 0.4)),
                      ),
                      child: const Text('卸载'),
                    ),
                  ),
              ],
            ),
            if (canService) ...[
              const SizedBox(height: 8),
              OutlinedButton.icon(
                onPressed: () => _serviceSheet(app),
                style: OutlinedButton.styleFrom(
                  minimumSize: const Size.fromHeight(42),
                  side: BorderSide(color: context.panel.cardBorder),
                ),
                icon: const Icon(Icons.settings_suggest_outlined, size: 18),
                label: const Text('服务管理(启动 / 停止 / 重启)', style: TextStyle(fontSize: 13.5)),
              ),
            ],
          ],
        ],
      ),
    );
  }

  Widget _kv(String label, String value) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 3),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
              width: 70,
              child: Text(label,
                  style:
                      TextStyle(fontSize: 12, color: context.panel.textMuted))),
          Expanded(
            child: Text(value, style: monoStyle(color: context.panel.textPrimary, fontSize: 12)),
          ),
        ],
      ),
    );
  }

  Widget _passwordRow(String password) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 3),
      child: Row(
        children: [
          SizedBox(
              width: 70,
              child: Text('密码',
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted))),
          Expanded(
            child: Text(password, style: monoStyle(color: context.panel.textPrimary, fontSize: 12)),
          ),
          IconButton(
            tooltip: '复制密码',
            visualDensity: VisualDensity.compact,
            icon: Icon(Icons.copy_outlined, size: 16, color: context.panel.textMuted),
            onPressed: () async {
              await Clipboard.setData(ClipboardData(text: password));
              _toast('密码已复制到剪贴板');
            },
          ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 安装(admin)

  Future<void> _installSheet(Map<String, dynamic> app) async {
    final name = (app['name'] as String?) ?? '';
    final passwordLabel = (app['passwordLabel'] as String?) ?? '';
    final needsPw = passwordLabel.isNotEmpty;
    final pwCtrl = TextEditingController();

    var ok = false;
    await FormSheet.show(
      context,
      title: '安装 $name',
      submitLabel: '安装',
      children: [
        if (needsPw)
          TextFormField(
            controller: pwCtrl,
            decoration: InputDecoration(
              labelText: '$passwordLabel(可选)',
              hintText: '留空由系统随机生成 16 位密码',
              suffixIcon: IconButton(
                tooltip: '随机生成',
                icon: const Icon(Icons.auto_fix_high, size: 18),
                onPressed: () => pwCtrl.text = _random16(),
              ),
            ),
          ),
        if (needsPw)
          Padding(
            padding: EdgeInsets.only(top: 6),
            child: Text('密码仅含字母数字,安装后可在卡片上查看并复制',
                style: TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
          ),
      ],
      onSubmit: () async {
        // 409 已安装或正在安装 → 提示原文(FormSheet 错误区)
        await ref.read(apiClientProvider).post('/sysstore/install', body: {
          'appId': app['id'],
          if (needsPw && pwCtrl.text.trim().isNotEmpty) 'password': pwCtrl.text.trim(),
        });
        ok = true;
      },
    );
    if (ok) {
      _toast('安装任务已创建,请在「任务」页查看进度');
      _load(silent: true);
    }
  }

  // ------------------------------------------------------------- 服务(admin)

  Future<void> _serviceSheet(Map<String, dynamic> app) async {
    final name = (app['name'] as String?) ?? '';
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheetCtx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text('$name 服务',
                  style:
                      const TextStyle(fontSize: 15, fontWeight: FontWeight.w600)),
            ),
            ListTile(
              leading: const Icon(Icons.play_arrow_outlined),
              title: const Text('启动'),
              onTap: () => Navigator.pop(sheetCtx, 'start'),
            ),
            ListTile(
              leading: const Icon(Icons.stop_outlined),
              title: const Text('停止'),
              onTap: () => Navigator.pop(sheetCtx, 'stop'),
            ),
            ListTile(
              leading: const Icon(Icons.refresh),
              title: const Text('重启'),
              onTap: () => Navigator.pop(sheetCtx, 'restart'),
            ),
            const SizedBox(height: 6),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    final api = ref.read(apiClientProvider);
    try {
      // 同步返回 serviceActive/Enabled,刷新列表呈现
      await api.post('/sysstore/service', body: {'appId': app['id'], 'action': action});
      _toast('服务已${action == 'start' ? '启动' : (action == 'stop' ? '停止' : '重启')}');
      _load(silent: true);
    } catch (e) {
      _toast(e.toString());
    }
  }

  // ------------------------------------------------------------- 卸载(admin)

  Future<void> _uninstallSheet(Map<String, dynamic> app) async {
    final name = (app['name'] as String?) ?? '';
    var purge = false;
    final confirmed = await showModalBottomSheet<bool>(
      context: context,
      builder: (sheetCtx) => StatefulBuilder(
        builder: (context, setSheetState) => SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: Text('卸载 $name?',
                      textAlign: TextAlign.center,
                      style: const TextStyle(
                          fontSize: 16, fontWeight: FontWeight.w600)),
                ),
                SwitchListTile(
                  value: purge,
                  onChanged: (v) => setSheetState(() => purge = v),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('同时清除数据目录', style: TextStyle(fontSize: 14)),
                  subtitle: const Text('同时删除 /var/lib 下的数据目录',
                      style: TextStyle(fontSize: 12)),
                ),
                const SizedBox(height: 12),
                Row(
                  children: [
                    Expanded(
                      child: OutlinedButton(
                        onPressed: () => Navigator.pop(sheetCtx, false),
                        style: OutlinedButton.styleFrom(
                          foregroundColor: context.panel.textMuted,
                          side: BorderSide(color: context.panel.cardBorder),
                          minimumSize: const Size.fromHeight(44),
                          shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(12)),
                        ),
                        child: const Text('取消'),
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: FilledButton(
                        onPressed: () => Navigator.pop(sheetCtx, true),
                        style: FilledButton.styleFrom(
                          backgroundColor: context.panel.error,
                          minimumSize: const Size.fromHeight(44),
                          shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(12)),
                        ),
                        child: const Text('卸载'),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
    if (confirmed != true || !mounted) return;
    try {
      await ref.read(apiClientProvider).post('/sysstore/uninstall', body: {
        'appId': app['id'],
        'purge': purge,
      });
      _toast('卸载任务已创建,请在「任务」页查看进度');
      _load(silent: true);
    } catch (e) {
      // 404 未安装等 → 提示原文
      _toast(e.toString());
    }
  }
}

class _MiniChip extends StatelessWidget {
  const _MiniChip(this.label);

  final String label;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: context.panel.primary.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label,
          style: TextStyle(
              fontSize: 11.5, height: 1.3, color: context.panel.primary)),
    );
  }
}

/// 本页专用状态 chip(标签由 installed 推导为中文,StatusChip 无法自定义文案)。
class _StatusChip extends StatelessWidget {
  const _StatusChip({required this.label, required this.color});

  final String label;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 5),
          Text(label,
              style: TextStyle(fontSize: 12, height: 1.3, color: color)),
        ],
      ),
    );
  }
}
