import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'runtime_install_page.dart';

const Map<String, String> kRuntimeLabels = <String, String>{
  'node': 'Node.js',
  'python': 'Python',
  'java': 'Java',
  'go': 'Go',
  'php': 'PHP',
};

/// 运行环境页:已装列表 + (admin)安装/设默认/取消配置/卸载/依赖命令。
class RuntimesPage extends ConsumerStatefulWidget {
  const RuntimesPage({super.key});

  @override
  ConsumerState<RuntimesPage> createState() => _RuntimesPageState();
}

class _RuntimesPageState extends ConsumerState<RuntimesPage> {
  List<Map<String, dynamic>>? _runtimes;
  bool _loading = true;
  String? _error;
  Timer? _pollTimer;

  bool get _isAdmin => ref.read(isAdminProvider);

  @override
  void initState() {
    super.initState();
    _load();
    // installing/uninstalling 期间 5s 轮询
    _pollTimer = Timer.periodic(const Duration(seconds: 5), (_) {
      if (_needsPoll) _load(silent: true);
    });
  }

  @override
  void dispose() {
    _pollTimer?.cancel();
    super.dispose();
  }

  bool get _needsPoll => (_runtimes ?? const <Map<String, dynamic>>[])
      .any((r) => r['status'] == 'installing' || r['status'] == 'uninstalling');

  Future<void> _load({bool silent = false}) async {
    if (!silent) setState(() => _loading = _runtimes == null);
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/runtimes');
      if (!mounted) return;
      setState(() {
        _runtimes = list.cast<Map<String, dynamic>>();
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
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(
        title: const Text('运行环境'),
        actions: [
          if (isAdmin)
            IconButton(
              tooltip: '安装运行环境',
              icon: const Icon(Icons.add),
              onPressed: _openInstall,
            ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Future<void> _openInstall() async {
    final installed =
        await pushRoot<bool>(context, (_) => const RuntimeInstallPage());
    if (installed == true) {
      _toast('安装任务已创建,请在「任务」页查看进度');
      _load(silent: true);
    }
  }

  Widget _buildBody() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    final runtimes = _runtimes ?? const <Map<String, dynamic>>[];
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          if (runtimes.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 60),
              child: EmptyState(text: '暂无运行环境'),
            )
          else
            for (final r in runtimes)
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: _runtimeCard(r),
              ),
        ],
      ),
    );
  }

