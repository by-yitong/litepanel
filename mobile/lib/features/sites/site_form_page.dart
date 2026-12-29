import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'app_form_fields.dart';
import 'shares_page.dart';

/// 站点类型枚举与中文标签(建站表单与列表筛选共用)。
const List<String> kSiteTypes = <String>[
  'static', 'php', 'node', 'go', 'python', 'java', 'docker', 'proxy',
];

const Map<String, String> kSiteTypeLabels = <String, String>{
  'static': '静态',
  'php': 'PHP',
  'node': 'Node',
  'go': 'Go',
  'python': 'Python',
  'java': 'Java',
  'docker': 'Docker',
  'proxy': '反代',
};

/// 手动反代类型(上游应用 / 上游地址 二选一;node/go/python/java 为项目式,不在此列)。
const Set<String> kProxySiteTypes = <String>{'docker', 'proxy'};

/// 项目类型(建站即建本地应用并按项目端口反代;命令/端口/路径创建后不可改)。
const Set<String> kProjectSiteTypes = <String>{'node', 'go', 'python', 'java'};

/// 项目类型启动命令占位符。
const Map<String, String> kProjectCommandPlaceholders = <String, String>{
  'node': 'npm run start',
  'go': './main',
  'python': 'python main.py',
  'java': 'java -jar app.jar',
};

/// 校验单行域名/地址条目(契约字符集规则),合法返回 null,否则返回提示。
String? validateDomainLine(String raw) {
  final s = raw.trim();
  if (s.isEmpty) return null;
  if (s.contains(':')) {
    // 地址条目::端口 或 IPv4:端口
    final idx = s.indexOf(':');
    final host = s.substring(0, idx);
    final portPart = s.substring(idx + 1);
    if (host.contains(':')) return '地址格式不合法: $s';
    final port = int.tryParse(portPart);
    if (port == null || port < 1 || port > 65535) return '端口须为 1-65535: $s';
    if (host.isEmpty) return null; // :8080 形态
    final segs = host.split('.');
    if (segs.length != 4) return 'IPv4 地址不合法: $s';
    for (var i = 0; i < 4; i++) {
      final seg = segs[i];
      if (seg.isEmpty || (seg.length > 1 && seg.startsWith('0'))) {
        return 'IPv4 地址不合法: $s';
      }
      final v = int.tryParse(seg);
      if (v == null || v < 0 || v > 255) return 'IPv4 地址不合法: $s';
      if (i == 0 && v == 0 && host != '0.0.0.0') return 'IPv4 首段不得为 0: $s';
    }
    return null;
  }
  // 域名条目:字符集 [a-zA-Z0-9.-],允许 *. 通配符前缀
  var body = s;
  if (body.startsWith('*.')) body = body.substring(2);
  if (body.isEmpty) return '域名不合法: $s';
  if (!RegExp(r'^[a-zA-Z0-9.-]+$').hasMatch(body)) {
    return '域名仅允许字母、数字、. 和 -(通配符仅支持 *. 前缀): $s';
  }
  if (body.startsWith('.') ||
      body.endsWith('.') ||
      body.startsWith('-') ||
      body.endsWith('-') ||
      body.contains('..')) {
    return '域名不合法: $s';
  }
  return null;
}

/// 创建/编辑站点表单(全屏页;site 为空 = 创建,非空 = 编辑,type 不可改)。
class SiteFormPage extends ConsumerStatefulWidget {
  const SiteFormPage({super.key, this.site});

  final Map<String, dynamic>? site;

  @override
  ConsumerState<SiteFormPage> createState() => _SiteFormPageState();
}

class _SiteFormPageState extends ConsumerState<SiteFormPage> {
  final _formKey = GlobalKey<FormState>();
  final _envKey = GlobalKey<EnvVarListEditorState>();
  late final bool _isEdit;
  late final String _type; // 编辑时固定
  String? _newType; // 创建时选择
  String _httpsMode = 'http'; // 默认关闭,与 Web 端一致
  String _upstreamMode = 'address'; // proxy 类:app | address
  int? _upstreamAppId;
  Future<List<Map<String, dynamic>>>? _appsFuture;

