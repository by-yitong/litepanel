import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 防火墙:GET /firewall/status;admin 且 ufw 可启停;admin 且 mode!=none 可增删规则。
/// 普通用户全部只读(写入口隐藏)。
class FirewallPage extends ConsumerStatefulWidget {
  const FirewallPage({super.key});

  @override
  ConsumerState<FirewallPage> createState() => _FirewallPageState();
}

class FirewallRule {
  const FirewallRule({
    required this.index,
    required this.port,
    required this.proto,
    required this.action,
    required this.from,
    required this.comment,
    required this.spec,
  });

  factory FirewallRule.fromMap(Map<String, dynamic> d) {
    return FirewallRule(
      index: (d['index'] as num?)?.toInt() ?? 0,
      port: (d['port'] as num?)?.toInt() ?? 0,
      proto: d['proto'] as String? ?? '',
      action: d['action'] as String? ?? 'other',
      from: d['from'] as String? ?? '',
      comment: d['comment'] as String? ?? '',
      spec: d['spec'] as String? ?? '',
    );
  }

  final int index;
  final int port; // 0 = 无法归一为单一端口(如端口段)
  final String proto; // tcp | udp | ''
  final String action; // allow | deny | other
  final String from;
  final String comment;
  final String spec;
}

class _Status {
  _Status._(Map<String, dynamic> d)
      : mode = d['mode'] as String? ?? 'none',
        enabled = d['enabled'] as bool? ?? false,
        warning = d['warning'] as String?,
        rules = [
          for (final e in (d['rules'] as List? ?? const []))
            FirewallRule.fromMap((e as Map).cast<String, dynamic>()),
        ];

  final String mode; // ufw | iptables | none
  final bool enabled;
  final String? warning;
  final List<FirewallRule> rules;
}

