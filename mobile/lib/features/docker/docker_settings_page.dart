import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'docker_images_page.dart';
import 'docker_networks_page.dart';
import 'docker_registries_page.dart';
import 'docker_volumes_page.dart';

/// Docker 设置(全屏):信息区(仪表盘卡片,两列小卡)+ 管理入口
/// (镜像/网络/存储卷/仓库);未安装时整页空态提示。下拉刷新。
class DockerSettingsPage extends ConsumerStatefulWidget {
  const DockerSettingsPage({super.key});

  @override
  ConsumerState<DockerSettingsPage> createState() => _DockerSettingsPageState();
}

class _DockerSettingsPageState extends ConsumerState<DockerSettingsPage> {
  Map<String, dynamic>? _info;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  Future<void> _fetch({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/docker/info');
      if (!mounted) return;
      setState(() {
        _info = d;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _info != null) return; // 静默失败保留旧数据
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Docker 设置')),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _info == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final Widget content;
    if (_error != null && _info == null) {
      content = Padding(
        padding: const EdgeInsets.only(top: 120),
        child: ErrorRetry(message: _error!, onRetry: () => _fetch()),
      );
    } else if (_info?['installed'] != true) {
      content = Padding(
        padding: const EdgeInsets.only(top: 140),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const EmptyState(text: '未检测到 Docker'),
            const SizedBox(height: 4),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 32),
              child: Text(
                '服务器上未安装 Docker 或面板无法访问 docker 命令',
                textAlign: TextAlign.center,
                style:
                    TextStyle(fontSize: 12.5, color: context.panel.textMuted),
              ),
            ),
          ],
        ),
      );
    } else {
      content = Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _infoSection(_info!),
          const SizedBox(height: 16),
          _entriesCard(),
        ],
      );
    }

    return RefreshIndicator(
      onRefresh: () => _fetch(silent: _info != null),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [content],
      ),
    );
  }

  /// 信息区:PanelSection 内两列小卡网格(版本/驱动/根目录/计数等)。
  Widget _infoSection(Map<String, dynamic> d) {
    String s(String k) => (d[k] ?? '').toString();
    int n(String k) => (d[k] as num?)?.toInt() ?? 0;
    final mirrors = ((d['mirrors'] as List?) ?? const [])
        .whereType<String>()
        .toList();

    return PanelSection(
      icon: Icons.info_outline,
      title: 'Docker 信息',
      child: Column(
        children: [
          _fieldRow(_field('版本', s('version')),
              _field('Compose 版本', s('composeVersion'))),
          const SizedBox(height: 8),
          _fieldRow(_field('存储驱动', s('driver')),
              _field('Cgroup 驱动', s('cgroupDriver'))),
          const SizedBox(height: 8),
          _fieldRow(
            _field('镜像数量', '${n('imagesCount')}'),
            _field(
              '容器',
              '运行 ${n('containersRunning')} · 暂停 ${n('containersPaused')} · 停止 ${n('containersStopped')}',
            ),
          ),
          const SizedBox(height: 8),
          _fieldRow(
            _field('根目录', s('rootDir'), mono: true),
            _field('镜像加速器', mirrors.isEmpty ? '--' : mirrors.join(', ')),
          ),
        ],
      ),
    );
  }

  Widget _fieldRow(Widget left, Widget right) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(child: left),
        const SizedBox(width: 8),
        Expanded(child: right),
      ],
    );
  }

  /// 两列网格中的单个字段格:label muted + value(过长 ellipsis)。
  Widget _field(String label, String value, {bool mono = false}) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: context.panel.inputFill,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: context.panel.cardBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label,
              style: TextStyle(fontSize: 12, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 4),
          Text(
            value.isEmpty ? '--' : value,
            style: mono
                ? monoStyle(color: context.panel.textPrimary, fontSize: 12)
                : TextStyle(
                    fontSize: 13, color: context.panel.textPrimary),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }

  /// 管理入口卡:4 个 IconTile 纵列,各自 pushRoot 全屏管理页。
  Widget _entriesCard() {
    final color = context.panel.primary;
    Widget tile(IconData icon, String label, WidgetBuilder builder) {
      return IconTile(
        icon: icon,
        label: label,
        color: color,
        onTap: () => pushRoot<void>(context, builder),
      );
    }

    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionTitle(icon: Icons.widgets_outlined, title: '管理'),
          const SizedBox(height: 18),
          tile(Icons.layers_outlined, '镜像管理', (_) => const DockerImagesPage()),
          const SizedBox(height: 18),
          tile(Icons.lan_outlined, '网络管理', (_) => const DockerNetworksPage()),
          const SizedBox(height: 18),
          tile(Icons.storage_outlined, '存储卷管理',
              (_) => const DockerVolumesPage()),
          const SizedBox(height: 18),
          tile(Icons.cloud_outlined, '仓库管理',
              (_) => const DockerRegistriesPage()),
        ],
      ),
    );
  }
}
