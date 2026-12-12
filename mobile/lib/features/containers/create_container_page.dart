import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import '../docker/docker_overview_models.dart';
import '../tasks/task_detail_page.dart';

/// 端口映射行(宿主机端口 / 容器端口 / 协议)。
class _PortRow {
  _PortRow()
      : host = TextEditingController(),
        container = TextEditingController();

  final TextEditingController host;
  final TextEditingController container;
  String protocol = 'tcp';

  void dispose() {
    host.dispose();
    container.dispose();
  }
}

/// 卷挂载行(宿主机路径 / 容器内路径)。
class _VolumeRow {
  _VolumeRow()
      : host = TextEditingController(),
        container = TextEditingController();

  final TextEditingController host;
  final TextEditingController container;

  void dispose() {
    host.dispose();
    container.dispose();
  }
}

/// 环境变量行(KEY / VALUE)。
class _EnvRow {
  _EnvRow()
      : name = TextEditingController(),
        value = TextEditingController();

  final TextEditingController name;
  final TextEditingController value;

  void dispose() {
    name.dispose();
    value.dispose();
  }
}

/// 创建容器(全屏表单,pushRoot 进入):POST /apps mode=docker,
/// 后端以异步任务拉取镜像并建容器;成功后 SnackBar 提供入口直达任务详情。
class CreateContainerPage extends ConsumerStatefulWidget {
  const CreateContainerPage({super.key});

  @override
  ConsumerState<CreateContainerPage> createState() =>
      _CreateContainerPageState();
}

class _CreateContainerPageState extends ConsumerState<CreateContainerPage> {
  final _formKey = GlobalKey<FormState>();
  final _nameCtrl = TextEditingController();
  final _descCtrl = TextEditingController();
  final _imageCtrl = TextEditingController();

  final List<_PortRow> _ports = [];
  final List<_VolumeRow> _volumes = [];
  final List<_EnvRow> _envs = [];

  bool _autoStart = false;
  bool _submitting = false;
  String? _error;

  @override
  void dispose() {
    _nameCtrl.dispose();
    _descCtrl.dispose();
    _imageCtrl.dispose();
    for (final r in _ports) {
      r.dispose();
    }
    for (final r in _volumes) {
      r.dispose();
    }
    for (final r in _envs) {
      r.dispose();
    }
    super.dispose();
  }

  // ------------------------------------------------------------- 校验

  static int? _parsePort(String s) {
    final n = int.tryParse(s.trim());
    return (n != null && n >= 1 && n <= 65535) ? n : null;
  }

  /// 端口字段:整行空白跳过;已填行内本栏为空或非 1-65535 整数 → 就地提示。
  String? _portValidator(String? v, TextEditingController other) {
    final s = (v ?? '').trim();
    if (s.isEmpty && other.text.trim().isEmpty) return null;
    if (s.isEmpty) return '不能为空';
    return _parsePort(s) == null ? '需 1-65535' : null;
  }

  /// 成对字段(卷挂载 / 环境变量):整行空白跳过;仅一侧填写 → 就地提示。
  String? _pairValidator(String? v, TextEditingController other) {
    final s = (v ?? '').trim();
    if (s.isEmpty && other.text.trim().isEmpty) return null;
    if (s.isEmpty) return '需成对填写';
    return null;
  }

  // ------------------------------------------------------------- 提交

  Future<void> _submit() async {
    if (!(_formKey.currentState?.validate() ?? false)) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    final payload = buildCreateContainerPayload(
      name: _nameCtrl.text,
      description: _descCtrl.text,
      image: _imageCtrl.text,
      autoStart: _autoStart,
      ports: [
        for (final r in _ports)
          (host: r.host.text, container: r.container.text, protocol: r.protocol),
      ],
      volumes: [
        for (final r in _volumes)
          (host: r.host.text, container: r.container.text),
      ],
      env: [
        for (final r in _envs) (name: r.name.text, value: r.value.text),
      ],
    );
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/apps', body: payload);
      if (!mounted) return;
      final taskId = (res['taskId'] as num?)?.toInt();
      // 本页经 pushRoot 压在根导航器上;先取根导航器再 pop,
      // SnackBarAction 里用它压任务详情(等效 pushRoot,context 已随本页卸载)。
      final rootNav = Navigator.of(context, rootNavigator: true);
      final messenger = ScaffoldMessenger.of(context);
      Navigator.of(context).pop();
      messenger
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(
          content: const Text('创建任务已提交,正在拉取镜像'),
          action: SnackBarAction(
            label: '查看任务',
            onPressed: () {
              if (taskId == null) return;
              rootNav.push<void>(
                MaterialPageRoute<void>(
                  builder: (_) => TaskDetailPage(taskId: taskId),
                ),
              );
            },
          ),
        ));
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  // ------------------------------------------------------------- UI