  // 项目类型(node/go/python/java):创建时填写,创建后后端不支持修改
  String _envMode = 'none'; // none | vars | file
  bool _useVenv = false; // 仅 python
  bool _installDeps = true; // 仅 node/python
  bool _openPort = false;
  bool _autoRestart = true;
  int? _runtimeId; // null = 系统默认环境

  late final TextEditingController _domainsCtrl;
  late final TextEditingController _rootCtrl;
  late final TextEditingController _upstreamCtrl;
  late final TextEditingController _certCtrl;
  late final TextEditingController _keyCtrl;
  late final TextEditingController _remarkCtrl;
  late final TextEditingController _commandCtrl = TextEditingController();
  late final TextEditingController _portCtrl = TextEditingController();
  late final TextEditingController _workDirCtrl = TextEditingController();
  late final TextEditingController _envFileCtrl = TextEditingController();
  late final TextEditingController _runUserCtrl = TextEditingController();

  List<Map<String, dynamic>> _runtimes = const [];
  bool _runtimesLoaded = false;
  String? _runtimesError;

  bool _dnsLoading = false;
  Map<String, dynamic>? _dnsResult;
  String? _dnsError;

  bool _submitting = false;
  String? _error;

  bool get _isProxy => _isEdit
      ? kProxySiteTypes.contains(_type)
      : kProxySiteTypes.contains(_newType ?? '');
  String get _effectiveType => _isEdit ? _type : (_newType ?? '');
  bool get _isProjectType => kProjectSiteTypes.contains(_effectiveType);

  /// ready 且与给定类型同名的运行环境(项目类型下拉 / php 建站检测共用)。
  List<Map<String, dynamic>> _readyRuntimes(String name) => _runtimes
      .where((r) => r['status'] == 'ready' && r['name'] == name)
      .toList();

  /// null = 检测中 / 加载失败(与旧行为一致,失败不误报未安装)。
  bool? get _phpReady =>
      (_runtimesLoaded && _runtimesError == null)
          ? _readyRuntimes('php').isNotEmpty
          : null;

  @override
  void initState() {
    super.initState();
    _isEdit = widget.site != null;
    final s = widget.site;
    _type = (s?['type'] as String?) ?? '';
    _httpsMode = (s?['httpsMode'] as String?) ?? (_isEdit ? 'auto' : 'http');
    final upstreamAppId = s?['upstreamAppId'];
    _domainsCtrl = TextEditingController(
      text: (((s?['domains'] as List?) ?? const []).cast<String>()).join('\n'),
    );
    _rootCtrl = TextEditingController(text: (s?['root'] as String?) ?? '');
    _upstreamCtrl = TextEditingController(text: (s?['upstream'] as String?) ?? '');
    _certCtrl = TextEditingController(text: (s?['certPath'] as String?) ?? '');
    _keyCtrl = TextEditingController(text: (s?['keyPath'] as String?) ?? '');
    _remarkCtrl = TextEditingController(text: (s?['remark'] as String?) ?? '');
    if (_isEdit && kProxySiteTypes.contains(_type)) {
      if (upstreamAppId != null) {
        _upstreamAppId = (upstreamAppId as num).toInt();
        _upstreamMode = 'app';
      }
      _appsFuture = _loadApps();
    }
    _loadRuntimes();
  }

  @override
  void dispose() {
    _domainsCtrl.dispose();
    _rootCtrl.dispose();
    _upstreamCtrl.dispose();
    _certCtrl.dispose();
    _keyCtrl.dispose();
    _remarkCtrl.dispose();
    _commandCtrl.dispose();
    _portCtrl.dispose();
    _workDirCtrl.dispose();
    _envFileCtrl.dispose();
    _runUserCtrl.dispose();
    super.dispose();
  }

  Future<List<Map<String, dynamic>>> _loadApps() async {
    final list = await ref.read(apiClientProvider).get<List<dynamic>>('/apps');
    return list
        .where((a) => a is Map && a['mode'] == 'docker' && a['status'] == 'running')
        .cast<Map<String, dynamic>>()
        .toList();
  }