class _FirewallPageState extends ConsumerState<FirewallPage> {
  _Status? _status;
  bool _loading = true;
  String? _error;
  bool _switching = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load({bool soft = false}) async {
    if (!soft || _status == null) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final d =
          await ref.read(apiClientProvider).get<Map<String, dynamic>>('/firewall/status');
      if (!mounted) return;
      setState(() {
        _status = _Status._(d);
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  void _snack(String msg, {bool error = false}) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg, style: TextStyle(color: error ? context.panel.error : null)),
      ));
  }

  /// 启用/停用(仅 ufw):POST /firewall/enable {enabled};错误提示原文,操作后刷新。
  Future<void> _toggle(bool value) async {
    setState(() => _switching = true);
    try {
      await ref.read(apiClientProvider).post<dynamic>('/firewall/enable', body: {'enabled': value});
      await _load(soft: true);
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    } finally {
      if (mounted) setState(() => _switching = false);
    }
  }

  /// 删除规则:DELETE /firewall/rules {action,port,proto}(与添加同构);400 原文提示。
  Future<void> _deleteRule(FirewallRule r) async {
    final label = r.port > 0 ? '${r.port}/${r.proto.isEmpty ? '-' : r.proto}' : r.spec;
    final ok = await ConfirmSheet.show(
      context,
      title: '删除规则「$label」?',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<dynamic>(
        '/firewall/rules',
        body: {'action': r.action, 'port': r.port, 'proto': r.proto},
      );
      if (!mounted) return;
      _snack('规则已删除');
      _load(soft: true);
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 添加规则:POST /firewall/rules {action,port,proto,comment}。
  Future<void> _addRule() async {
    final portCtrl = TextEditingController();
    final commentCtrl = TextEditingController();
    String action = 'allow';
    String proto = 'tcp';
    var ok = false;
    await FormSheet.show(
      context,
      title: '添加规则',
      submitLabel: '添加',
      children: [
        _SegmentedChoice(
          values: const ['allow', 'deny'],
          labels: const ['允许', '拒绝'],
          initial: 'allow',
          onChanged: (v) => action = v,
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: portCtrl,
          keyboardType: TextInputType.number,
          inputFormatters: [FilteringTextInputFormatter.digitsOnly],
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
          decoration: const InputDecoration(hintText: '端口(1-65535)'),
          validator: (v) {
            final p = int.tryParse(v?.trim() ?? '');
            return (p == null || p < 1 || p > 65535) ? '请输入 1-65535 之间的端口' : null;
          },
        ),
        const SizedBox(height: 12),
        _SegmentedChoice(
          values: const ['tcp', 'udp'],
          labels: const ['TCP', 'UDP'],
          initial: 'tcp',
          onChanged: (v) => proto = v,
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: commentCtrl,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(hintText: '备注(仅 ufw 模式生效)'),
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).post<dynamic>(
          '/firewall/rules',
          body: {
            'action': action,
            'port': int.parse(portCtrl.text.trim()),
            'proto': proto,
            if (commentCtrl.text.trim().isNotEmpty) 'comment': commentCtrl.text.trim(),
          },
        );
        ok = true;
      },
    );
    if (!ok || !mounted) return;
    _snack('规则已添加');
    _load(soft: true);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('防火墙')),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _status == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final s = _status;
    if (_error != null && s == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (s == null) return const SizedBox.shrink();

    final isAdmin = ref.watch(isAdminProvider);
    final canWrite = isAdmin && s.mode != 'none';

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        _statusCard(s, isAdmin),
        if (s.warning != null && s.warning!.isNotEmpty) ...[
          const SizedBox(height: 12),
          _warningBar(s.warning!),
        ],
        const SizedBox(height: 20),
        Row(
          children: [
            SectionTitle(icon: Icons.rule_outlined, title: '规则(${s.rules.length})'),
            const Spacer(),
            if (canWrite)
              OutlinedButton.icon(
                onPressed: _addRule,
                style: OutlinedButton.styleFrom(
                  minimumSize: const Size(0, 38),
                  padding: const EdgeInsets.symmetric(horizontal: 12),
                ),
                icon: const Icon(Icons.add, size: 18),
                label: const Text('添加规则', style: TextStyle(fontSize: 13)),
              ),
          ],
        ),
        const SizedBox(height: 12),
        if (s.mode == 'none')
          const Padding(
            padding: EdgeInsets.only(top: 40),
            child: EmptyState(text: '未检测到防火墙,安装 ufw 后即可管理'),
          )
        else if (s.rules.isEmpty)
          const EmptyState(text: '暂无规则')
        else
          for (final rule in s.rules) ...[
            _ruleCard(rule, canWrite),
            const SizedBox(height: 10),
          ],
      ],
    );
  }

  Widget _statusCard(_Status s, bool isAdmin) {
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const SectionTitle(icon: Icons.security_outlined, title: '状态'),
              const Spacer(),
              _modeChip(s.mode),
            ],
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Container(
                width: 8,
                height: 8,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: s.enabled ? context.panel.success : context.panel.stopped,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                s.enabled ? '防火墙已启用' : '防火墙未启用',
                style: TextStyle(fontSize: 13, color: context.panel.textPrimary),
              ),
            ],
          ),
          // 启停仅 ufw 支持(iptables 恒启用,none 未安装);admin only
          if (isAdmin && s.mode == 'ufw') ...[
            const Divider(height: 22),
            Row(
              children: [
                Expanded(child: Text('启用防火墙', style: Theme.of(context).textTheme.titleMedium)),
                Switch(
                  value: s.enabled,
                  onChanged: _switching ? null : _toggle,
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _modeChip(String mode) {
    final String label;
    final Color color;
    if (mode == 'ufw') {
      label = 'UFW';
      color = context.panel.primary;
    } else if (mode == 'iptables') {
      label = 'iptables';
      color = context.panel.stopped;
    } else {
      label = '未检测';
      color = context.panel.error;
    }
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label, style: monoStyle(fontSize: 11.5, color: color)),
    );
  }

  Widget _actionChip(String action) {
    final String label;
    final Color color;
    if (action == 'allow') {
      label = '允许';
      color = context.panel.success;
    } else if (action == 'deny') {
      label = '拒绝';
      color = context.panel.error;
    } else {
      label = '其他';
      color = context.panel.stopped;
    }
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label, style: TextStyle(fontSize: 12, height: 1.3, color: color)),
    );
  }

  Widget _ruleCard(FirewallRule r, bool canWrite) {
    // 删除接口要求 action allow/deny + port 1-65535 + proto tcp/udp,不满足则隐藏
    final deletable = canWrite &&
        r.port > 0 &&
        (r.action == 'allow' || r.action == 'deny') &&
        (r.proto == 'tcp' || r.proto == 'udp');
    final single = r.port > 0;
    return PanelCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                if (single)
                  Text(
                    '${r.port}/${r.proto.isEmpty ? '-' : r.proto}',
                    style: monoStyle(color: context.panel.textPrimary, fontSize: 14, weight: FontWeight.w600),
                  )
                else
                  Text(r.spec, style: monoStyle(fontSize: 12, color: context.panel.textMuted)),
                if (single) ...[
                  const SizedBox(height: 4),
                  Text('来源 ${r.from}',
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
                ],
                if (r.comment.isNotEmpty) ...[
                  const SizedBox(height: 2),
                  Text(r.comment,
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
                ],
              ],
            ),
          ),
          const SizedBox(width: 8),
          _actionChip(r.action),
          if (deletable)
            IconButton(
              tooltip: '删除规则',
              icon: Icon(Icons.delete_outline, size: 20, color: context.panel.textMuted),
              onPressed: () => _deleteRule(r),
            ),
        ],
      ),
    );
  }

  Widget _warningBar(String text) => WarnBar(text: text);
}

/// 二选一分段(闭包回写选中值,供 FormSheet onSubmit 读取)。
class _SegmentedChoice extends StatefulWidget {
  const _SegmentedChoice({
    required this.values,
    required this.labels,
    required this.initial,
    required this.onChanged,
  });

  final List<String> values;
  final List<String> labels;
  final String initial;
  final ValueChanged<String> onChanged;

  @override
  State<_SegmentedChoice> createState() => _SegmentedChoiceState();
}

class _SegmentedChoiceState extends State<_SegmentedChoice> {
  late String _value = widget.initial;

  @override
  Widget build(BuildContext context) {
    return SegmentedButton<String>(
      segments: [
        for (var i = 0; i < widget.values.length; i++)
          ButtonSegment(value: widget.values[i], label: Text(widget.labels[i])),
      ],
      selected: {_value},
      onSelectionChanged: (s) {
        setState(() => _value = s.first);
        widget.onChanged(s.first);
      },
    );
  }
}
