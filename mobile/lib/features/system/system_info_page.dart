import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 系统信息(admin-only):GET /system/info,仪表盘卡片 + 键值排版。
/// 普通用户访问 403,错误信息经 ApiError.message 直出。
class SystemInfoPage extends ConsumerStatefulWidget {
  const SystemInfoPage({super.key});

  @override
  ConsumerState<SystemInfoPage> createState() => _SystemInfoPageState();
}

class _SystemInfoPageState extends ConsumerState<SystemInfoPage> {
  Map<String, dynamic>? _info;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final info =
          await ref.read(apiClientProvider).get<Map<String, dynamic>>('/system/info');
      if (!mounted) return;
      setState(() {
        _info = info;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e is ApiError ? e.message : e.toString();
        _loading = false;
      });
    }
  }

  String _s(Object? v) => (v == null || v.toString().trim().isEmpty) ? '--' : v.toString();

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('系统信息')),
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
    final info = _info;
    if (info == null) return const SizedBox.shrink();

    final docker = (info['docker'] as Map?)?.cast<String, dynamic>() ?? const <String, dynamic>{};
    final dockerInstalled = docker['installed'] == true;
    final composeSupported = docker['compose'] == true;

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      children: [
        PanelSection(
          icon: Icons.computer_outlined,
          title: '系统',
          child: Column(
            children: [
              _infoRow('主机名', _s(info['hostname'])),
              _infoRow('操作系统', _platformLabel(info)),
              _infoRow('内核', _s(info['kernel']), mono: true),
              _infoRow('架构', _s(info['arch'])),
            ],
          ),
        ),
        const SizedBox(height: 12),
        PanelSection(
          icon: Icons.dns_outlined,
          title: '面板',
          child: Column(
            children: [
              _infoRow('面板版本', _s(info['panelVersion']), mono: true),
              _infoRow('数据目录', _s(info['dataDir']), mono: true),
            ],
          ),
        ),
        const SizedBox(height: 12),
        PanelSection(
          icon: Icons.directions_boat_outlined,
          title: 'Docker',
          child: Column(
            children: [
              _badgeRow(
                '安装状态',
                dockerInstalled ? '已安装' : '未安装',
                dockerInstalled ? context.panel.success : context.panel.stopped,
              ),
              _infoRow('版本', _s(docker['version']), mono: true),
              _infoRow('Compose', composeSupported ? '支持' : '不支持'),
            ],
          ),
        ),
      ],
    );
  }

  /// platform + platformVersion 合并(如 `fedora 44`),双空回退 '--'。
  String _platformLabel(Map<String, dynamic> info) {
    final p = (info['platform'] ?? '').toString().trim();
    final v = (info['platformVersion'] ?? '').toString().trim();
    final combined = '$p $v'.trim();
    return combined.isEmpty ? '--' : combined;
  }

  Widget _infoRow(String label, String value, {bool mono = false}) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 76,
            child: Text(label,
                style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
          ),
          Expanded(
            child: Text(
              value,
              textAlign: TextAlign.right,
              style: mono
                  ? monoStyle(color: context.panel.textPrimary, fontSize: 12.5)
                  : TextStyle(fontSize: 13, color: context.panel.textPrimary),
            ),
          ),
        ],
      ),
    );
  }

  /// label 左 + 右侧状态徽标(小面积状态色)。
  Widget _badgeRow(String label, String text, Color color) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        children: [
          SizedBox(
            width: 76,
            child: Text(label,
                style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
          ),
          Expanded(
            child: Align(
              alignment: Alignment.centerRight,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                decoration: BoxDecoration(
                  color: color.withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Text(text,
                    style: TextStyle(fontSize: 12, height: 1.3, color: color)),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