  Future<void> _loadRuntimes() async {
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/runtimes');
      if (!mounted) return;
      setState(() {
        _runtimes = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _runtimesLoaded = true;
        _runtimesError = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _runtimesLoaded = true;
        _runtimesError = e is ApiError ? e.message : '运行环境列表加载失败';
      });
    }
  }

  List<String> _domainLines([String? text]) =>
      (text ?? _domainsCtrl.text)
          .split('\n')
          .map((e) => e.trim())
          .where((e) => e.isNotEmpty)
          .toList();

  // ------------------------------------------------------------- DNS 检测

  Future<void> _checkDns() async {
    final lines = _domainLines();
    String? domain;
    for (final l in lines) {
      if (!l.contains(':') && validateDomainLine(l) == null) {
        domain = l;
        break;
      }
    }
    if (domain == null) {
      setState(() {
        _dnsError = '请先填写域名条目(地址条目不参与解析检测)';
        _dnsResult = null;
      });
      return;
    }
    setState(() {
      _dnsLoading = true;
      _dnsError = null;
      _dnsResult = null;
    });
    try {
      final r = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/sites/dns-check', query: {'domain': domain});
      if (!mounted) return;
      setState(() {
        _dnsResult = r;
        _dnsLoading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _dnsError = e.toString();
        _dnsLoading = false;
      });
    }
  }

  Widget _dnsResultView() {
    final r = _dnsResult!;
    final resolved = ((r['resolved'] as List?) ?? const []).cast<String>();
    final localIps = ((r['localIps'] as List?) ?? const []).cast<String>();
    final publicIp = r['publicIp'] as String?;
    final match = r['match'];
    final (matchLabel, matchColor) = match == true
        ? ('✓ 已指向本机', context.panel.success)
        : match == false
            ? ('✗ 未指向本机', context.panel.error)
            : ('无法判定', context.panel.textMuted);
    return Container(
      margin: const EdgeInsets.only(top: 10),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: context.panel.inputFill,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: context.panel.cardBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _kv('解析结果', resolved.isEmpty ? '无记录' : resolved.join(', ')),
          _kv('本机 IP', localIps.isEmpty ? '--' : localIps.join(', ')),
          _kv('公网 IP', publicIp ?? '探测失败'),
          Row(
            children: [
              SizedBox(
                  width: 70,
                  child: Text('解析匹配',
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted))),
              Expanded(
                child: Text(matchLabel,
                    style: monoStyle(fontSize: 12, color: matchColor)),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _kv(String label, String value) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
              width: 70,
              child: Text(label,
                  style:
                      TextStyle(fontSize: 12, color: context.panel.textMuted))),
          Expanded(
            child: Text(value,
                style: monoStyle(
                    fontSize: 12, color: context.panel.textPrimary)),
          ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 提交

  Future<void> _submit() async {
    if (!_formKey.currentState!.validate()) return;
    final type = _effectiveType;
    final domains = _domainLines();
    final body = <String, dynamic>{
      'domains': domains,
      'httpsMode': _httpsMode,
    };
    if (!_isEdit) body['type'] = type;
    final root = _rootCtrl.text.trim();
    if (root.isNotEmpty) body['root'] = root;
    if (!_isEdit && kProjectSiteTypes.contains(type)) {
      // 项目类型(node/go/python/java):upstream 由后端按项目端口生成,不传上游字段
      final env = _envMode == 'vars'
          ? (_envKey.currentState?.collect() ?? const <Map<String, dynamic>>[])
          : const <Map<String, dynamic>>[];
      if (env.length > 50) {
        setState(() => _error = '环境变量不能超过 50 项');
        return;
      }
      body['command'] = _commandCtrl.text.trim();
      body['port'] = int.parse(_portCtrl.text.trim());
      body['workDir'] = _workDirCtrl.text.trim();
      if (_runtimeId != null) body['runtimeId'] = _runtimeId;
      if (type == 'python') body['useVenv'] = _useVenv;
      if (type == 'node' || type == 'python') body['installDeps'] = _installDeps;
      if (_envMode == 'file') {
        // 文件模式:envFile 与 env 二选一,提交 envFile 不提交 env
        body['envFile'] = _envFileCtrl.text.trim();
      } else if (env.isNotEmpty) {
        body['env'] = env;
      }
      body['openPort'] = _openPort;
      body['autoRestart'] = _autoRestart;
      final runUser = _runUserCtrl.text.trim();
      if (runUser.isNotEmpty) body['runUser'] = runUser;
    } else if (kProxySiteTypes.contains(type)) {
      if (_upstreamMode == 'app') {
        if (_upstreamAppId == null) {
          setState(() => _error = '请选择上游应用,或切换为「上游地址」');
          return;
        }
        body['upstreamAppId'] = _upstreamAppId;
      } else {
        if (_isEdit) body['upstreamAppId'] = null; // 显式清空应用引用
        body['upstream'] = _upstreamCtrl.text.trim();
      }
    }
    if (_httpsMode == 'manual') {
      body['certPath'] = _certCtrl.text.trim();
      body['keyPath'] = _keyCtrl.text.trim();
    }
    body['remark'] = _remarkCtrl.text.trim();

    setState(() {
      _submitting = true;
      _error = null;
    });
    String? reloadWarn;
    try {
      if (_isEdit) {
        await ref
            .read(apiClientProvider)
            .put('/sites/${(widget.site!['id'] as num).toInt()}', body: body);
      } else {
        await ref.read(apiClientProvider).post('/sites', body: body);
      }
    } on ApiError catch (e) {
      // 契约:500「Nginx 热加载失败」时站点已保存,按成功处理并黄条提示
      if (e.code == 500 && e.message.startsWith('Nginx 热加载失败')) {
        reloadWarn = e.message;
      } else {
        setState(() {
          _submitting = false;
          _error = e.message;
        });
        return;
      }
    } catch (e) {
      setState(() {
        _submitting = false;
        _error = e.toString();
      });
      return;
    }
    if (!mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    Navigator.of(context).pop(true);
    messenger
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(reloadWarn != null
            ? '站点已保存,但 Nginx 热加载失败:$reloadWarn'
            : (_isEdit ? '站点已保存' : '站点已创建')),
      ));
  }

  // ------------------------------------------------------------- UI

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(_isEdit ? '编辑站点' : '创建站点'),
        actions: [
          if (_isEdit && widget.site?['shared'] == false)
            IconButton(
              tooltip: '共享管理',
              icon: const Icon(Icons.share_outlined),
              onPressed: _openShares,
            ),
        ],
      ),
      body: Form(
        key: _formKey,
        autovalidateMode: AutovalidateMode.disabled,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
          children: [
            _domainSection(),
            const SizedBox(height: 12),
            _typeSection(),
            if (!_isEdit && (_effectiveType == 'static' || _effectiveType == 'php')) ...[
              const SizedBox(height: 12),
              _rootSection(),
            ],
            // 项目类型:命令/端口/路径等创建后不可修改,编辑模式整块隐藏、提交不带
            if (!_isEdit && _isProjectType) ...[
              const SizedBox(height: 12),
              _projectSection(),
              const SizedBox(height: 12),
              _projectEnvSection(),
              const SizedBox(height: 12),
              _projectOptionsSection(),
            ],
            if (_isProxy) ...[
              const SizedBox(height: 12),
              _upstreamSection(),
            ],
            const SizedBox(height: 12),
            _httpsSection(),
            const SizedBox(height: 12),
            _dnsSection(),
            const SizedBox(height: 12),
            _remarkSection(),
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
                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))
                  : Text(_isEdit ? '保存修改' : '创建站点'),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _openShares() async {
    final s = widget.site!;
    final domains = (s['domains'] as List?)?.cast<String>() ?? const <String>[];
    await pushRoot<void>(
      context,
      (_) => SharesPage(
        siteId: (s['id'] as num).toInt(),
        siteName: domains.isNotEmpty ? domains.first : '--',
      ),
    );
  }

  Widget _domainSection() {
    return PanelSection(
      icon: Icons.dns_outlined,
      title: '域名',
      child: TextFormField(
        controller: _domainsCtrl,
        minLines: 3,
        maxLines: 6,
        keyboardType: TextInputType.multiline,
        decoration: const InputDecoration(
          hintText: '每行一个,支持 :8080 / 192.168.1.10:8080 地址条目',
        ),
        validator: (v) {
          final lines = _domainLines(v);
          if (lines.isEmpty) return '必须指定域名';
          final errors = <String>[];
          final seen = <String>{};
          for (final line in lines) {
            final err = validateDomainLine(line);
            if (err != null) {
              errors.add(err);
              continue;
            }
            if (!seen.add(line)) errors.add('域名重复: $line');
          }
          return errors.isEmpty ? null : errors.join('\n');
        },
      ),
    );
  }

  Widget _typeSection() {
    if (_isEdit) {
      return PanelSection(
        icon: Icons.category_outlined,
        title: '类型',
        child: Text(
          '${kSiteTypeLabels[_type] ?? _type}(创建后不可修改)',
          style: TextStyle(fontSize: 13, color: context.panel.textMuted),
        ),
      );
    }
    return PanelSection(
      icon: Icons.category_outlined,
      title: '类型(选中即建站)',
      child: Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          for (final t in kSiteTypes)
            ChoiceChip(
              label: Text(kSiteTypeLabels[t] ?? t,
                  style: TextStyle(
                      fontSize: 13,
                      color: _newType == t ? Colors.white : context.panel.textMuted)),
              selected: _newType == t,
              onSelected: (_) => _onTypeSelected(t),
              selectedColor: context.panel.primary,
              showCheckmark: false,
              backgroundColor: context.panel.inputFill,
              side: BorderSide(color: context.panel.cardBorder),
            ),
        ],
      ),
    );
  }

  void _onTypeSelected(String t) {
    setState(() {
      // 切换类型后原运行环境可能不属于新类型,重置避免下拉值失配
      if (_newType != t) _runtimeId = null;
      _newType = t;
    });
    if (kProxySiteTypes.contains(t) && _appsFuture == null) {
      setState(() => _appsFuture = _loadApps());
    }
  }

  Widget _rootSection() {
    return PanelSection(
      icon: Icons.folder_outlined,
      title: '站点根目录',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextFormField(
            controller: _rootCtrl,
            decoration:
                const InputDecoration(hintText: '留空自动生成(如 /home/<用户名>/www/主域名)'),
          ),
          if (_effectiveType == 'php') ...[
            const SizedBox(height: 10),
            if (_phpReady == false)
              const WarnBar(text: 'PHP 运行环境未安装,请先在「运行环境」页安装 PHP,否则创建会失败')
            else if (_phpReady == null)
              Text('PHP 运行环境检测中…',
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
          ],
        ],
      ),
    );
  }

  // ------------------------------------------------------- 项目类型表单区块

  Widget _projectSection() {
    return PanelSection(
      icon: Icons.terminal,
      title: '项目(建站即建本地应用)',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextFormField(
            controller: _commandCtrl,
            maxLength: 500,
            decoration: InputDecoration(
              hintText: kProjectCommandPlaceholders[_effectiveType] ?? '启动命令',
              counterText: '',
            ),
            style: monoStyle(color: context.panel.textPrimary),
            validator: (v) {
              final t = (v ?? '').trim();
              if (t.isEmpty) return '请输入启动命令';
              if (t.length > 500) return '启动命令不能超过 500 字符';
              return null;
            },
          ),
          const SizedBox(height: 10),
          TextFormField(
            controller: _portCtrl,
            keyboardType: TextInputType.number,
            decoration: const InputDecoration(
              hintText: '项目端口 *(进程须监听 127.0.0.1:端口)',
            ),
            validator: (v) {
              final t = (v ?? '').trim();
              if (t.isEmpty) return '请输入项目端口';
              final n = int.tryParse(t);
              if (n == null || n < 1 || n > 65535) return '端口须为 1-65535 的整数';
              return null;
            },
          ),
          const SizedBox(height: 10),
          TextFormField(
            controller: _workDirCtrl,
            decoration: const InputDecoration(
              hintText: '项目路径 *(绝对路径,如 /opt/my-app)',
            ),
            style: monoStyle(color: context.panel.textPrimary),
            validator: (v) {
              final t = (v ?? '').trim();
              if (t.isEmpty) return '请输入项目路径';
              if (!t.startsWith('/')) return '项目路径需为绝对路径(以 / 开头)';
              if (t.length > 256) return '项目路径不能超过 256 字符';
              return null;
            },
          ),
          const SizedBox(height: 12),
          _runtimeDropdown(),
          Text('站点创建后会以主域名注册本地应用并按端口反代;命令、端口与项目路径创建后不可修改',
              style: TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
          if (_effectiveType == 'python') ...[
            const SizedBox(height: 12),
            Text('Python 环境模式',
                style: TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                    color: context.panel.textPrimary)),
            const SizedBox(height: 8),
            SegmentedButton<bool>(
              segments: const [
                ButtonSegment(value: false, label: Text('全局环境')),
                ButtonSegment(value: true, label: Text('虚拟环境 (.venv)')),
              ],
              selected: {_useVenv},
              onSelectionChanged: (s) => setState(() => _useVenv = s.first),
            ),
            const SizedBox(height: 6),
            Text(
              _useVenv
                  ? '在项目路径下创建 .venv,依赖装入其中(需指定 Python 运行环境)'
                  : '使用上方所选 Python 解释器直接运行',
              style: TextStyle(fontSize: 11.5, color: context.panel.textMuted),
            ),
          ],
        ],
      ),
    );
  }

  /// 运行环境下拉:该类型 ready 环境 + 系统默认(-1 哨兵,null = 不传 runtimeId)。
  Widget _runtimeDropdown() {
    final ready = _readyRuntimes(_effectiveType);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        DropdownButtonFormField<int>(
          initialValue: _runtimeId ?? -1,
          decoration: InputDecoration(
            labelText: _effectiveType == 'python' ? 'Python 运行环境' : '运行环境',
          ),
          items: [
            const DropdownMenuItem<int>(
              value: -1,
              child: Text('系统默认环境', style: TextStyle(fontSize: 14)),
            ),
            for (final r in ready)
              DropdownMenuItem<int>(
                value: (r['id'] as num).toInt(),
                child: Text(
                  '${r['name'] ?? '?'} ${r['version'] ?? ''}'.trim(),
                  style: const TextStyle(fontSize: 14),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
          ],
          onChanged: (v) =>
              setState(() => _runtimeId = (v == null || v < 0) ? null : v),
          validator: (v) =>
              (_effectiveType == 'python' && _useVenv && _runtimeId == null)
                  ? '虚拟环境必须选择 Python 运行环境'
                  : null,
        ),
        if (!_runtimesLoaded)
          Padding(
            padding: EdgeInsets.only(top: 6),
            child: Text('运行环境加载中…',
                style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
          )
        else if (_runtimesError != null)
          Padding(
            padding: const EdgeInsets.only(top: 6),
            child: Text(_runtimesError!,
                style: TextStyle(fontSize: 12, color: context.panel.error)),
          )
        else if (ready.isEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 6),
            child: Text(
                '暂无就绪的 ${kSiteTypeLabels[_effectiveType] ?? _effectiveType} 运行环境,将使用系统默认',
                style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
          ),
      ],
    );
  }

  /// 环境变量三模式:无 / 指定变量(K/V 行)/ 从文件加载(envFile)。
  Widget _projectEnvSection() {
    return PanelSection(
      icon: Icons.tune,
      title: '环境变量',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SegmentedButton<String>(
            segments: const [
              ButtonSegment(value: 'none', label: Text('无')),
              ButtonSegment(value: 'vars', label: Text('指定变量')),
              ButtonSegment(value: 'file', label: Text('从文件加载')),
            ],
            selected: {_envMode},
            onSelectionChanged: (s) => setState(() => _envMode = s.first),
          ),
          const SizedBox(height: 10),
          if (_envMode == 'vars') EnvVarListEditor(key: _envKey),
          if (_envMode == 'file') ...[
            TextFormField(
              controller: _envFileCtrl,
              decoration: const InputDecoration(
                hintText: '环境变量文件路径 *(绝对路径,如 /opt/my-app/.env)',
              ),
              style: monoStyle(color: context.panel.textPrimary),
              validator: (v) {
                if (_envMode != 'file') return null;
                final t = (v ?? '').trim();
                if (t.isEmpty) return '请输入环境变量文件路径';
                if (!t.startsWith('/')) return '路径需为绝对路径(以 / 开头)';
                if (t.length > 512) return '路径不能超过 512 字符';
                return null;
              },
            ),
            const SizedBox(height: 6),
            Text('文件模式提交 envFile,不再提交手动指定的变量',
                style: TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
          ],
        ],
      ),
    );
  }

  Widget _projectOptionsSection() {
    final type = _effectiveType;
    return PanelSection(
      icon: Icons.settings_outlined,
      title: '运行选项',
      child: Column(
        children: [
          if (type == 'node' || type == 'python')
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              value: _installDeps,
              onChanged: (v) => setState(() => _installDeps = v),
              title: const Text('创建后安装依赖', style: TextStyle(fontSize: 14)),
              subtitle: Text(
                type == 'node' ? '检测到 package.json 时执行 npm install' : '检测到 requirements.txt 时安装',
                style: const TextStyle(fontSize: 11.5),
              ),
            ),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            value: _openPort,
            onChanged: (v) => setState(() => _openPort = v),
            title: const Text('放行端口', style: TextStyle(fontSize: 14)),
            subtitle: const Text('在防火墙放行项目端口(默认仅本机反代访问)',
                style: TextStyle(fontSize: 11.5)),
          ),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            value: _autoRestart,
            onChanged: (v) => setState(() => _autoRestart = v),
            title: const Text('守护进程', style: TextStyle(fontSize: 14)),
            subtitle: const Text('进程意外退出后自动拉起', style: TextStyle(fontSize: 11.5)),
          ),
          TextFormField(
            controller: _runUserCtrl,
            maxLength: 64,
            decoration: const InputDecoration(
              hintText: '运行用户(可选,≤64 字符,如 www)',
              counterText: '',
            ),
            validator: (v) =>
                ((v ?? '').trim().length > 64) ? '运行用户不能超过 64 字符' : null,
          ),
        ],
      ),
    );
  }

  Widget _upstreamSection() {
    return PanelSection(
      icon: Icons.settings_input_component_outlined,
      title: '上游(反代目标)',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: 8,
            children: [
              ChoiceChip(
                label: Text('上游应用',
                    style: TextStyle(
                        fontSize: 12.5,
                        color: _upstreamMode == 'app' ? Colors.white : context.panel.textMuted)),
                selected: _upstreamMode == 'app',
                onSelected: (_) => setState(() {
                  _upstreamMode = 'app';
                  _appsFuture ??= _loadApps();
                }),
                selectedColor: context.panel.primary,
                showCheckmark: false,
                visualDensity: VisualDensity.compact,
                backgroundColor: context.panel.inputFill,
                side: BorderSide(color: context.panel.cardBorder),
              ),
              ChoiceChip(
                label: Text('上游地址',
                    style: TextStyle(
                        fontSize: 12.5,
                        color:
                            _upstreamMode == 'address' ? Colors.white : context.panel.textMuted)),
                selected: _upstreamMode == 'address',
                onSelected: (_) => setState(() => _upstreamMode = 'address'),
                selectedColor: context.panel.primary,
                showCheckmark: false,
                visualDensity: VisualDensity.compact,
                backgroundColor: context.panel.inputFill,
                side: BorderSide(color: context.panel.cardBorder),
              ),
            ],
          ),
          const SizedBox(height: 10),
          if (_upstreamMode == 'app') _appDropdown() else _upstreamField(),
        ],
      ),
    );
  }

  Widget _appDropdown() {
    return FutureBuilder<List<Map<String, dynamic>>>(
      future: _appsFuture,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Padding(
            padding: EdgeInsets.symmetric(vertical: 12),
            child: Center(child: SizedBox(
                width: 20,
                height: 20,
                child: CircularProgressIndicator(strokeWidth: 2))),
          );
        }
        if (snap.hasError) {
          return Text('应用列表加载失败:${snap.error}',
              style: TextStyle(fontSize: 12, color: context.panel.error));
        }
        final apps = snap.data ?? const <Map<String, dynamic>>[];
        if (apps.isEmpty) {
          return Text('暂无运行中的 Docker 应用,可切换为「上游地址」',
              style: TextStyle(fontSize: 12, color: context.panel.textMuted));
        }
        final value = apps.any((a) => a['id'] == _upstreamAppId) ? _upstreamAppId : null;
        return DropdownButtonFormField<int>(
          initialValue: value,
          decoration: const InputDecoration(
            labelText: '运行中的应用',
            hintText: '选择反代目标应用',
          ),
          items: [
            for (final a in apps)
              DropdownMenuItem<int>(
                value: (a['id'] as num).toInt(),
                child: Text('${a['name']}(#${a['id']})',
                    style: const TextStyle(fontSize: 14)),
              ),
          ],
          onChanged: (v) => setState(() => _upstreamAppId = v),
        );
      },
    );
  }

  Widget _upstreamField() {
    return TextFormField(
      controller: _upstreamCtrl,
      keyboardType: TextInputType.url,
      decoration: const InputDecoration(hintText: '如 127.0.0.1:8080'),
      validator: (v) =>
          (_upstreamMode == 'address' && (v == null || v.trim().isEmpty))
              ? '必须填写上游地址(如 127.0.0.1:8080)'
              : null,
    );
  }

  Widget _httpsSection() {
    return PanelSection(
      icon: Icons.lock_outline,
      title: 'HTTPS',
      child: RadioGroup<String>(
        groupValue: _httpsMode,
        onChanged: (v) {
          if (v != null) setState(() => _httpsMode = v);
        },
        child: Column(
          children: [
            RadioListTile<String>(
              value: 'auto',
              dense: true,
              contentPadding: EdgeInsets.zero,
              title: const Text('申请免费 SSL', style: TextStyle(fontSize: 14)),
              subtitle: const Text('certbot 自动签发续期(域名需解析到本机)',
                  style: TextStyle(fontSize: 11.5)),
            ),
            RadioListTile<String>(
              value: 'http',
              dense: true,
              contentPadding: EdgeInsets.zero,
              title: const Text('关闭', style: TextStyle(fontSize: 14)),
              subtitle: const Text('不启用 HTTPS,仅 HTTP 访问', style: TextStyle(fontSize: 11.5)),
            ),
            RadioListTile<String>(
              value: 'manual',
              dense: true,
              contentPadding: EdgeInsets.zero,
              title: const Text('手动上传', style: TextStyle(fontSize: 14)),
              subtitle: const Text('使用服务器上的证书文件(App 暂不支持上传,可在 Web 端上传)', style: TextStyle(fontSize: 11.5)),
            ),
            if (_httpsMode == 'manual') ...[
              TextFormField(
                controller: _certCtrl,
                decoration: const InputDecoration(
                    labelText: '证书路径 *', hintText: '如 /etc/ssl/cert.pem'),
                validator: (v) => (_httpsMode == 'manual' && (v == null || v.trim().isEmpty))
                    ? 'manual 模式必须指定证书路径'
                    : null,
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: _keyCtrl,
                decoration: const InputDecoration(
                    labelText: '私钥路径 *', hintText: '如 /etc/ssl/key.pem'),
                validator: (v) => (_httpsMode == 'manual' && (v == null || v.trim().isEmpty))
                    ? 'manual 模式必须指定私钥路径'
                    : null,
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _dnsSection() {
    return PanelSection(
      icon: Icons.travel_explore,
      title: '域名解析检测',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          OutlinedButton.icon(
            onPressed: _dnsLoading ? null : _checkDns,
            style: OutlinedButton.styleFrom(
              minimumSize: const Size.fromHeight(42),
              side: BorderSide(color: context.panel.cardBorder),
            ),
            icon: _dnsLoading
                ? const SizedBox(
                    width: 14,
                    height: 14,
                    child: CircularProgressIndicator(strokeWidth: 2))
                : const Icon(Icons.travel_explore, size: 16),
            label: const Text('检测主域名解析', style: TextStyle(fontSize: 13.5)),
          ),
          if (_dnsError != null)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(_dnsError!,
                  style: TextStyle(fontSize: 12, color: context.panel.error)),
            ),
          if (_dnsResult != null) _dnsResultView(),
        ],
      ),
    );
  }

  Widget _remarkSection() {
    return PanelSection(
      icon: Icons.notes_outlined,
      title: '备注',
      child: TextFormField(
        controller: _remarkCtrl,
        maxLength: 255,
        decoration: const InputDecoration(hintText: '可选,不超过 255 字符', counterText: ''),
      ),
    );
  }
}
