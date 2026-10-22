import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import 'cron_models.dart';

/// 新建/编辑计划任务(全屏页,两模式同构)。
/// POST /crons 或 PUT /crons/:id(全量字段);「校验」→ POST /crons/validate。
class CronFormPage extends ConsumerStatefulWidget {
  const CronFormPage({super.key, this.job});

  final CronJob? job; // null = 新建

  @override
  ConsumerState<CronFormPage> createState() => _CronFormPageState();
}

class _CronFormPageState extends ConsumerState<CronFormPage> {
  final _formKey = GlobalKey<FormState>();
  late final TextEditingController _name;
  late final TextEditingController _spec;
  late final TextEditingController _command;
  late String _type; // shell | url
  late bool _enabled;
  bool _busy = false;
  bool _validating = false;
  String? _error;
  // 校验预览:null = 未校验;true = 合法(展示 nextRuns);false = 红条(_specError)
  bool? _specValid;
  List<String> _nextRuns = const [];
  String? _specError;

  bool get _editing => widget.job != null;

  @override
  void initState() {
    super.initState();
    final job = widget.job;
    _name = TextEditingController(text: job?.name ?? '');
    _spec = TextEditingController(text: job?.spec ?? '');
    _command = TextEditingController(text: job?.command ?? '');
    _type = job?.type ?? 'shell';
    _enabled = job?.enabled ?? true;
  }

  @override
  void dispose() {
    _name.dispose();
    _spec.dispose();
    _command.dispose();
    super.dispose();
  }

  Future<void> _validateSpec() async {
    final spec = _spec.text.trim();
    if (spec.isEmpty) {
      setState(() {
        _specValid = false;
        _nextRuns = const [];
        _specError = '请先输入 cron 表达式';
      });
      return;
    }
    setState(() => _validating = true);
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/crons/validate', body: {'spec': spec});
      if (!mounted) return;
      final valid = res['valid'] == true;
      setState(() {
        _validating = false;
        _specValid = valid;
        _nextRuns = valid
            ? [for (final t in (res['nextRuns'] as List? ?? const [])) t as String]
            : const [];
        _specError = valid ? null : ((res['error'] as String?) ?? '表达式不合法');
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _validating = false;
        _specValid = false;
        _nextRuns = const [];
        _specError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  Future<void> _submit() async {
    if (!(_formKey.currentState?.validate() ?? false)) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    final body = <String, dynamic>{
      'name': _name.text.trim(),
      'spec': _spec.text.trim(),
      'type': _type,
      'command': _command.text.trim(),
      'enabled': _enabled,
    };
    try {
      final api = ref.read(apiClientProvider);
      if (_editing) {
        await api.put('/crons/${widget.job!.id}', body: body);
      } else {
        await api.post('/crons', body: body);
      }
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = e is ApiError ? e.message : e.toString(); // 400 校验失败原文
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text(_editing ? '编辑任务' : '新建任务')),
      body: Form(
        key: _formKey,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
          children: [
            TextFormField(
              controller: _name,
              style: const TextStyle(fontSize: 14),
              decoration: const InputDecoration(hintText: '任务名称'),
              validator: (v) => (v == null || v.trim().isEmpty) ? '请输入任务名称' : null,
            ),
            const SizedBox(height: 12),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(
                  child: TextFormField(
                    controller: _spec,
                    style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                    decoration: const InputDecoration(hintText: 'cron 表达式(分 时 日 月 周)'),
                    validator: (v) => (v == null || v.trim().isEmpty) ? '请输入 cron 表达式' : null,
                  ),
                ),
                const SizedBox(width: 8),
                Padding(
                  padding: const EdgeInsets.only(top: 4),
                  child: OutlinedButton(
                    onPressed: _validating ? null : _validateSpec,
                    style: OutlinedButton.styleFrom(
                      minimumSize: const Size(72, 44),
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                    ),
                    child: _validating
                        ? const SizedBox(
                            width: 18,
                            height: 18,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Text('校验', style: TextStyle(fontSize: 13)),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            _specPreview(),
            const SizedBox(height: 16),
            SegmentedButton<String>(
              segments: const [
                ButtonSegment(
                  value: 'shell',
                  icon: Icon(Icons.terminal, size: 18),
                  label: Text('Shell 脚本'),
                ),
                ButtonSegment(
                  value: 'url',
                  icon: Icon(Icons.link, size: 18),
                  label: Text('URL'),
                ),
              ],
              selected: {_type},
              onSelectionChanged: (s) => setState(() => _type = s.first),
            ),
            const SizedBox(height: 12),
            TextFormField(
              controller: _command,
              style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
              maxLines: _type == 'shell' ? 5 : 1,
              keyboardType: _type == 'url' ? TextInputType.url : TextInputType.multiline,
              decoration: InputDecoration(
                hintText: _type == 'shell' ? '脚本内容,每行一条命令' : 'GET 请求地址',
              ),
              validator: (v) => (v == null || v.trim().isEmpty)
                  ? (_type == 'shell' ? '请输入脚本内容' : '请输入请求地址')
                  : null,
            ),
            const SizedBox(height: 12),
            Row(
              children: [
                Expanded(child: Text('启用任务', style: Theme.of(context).textTheme.titleMedium)),
                Switch(value: _enabled, onChanged: (v) => setState(() => _enabled = v)),
              ],
            ),
            if (_error != null) ...[
              const SizedBox(height: 8),
              Text(_error!, style: TextStyle(fontSize: 13, color: context.panel.error)),
            ],
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _busy ? null : _submit,
              child: _busy
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                    )
                  : Text(_editing ? '保存' : '创建'),
            ),
          ],
        ),
      ),
    );
  }

  /// 校验结果:绿条(合法 + 接下来 3 次触发时间)/ 红条(error 原文)。
  Widget _specPreview() {
    final valid = _specValid;
    if (valid == null) {
      return Text(
        '点「校验」预览接下来 3 次触发时间',
        style: TextStyle(fontSize: 12, color: context.panel.textMuted),
      );
    }
    final color = valid ? context.panel.success : context.panel.error;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: color.withValues(alpha: 0.35)),
      ),
      child: valid
          ? Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('表达式合法,接下来 3 次触发:', style: TextStyle(fontSize: 12, color: color)),
                const SizedBox(height: 4),
                if (_nextRuns.isEmpty)
                  Text('校验通过,但预测范围内没有可达的触发时间',
                      style: TextStyle(fontSize: 12.5, color: color))
                else ...[
                  for (var i = 0; i < _nextRuns.length.clamp(0, 3); i++)
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 2),
                      child: Text(
                        '#${i + 1}  ${formatTime(_nextRuns[i])}',
                        style: monoStyle(fontSize: 12.5, color: color),
                      ),
                    ),
                ],
              ],
            )
          : Text(_specError ?? '表达式不合法', style: TextStyle(fontSize: 12.5, color: color)),
    );
  }
}