  Widget _runtimeCard(Map<String, dynamic> r) {
    final name = (r['name'] as String?) ?? '';
    final version = (r['version'] as String?) ?? '';
    final status = (r['status'] as String?) ?? 'unknown';
    final isDefault = r['isDefault'] == true;
    final installPath = (r['installPath'] as String?) ?? '';
    final message = ((r['message'] as String?) ?? '').trim();
    return PanelCard(
      onTap: _isAdmin ? () => _runtimeActions(r) : null,
      padding: const EdgeInsets.all(14),
      child: Row(
        children: [
          Container(
            width: 40,
            height: 40,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: context.panel.inputFill,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: context.panel.cardBorder),
            ),
            child: Text(
              name.isNotEmpty ? name[0].toUpperCase() : '?',
              style: monoStyle(
                  fontSize: 16, weight: FontWeight.w600, color: context.panel.primary),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Flexible(
                      child: Text('$name $version',
                          style: const TextStyle(
                              fontSize: 15, fontWeight: FontWeight.w600),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis),
                    ),
                    if (isDefault) ...[
                      const SizedBox(width: 6),
                      Icon(Icons.star_rounded,
                          size: 16, color: context.panel.primary),
                      Text('默认',
                          style:
                              TextStyle(fontSize: 11.5, color: context.panel.primary)),
                    ],
                    const SizedBox(width: 8),
                    StatusChip(status: status),
                  ],
                ),
                if (installPath.isNotEmpty) ...[
                  const SizedBox(height: 3),
                  Text(installPath,
                      style: monoStyle(fontSize: 10.5, color: context.panel.textMuted),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis),
                ],
                if (status == 'error' && message.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text(message,
                      style: TextStyle(fontSize: 11.5, color: context.panel.error)),
                ],
              ],
            ),
          ),
          if (_isAdmin)
            Icon(Icons.chevron_right, size: 18, color: context.panel.textMuted),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 操作(admin)

  Future<void> _runtimeActions(Map<String, dynamic> r) async {
    final id = (r['id'] as num).toInt();
    final name = (r['name'] as String?) ?? '';
    final version = (r['version'] as String?) ?? '';
    final status = (r['status'] as String?) ?? '';
    final isDefault = r['isDefault'] == true;
    final title = '$name $version';

    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheetCtx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(title,
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600)),
            ),
            if (status == 'ready' && !isDefault)
              ListTile(
                leading: const Icon(Icons.star_outline),
                title: const Text('设为默认版本'),
                onTap: () => Navigator.pop(sheetCtx, 'default'),
              ),
            if (isDefault)
              ListTile(
                leading: const Icon(Icons.link_off_outlined),
                title: const Text('取消配置到命令行'),
                subtitle: const Text('移除命令行软链,不影响已装目录', style: TextStyle(fontSize: 12)),
                onTap: () => Navigator.pop(sheetCtx, 'unlink'),
              ),
            if (status == 'ready')
              ListTile(
                leading: const Icon(Icons.build_outlined),
                title: const Text('执行依赖命令'),
                onTap: () => Navigator.pop(sheetCtx, 'deps'),
              ),
            ListTile(
              leading: Icon(Icons.delete_outline, color: context.panel.error),
              title: Text('卸载', style: TextStyle(color: context.panel.error)),
              onTap: () => Navigator.pop(sheetCtx, 'uninstall'),
            ),
            const SizedBox(height: 6),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    final api = ref.read(apiClientProvider);
    switch (action) {
      case 'default':
        try {
          await api.post('/runtimes/$id/default');
          _toast('已设为默认版本');
          _load(silent: true);
        } catch (e) {
          _toast(e.toString());
        }
      case 'unlink':
        try {
          await api.post('/runtimes/$id/unlink');
          _toast('已取消配置到命令行');
          _load(silent: true);
        } catch (e) {
          _toast(e.toString());
        }
      case 'deps':
        _depsSheet(r);
      case 'uninstall':
        final ok = await ConfirmSheet.show(
          context,
          title: '卸载运行环境 $title?被应用引用或存在 PHP 站点时将无法卸载',
          danger: true,
          confirmLabel: '卸载',
        );
        if (!ok || !mounted) return;
        try {
          await api.delete('/runtimes/$id');
          _toast('卸载任务已创建,请在「任务」页查看进度');
        } catch (e) {
          // 400 被引用 / 存在 PHP 站点占用,提示原文
          _toast(e.toString());
        }
        _load(silent: true);
    }
  }

  Future<void> _depsSheet(Map<String, dynamic> r) async {
    final id = (r['id'] as num).toInt();
    final name = (r['name'] as String?) ?? '';
    final supportsArgs = name == 'node' || name == 'python' || name == 'go';
    String mode = supportsArgs ? 'args' : 'command';
    final workdirCtrl = TextEditingController();
    final argsCtrl = TextEditingController();
    final cmdCtrl = TextEditingController();

    var ok = false;
    await FormSheet.show(
      context,
      title: '执行依赖命令 · ${kRuntimeLabels[name] ?? name}',
      submitLabel: '执行',
      children: [
        TextFormField(
          controller: workdirCtrl,
          decoration: const InputDecoration(
              labelText: '工作目录 *', hintText: '如 /srv/api'),
          validator: (v) =>
              (v == null || v.trim().isEmpty) ? '必须指定工作目录' : null,
        ),
        if (supportsArgs)
          StatefulBuilder(
            builder: (context, setSheetState) => RadioGroup<String>(
              groupValue: mode,
              onChanged: (v) {
                if (v != null) setSheetState(() => mode = v);
              },
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  RadioListTile<String>(
                    value: 'args',
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    title: const Text('包管理器参数(node→npm / python→pip3 / go→go)',
                        style: TextStyle(fontSize: 13.5)),
                  ),
                  if (mode == 'args')
                    TextFormField(
                      controller: argsCtrl,
                      decoration: const InputDecoration(
                        labelText: '参数(空格分隔)',
                        hintText: '如 install --production',
                      ),
                    ),
                  RadioListTile<String>(
                    value: 'command',
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    title: const Text('shell 命令(/bin/bash -lc)',
                        style: TextStyle(fontSize: 13.5)),
                  ),
                  if (mode == 'command')
                    TextFormField(
                      controller: cmdCtrl,
                      decoration: const InputDecoration(
                        labelText: '命令',
                        hintText: '如 npm ci && npm run build',
                      ),
                    ),
                ],
              ),
            ),
          )
        else ...[
          TextFormField(
            controller: cmdCtrl,
            decoration: const InputDecoration(
              labelText: '命令(/bin/bash -lc 执行)',
              hintText: '如 php -m',
            ),
          ),
          const SizedBox(height: 6),
          Text('Java/PHP 无默认包管理器,仅支持 command 模式',
              style: TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
        ],
      ],
      onSubmit: () async {
        final body = <String, dynamic>{'workdir': workdirCtrl.text.trim()};
        if (supportsArgs && mode == 'args') {
          final args = argsCtrl.text
              .trim()
              .split(RegExp(r'\s+'))
              .where((s) => s.isNotEmpty)
              .toList();
          if (args.isEmpty) throw ApiError(400, '请输入包管理器参数');
          body['args'] = args;
        } else {
          final cmd = cmdCtrl.text.trim();
          if (cmd.isEmpty) throw ApiError(400, '请输入命令');
          body['command'] = cmd;
        }
        await ref.read(apiClientProvider).post('/runtimes/$id/dependencies', body: body);
        ok = true;
      },
    );
    if (ok) {
      _toast('依赖命令任务已创建,请在「任务」页查看进度');
    }
  }
}