  /// 行编辑器内字段的窄栏装饰(错误提示缩小字号以免撑爆)。
  InputDecoration _rowDecoration(String hint) {
    return InputDecoration(
      hintText: hint,
      isDense: true,
      errorStyle: const TextStyle(fontSize: 10.5),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('创建容器')),
      body: Form(
        key: _formKey,
        autovalidateMode: AutovalidateMode.disabled,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
          children: [
            _basicSection(),
            const SizedBox(height: 12),
            _portsSection(),
            const SizedBox(height: 12),
            _volumesSection(),
            const SizedBox(height: 12),
            _envSection(),
            const SizedBox(height: 12),
            _optionsSection(),
            if (_error != null) ...[
              const SizedBox(height: 12),
              Text(_error!,
                  style: TextStyle(fontSize: 13, color: context.panel.error)),
            ],
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _submitting ? null : _submit,
              child: _submitting
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(
                          strokeWidth: 2, color: Colors.white))
                  : const Text('创建'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _basicSection() {
    return PanelSection(
      icon: Icons.info_outline,
      title: '基本信息',
      child: Column(
        children: [
          TextFormField(
            controller: _nameCtrl,
            decoration: const InputDecoration(hintText: '名称 * 如 my-nginx'),
            validator: (v) => (v ?? '').trim().isEmpty ? '请输入名称' : null,
          ),
          const SizedBox(height: 10),
          TextFormField(
            controller: _descCtrl,
            decoration: const InputDecoration(hintText: '描述(可选)'),
          ),
          const SizedBox(height: 10),
          TextFormField(
            controller: _imageCtrl,
            style: monoStyle(color: context.panel.textPrimary),
            decoration: const InputDecoration(hintText: '镜像 * 如 nginx:1.27'),
            validator: (v) => (v ?? '').trim().isEmpty ? '请输入镜像' : null,
          ),
        ],
      ),
    );
  }

  Widget _addButton(String label, VoidCallback onPressed) {
    return Align(
      alignment: Alignment.centerLeft,
      child: TextButton.icon(
        onPressed: onPressed,
        icon: const Icon(Icons.add, size: 18),
        label: Text(label, style: const TextStyle(fontSize: 13.5)),
      ),
    );
  }

  Widget _removeIcon(VoidCallback onPressed) {
    return IconButton(
      tooltip: '删除本行',
      visualDensity: VisualDensity.compact,
      icon: Icon(Icons.remove_circle_outline,
          size: 20, color: context.panel.textMuted),
      onPressed: onPressed,
    );
  }

  Widget _portsSection() {
    return PanelSection(
      icon: Icons.lan_outlined,
      title: '端口映射',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          for (var i = 0; i < _ports.length; i++)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Row(
                children: [
                  Expanded(
                    child: TextFormField(
                      controller: _ports[i].host,
                      keyboardType: TextInputType.number,
                      decoration: _rowDecoration('宿主机端口'),
                      validator: (v) => _portValidator(v, _ports[i].container),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextFormField(
                      controller: _ports[i].container,
                      keyboardType: TextInputType.number,
                      decoration: _rowDecoration('容器端口'),
                      validator: (v) => _portValidator(v, _ports[i].host),
                    ),
                  ),
                  const SizedBox(width: 8),
                  SizedBox(
                    width: 92,
                    child: DropdownButtonFormField<String>(
                      initialValue: _ports[i].protocol,
                      decoration:
                          _rowDecoration('tcp').copyWith(hintText: null),
                      items: const [
                        DropdownMenuItem(value: 'tcp', child: Text('tcp')),
                        DropdownMenuItem(value: 'udp', child: Text('udp')),
                      ],
                      onChanged: (v) =>
                          setState(() => _ports[i].protocol = v ?? 'tcp'),
                    ),
                  ),
                  _removeIcon(() => setState(() {
                        _ports[i].dispose();
                        _ports.removeAt(i);
                      })),
                ],
              ),
            ),
          _addButton('添加端口', () => setState(() => _ports.add(_PortRow()))),
        ],
      ),
    );
  }

  Widget _volumesSection() {
    return PanelSection(
      icon: Icons.folder_outlined,
      title: '卷挂载',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          for (var i = 0; i < _volumes.length; i++)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Row(
                children: [
                  Expanded(
                    child: TextFormField(
                      controller: _volumes[i].host,
                      style: monoStyle(color: context.panel.textPrimary),
                      decoration: _rowDecoration('宿主机路径,如 /opt/data'),
                      validator: (v) => _pairValidator(v, _volumes[i].container),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextFormField(
                      controller: _volumes[i].container,
                      style: monoStyle(color: context.panel.textPrimary),
                      decoration: _rowDecoration('容器内路径,如 /data'),
                      validator: (v) => _pairValidator(v, _volumes[i].host),
                    ),
                  ),
                  _removeIcon(() => setState(() {
                        _volumes[i].dispose();
                        _volumes.removeAt(i);
                      })),
                ],
              ),
            ),
          _addButton(
              '添加挂载', () => setState(() => _volumes.add(_VolumeRow()))),
        ],
      ),
    );
  }

  Widget _envSection() {
    return PanelSection(
      icon: Icons.tune,
      title: '环境变量',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          for (var i = 0; i < _envs.length; i++)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Row(
                children: [
                  Expanded(
                    child: TextFormField(
                      controller: _envs[i].name,
                      style: monoStyle(color: context.panel.textPrimary),
                      decoration: _rowDecoration('KEY'),
                      validator: (v) => _pairValidator(v, _envs[i].value),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextFormField(
                      controller: _envs[i].value,
                      style: monoStyle(color: context.panel.textPrimary),
                      decoration: _rowDecoration('VALUE'),
                      validator: (v) => _pairValidator(v, _envs[i].name),
                    ),
                  ),
                  _removeIcon(() => setState(() {
                        _envs[i].dispose();
                        _envs.removeAt(i);
                      })),
                ],
              ),
            ),
          _addButton('添加变量', () => setState(() => _envs.add(_EnvRow()))),
        ],
      ),
    );
  }

  Widget _optionsSection() {
    return PanelSection(
      icon: Icons.settings_outlined,
      title: '启动选项',
      child: SwitchListTile(
        contentPadding: EdgeInsets.zero,
        value: _autoStart,
        onChanged: (v) => setState(() => _autoStart = v),
        title: const Text('创建后自动启动', style: TextStyle(fontSize: 14)),
        subtitle:
            const Text('镜像拉取完成后自动启动容器', style: TextStyle(fontSize: 11.5)),
      ),
    );
  }
}
