import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 进程状态 → 中文(契约 8 态)。
const Map<String, String> kProcessStatusLabels = {
  'running': '运行中',
  'sleeping': '睡眠中',
  'stop': '已停止',
  'zombie': '僵尸',
  'idle': '空闲',
  'wait': '等待',
  'dead': '已死亡',
  'unknown': '未知',
};

String processStatusLabel(String status) =>
    kProcessStatusLabels[status] ?? status;

/// 排序键:CPU(默认)/ PID / 内存 / 启动时间。
enum ProcessSortField { cpu, pid, mem, start }

const Map<ProcessSortField, String> kProcessSortLabels = {
  ProcessSortField.cpu: 'CPU',
  ProcessSortField.pid: 'PID',
  ProcessSortField.mem: '内存',
  ProcessSortField.start: '启动时间',
};

/// 排序比较器:同值以 pid 决胜保证稳定;ascending 控制方向。
int compareProcesses(
  ProcessInfo a,
  ProcessInfo b,
  ProcessSortField field,
  bool ascending,
) {
  final int primary = switch (field) {
    ProcessSortField.cpu => a.cpuPercent.compareTo(b.cpuPercent),
    ProcessSortField.pid => a.pid.compareTo(b.pid),
    ProcessSortField.mem => a.memory.compareTo(b.memory),
    ProcessSortField.start =>
      (a.startAt?.millisecondsSinceEpoch ?? -1).compareTo(
        b.startAt?.millisecondsSinceEpoch ?? -1,
      ),
  };
  if (primary != 0) return ascending ? primary : -primary;
  final tie = a.pid.compareTo(b.pid);
  return ascending ? tie : -tie;
}

/// RSS 字节 → 人类可读(数值 ≥100 取整,否则 1 位小数)。
String formatBytes(int bytes) {
  if (bytes < 1024) return '$bytes B';
  const units = ['KB', 'MB', 'GB', 'TB'];
  var v = bytes / 1024.0;
  for (var i = 0; i < units.length; i++) {
    if (v < 1024 || i == units.length - 1) {
      final n = v >= 100 ? v.toStringAsFixed(0) : v.toStringAsFixed(1);
      return '$n ${units[i]}';
    }
    v /= 1024;
  }
  throw StateError('unreachable');
}

/// 本地时间格式 yyyy-MM-dd HH:mm:ss。
String formatDateTime(DateTime t) {
  String two(int n) => n.toString().padLeft(2, '0');
  return '${t.year}-${two(t.month)}-${two(t.day)} '
      '${two(t.hour)}:${two(t.minute)}:${two(t.second)}';
}

/// 进程条目模型(GET /processes 单条)。
class ProcessInfo {
  const ProcessInfo({
    required this.pid,
    required this.ppid,
    required this.name,
    required this.user,
    required this.status,
    required this.cpuPercent,
    required this.memPercent,
    required this.memory,
    required this.threads,
    required this.startTime,
    required this.command,
    this.startAt,
  });

  factory ProcessInfo.fromMap(Map<String, dynamic> d) {
    final startTime = d['startTime'] as String? ?? '';
    return ProcessInfo(
      pid: (d['pid'] as num?)?.toInt() ?? 0,
      ppid: (d['ppid'] as num?)?.toInt() ?? 0,
      name: d['name'] as String? ?? '',
      user: d['user'] as String? ?? '',
      status: d['status'] as String? ?? 'unknown',
      cpuPercent: (d['cpuPercent'] as num?)?.toDouble() ?? 0,
      memPercent: (d['memPercent'] as num?)?.toDouble() ?? 0,
      memory: (d['memory'] as num?)?.toInt() ?? 0,
      threads: (d['threads'] as num?)?.toInt() ?? 0,
      startTime: startTime,
      command: d['command'] as String? ?? '',
      startAt: startTime.isEmpty ? null : DateTime.tryParse(startTime),
    );
  }

  final int pid;
  final int ppid;
  final String name;
  final String user;
  final String status;
  final double cpuPercent; // CPU 占用 %
  final double memPercent; // 内存占比 %
  final int memory; // RSS 字节
  final int threads;
  final String startTime; // 原始 RFC3339,解析失败为空串
  final String command; // 完整命令行;内核线程/僵尸时等于 name
  final DateTime? startAt; // 解析后的启动时间(失败为 null)
}

/// 进程管理(仅 admin):列表 + 搜索/筛选/排序 + 手动刷新 + 结束进程。
class ProcessesPage extends ConsumerStatefulWidget {
  const ProcessesPage({super.key});

  @override
  ConsumerState<ProcessesPage> createState() => _ProcessesPageState();
}

class _ProcessesPageState extends ConsumerState<ProcessesPage> {
  List<ProcessInfo> _list = const [];
  List<ProcessInfo> _visible = const []; // 过滤+排序结果,build 外计算
  int _running = 0;
  int _sleeping = 0;
  int _zombie = 0;

  bool _loading = true;
  String? _error;
  int? _errorCode;

  final TextEditingController _searchCtrl = TextEditingController();
  String _query = '';
  String _statusFilter = ''; // '' = 全部
  ProcessSortField _sortField = ProcessSortField.cpu;
  bool _sortAsc = false; // CPU 默认降序

  @override
  void initState() {
    super.initState();
    // 非 admin 不发请求(入口本就只对 admin 暴露,深链时 build 内兜底)
    if (ref.read(isAdminProvider)) {
      _load();
    } else {
      _loading = false;
    }
  }

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  Future<void> _load({bool silent = false}) async {
    final soft = silent && _list.isNotEmpty;
    if (!soft) {
      setState(() {
        _loading = true;
        _error = null;
        _errorCode = null;
      });
    }
    try {
      final data = await ref
          .read(apiClientProvider)
          .get<List<dynamic>>('/processes');
      if (!mounted) return;
      final list = [
        for (final e in data)
          ProcessInfo.fromMap((e as Map).cast<String, dynamic>()),
      ];
      setState(() {
        _list = list;
        _loading = false;
        _error = null;
        _errorCode = null;
        _recalcVisible();
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (soft) {
        // 已有数据时静默刷新失败:保留列表,仅提示
        setState(() => _loading = false);
        _snack(msg, error: true);
      } else {
        setState(() {
          _loading = false;
          _error = msg;
          _errorCode = e is ApiError ? e.code : null;
        });
      }
    }
  }

  /// 按当前 query(纯数字 → PID 精确;否则 name/command/user 不区分大小写包含)、
  /// 状态筛选与排序键重算 _visible 与统计(须在 setState 内调用)。
  void _recalcVisible() {
    final raw = _query.trim();
    final pidText = RegExp(r'^\d+$').hasMatch(raw) ? raw : null;
    final q = raw.toLowerCase();
    final out = _list.where((p) {
      if (_statusFilter.isNotEmpty && p.status != _statusFilter) return false;
      if (pidText != null) return p.pid.toString() == pidText;
      if (q.isEmpty) return true;
      return p.name.toLowerCase().contains(q) ||
          p.command.toLowerCase().contains(q) ||
          p.user.toLowerCase().contains(q);
    }).toList()..sort((a, b) => compareProcesses(a, b, _sortField, _sortAsc));
    _visible = out;
    var running = 0;
    var sleeping = 0;
    var zombie = 0;
    for (final p in _list) {
      switch (p.status) {
        case 'running':
          running++;
        case 'sleeping':
          sleeping++;
        case 'zombie':
          zombie++;
        default:
          break;
      }
    }
    _running = running;
    _sleeping = sleeping;
    _zombie = zombie;
  }

  void _snack(String msg, {bool error = false}) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(
            msg,
            style: TextStyle(color: error ? context.panel.error : null),
          ),
        ),
      );
  }

  // ------------------------------------------------------------- UI

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(
        title: const Text('进程'),
        actions: [
          IconButton(
            tooltip: '刷新',
            icon: const Icon(Icons.refresh),
            onPressed: isAdmin ? () => _load(silent: true) : null,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: isAdmin ? _buildBody() : _adminRequired(),
    );
  }

  Widget _adminRequired() => const Padding(
    padding: EdgeInsets.symmetric(vertical: 80),
    child: EmptyState(text: '需要管理员权限'),
  );

  Widget _buildBody() {
    if (_loading && _list.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_errorCode == 403) return _adminRequired();
    if (_error != null && _list.isEmpty) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
          child: Row(
            children: [
              Expanded(
                child: StatMiniCard(
                  title: '进程总数',
                  lines: [('', '${_list.length}')],
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: StatMiniCard(title: '运行中', lines: [('', '$_running')]),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: StatMiniCard(title: '睡眠中', lines: [('', '$_sleeping')]),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: StatMiniCard(title: '僵尸', lines: [('', '$_zombie')]),
              ),
            ],
          ),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 10, 16, 0),
          child: _searchField(),
        ),
        const SizedBox(height: 8),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 0, 8, 0),
          child: Row(
            children: [
              Expanded(child: _filterChips()),
              _sortMenu(),
            ],
          ),
        ),
        const SizedBox(height: 4),
        Expanded(child: _listArea()),
      ],
    );
  }

  Widget _searchField() {
    return TextField(
      controller: _searchCtrl,
      onChanged: (v) => setState(() {
        _query = v;
        _recalcVisible();
      }),
      style: const TextStyle(fontSize: 14),
      decoration: InputDecoration(
        hintText: '搜索 PID / 名称 / 命令 / 用户',
        isDense: true,
        prefixIcon: Icon(
          Icons.search,
          size: 20,
          color: context.panel.textMuted,
        ),
        suffixIcon: _query.isEmpty
            ? null
            : IconButton(
                tooltip: '清空',
                icon: Icon(
                  Icons.close,
                  size: 18,
                  color: context.panel.textMuted,
                ),
                onPressed: () {
                  _searchCtrl.clear();
                  setState(() {
                    _query = '';
                    _recalcVisible();
                  });
                },
              ),
      ),
    );
  }

  Widget _filterChips() {
    Widget chip(String value, String label) => Padding(
      padding: const EdgeInsets.only(right: 8),
      child: ChoiceChip(
        label: Text(label),
        labelStyle: const TextStyle(fontSize: 12.5),
        showCheckmark: false,
        visualDensity: VisualDensity.compact,
        selected: _statusFilter == value,
        onSelected: (_) => setState(() {
          _statusFilter = value;
          _recalcVisible();
        }),
      ),
    );
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Row(
        children: [
          chip('', '全部'),
          for (final e in kProcessStatusLabels.entries) chip(e.key, e.value),
        ],
      ),
    );
  }

  Widget _sortMenu() {
    return PopupMenuButton<ProcessSortField>(
      tooltip: '排序',
      initialValue: _sortField,
      icon: const Icon(Icons.sort, size: 22),
      position: PopupMenuPosition.under,
      onSelected: (f) => setState(() {
        if (f == _sortField) {
          _sortAsc = !_sortAsc; // 同项点切升降
        } else {
          _sortField = f;
          _sortAsc = false; // 新键默认降序
        }
        _recalcVisible();
      }),
      itemBuilder: (_) => [
        for (final f in ProcessSortField.values)
          PopupMenuItem(
            value: f,
            child: Row(
              children: [
                Text(
                  kProcessSortLabels[f]!,
                  style: const TextStyle(fontSize: 13.5),
                ),
                if (f == _sortField) ...[
                  const SizedBox(width: 6),
                  Icon(
                    _sortAsc ? Icons.arrow_upward : Icons.arrow_downward,
                    size: 14,
                    color: context.panel.primary,
                  ),
                ],
              ],
            ),
          ),
      ],
    );
  }

  Widget _listArea() {
    final emptyText = _list.isEmpty ? '暂无进程' : '无匹配进程';
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: _visible.isEmpty
          ? ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.symmetric(vertical: 80),
              children: [EmptyState(text: emptyText)],
            )
          : ListView.builder(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
              itemCount: _visible.length,
              itemBuilder: (_, i) => Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: _processCard(_visible[i]),
              ),
            ),
    );
  }

  Widget _processCard(ProcessInfo p) {
    return PanelCard(
      onTap: () => _showDetail(p),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  p.name,
                  style: const TextStyle(
                    fontSize: 14.5,
                    fontWeight: FontWeight.w600,
                  ),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const SizedBox(width: 8),
              _StatusPill(status: p.status),
            ],
          ),
          const SizedBox(height: 4),
          Text(
            p.command,
            style: monoStyle(fontSize: 10.5, color: context.panel.textMuted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Text(
                'PID ${p.pid}',
                style: monoStyle(fontSize: 11, color: context.panel.textMuted),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  p.user,
                  style: TextStyle(
                    fontSize: 11.5,
                    color: context.panel.textMuted,
                  ),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              Text(
                'CPU ${p.cpuPercent.toStringAsFixed(1)}%',
                style: monoStyle(fontSize: 11.5, color: context.panel.primary),
              ),
              const SizedBox(width: 10),
              Text(
                '${formatBytes(p.memory)} · ${p.memPercent.toStringAsFixed(1)}%',
                style: monoStyle(
                    fontSize: 11.5, color: context.panel.textPrimary),
              ),
            ],
          ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 详情弹层

  Future<void> _showDetail(ProcessInfo p) async {
    final isAdmin = ref.read(isAdminProvider);
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (detailCtx) => SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      p.name,
                      style: const TextStyle(
                        fontSize: 16,
                        fontWeight: FontWeight.w600,
                      ),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                  const SizedBox(width: 8),
                  _StatusPill(status: p.status),
                ],
              ),
              const SizedBox(height: 4),
              Text(
                'PID ${p.pid} · ${p.user}',
                style: TextStyle(
                  fontSize: 12.5,
                  color: context.panel.textMuted,
                ),
              ),
              const SizedBox(height: 14),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: context.panel.inputFill,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(color: context.panel.cardBorder),
                ),
                child: SelectableText(
                  p.command,
                  style: monoStyle(
                      fontSize: 11.5, color: context.panel.textPrimary),
                ),
              ),
              const SizedBox(height: 10),
              _kv('父进程 PID', '${p.ppid}'),
              _kv('线程数', '${p.threads}'),
              _kv(
                '启动时间',
                p.startAt == null ? '-' : formatDateTime(p.startAt!.toLocal()),
              ),
              _kv('内存 RSS', formatBytes(p.memory)),
              _kv('CPU 占用', '${p.cpuPercent.toStringAsFixed(1)}%'),
              _kv('内存占比', '${p.memPercent.toStringAsFixed(1)}%'),
              if (isAdmin) ...[
                const SizedBox(height: 14),
                FilledButton.icon(
                  onPressed: () => _confirmKill(detailCtx, p),
                  style: FilledButton.styleFrom(
                    backgroundColor: context.panel.error,
                    foregroundColor: Colors.white,
                    minimumSize: const Size.fromHeight(44),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(12),
                    ),
                  ),
                  icon: const Icon(Icons.dangerous_outlined, size: 20),
                  label: const Text('结束进程'),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }

  Widget _kv(String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 84,
            child: Text(
              label,
              style: TextStyle(fontSize: 13, color: context.panel.textMuted),
            ),
          ),
          Expanded(
            child: Text(
              value,
              style: monoStyle(fontSize: 13, color: context.panel.textPrimary),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
            ),
          ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 结束进程

  /// 结束确认弹层:信号二选一(term 默认 / kill 强化警示)+ 固定危险提示;
  /// 请求期间确认按钮 loading;成功后关闭两层弹层并刷新。
  Future<void> _confirmKill(BuildContext detailCtx, ProcessInfo p) async {
    var signal = 'term';
    var killing = false;
    await showModalBottomSheet<void>(
      context: context,
      builder: (killCtx) => StatefulBuilder(
        builder: (killCtx, setSheetState) => SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(
                  '结束进程 PID ${p.pid}',
                  textAlign: TextAlign.center,
                  style: const TextStyle(
                    fontSize: 16,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  p.name,
                  textAlign: TextAlign.center,
                  style: TextStyle(
                    fontSize: 12.5,
                    color: context.panel.textMuted,
                  ),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
                const SizedBox(height: 6),
                RadioGroup<String>(
                  groupValue: signal,
                  onChanged: (v) {
                    if (v != null) setSheetState(() => signal = v);
                  },
                  child: IgnorePointer(
                    ignoring: killing,
                    child: Column(
                      children: [
                        RadioListTile<String>(
                          value: 'term',
                          dense: true,
                          contentPadding: EdgeInsets.zero,
                          title: const Text(
                            '优雅终止(SIGTERM)',
                            style: TextStyle(fontSize: 13.5),
                          ),
                          subtitle: const Text(
                            '请求进程自行退出,可保存数据',
                            style: TextStyle(fontSize: 12),
                          ),
                        ),
                        RadioListTile<String>(
                          value: 'kill',
                          dense: true,
                          contentPadding: EdgeInsets.zero,
                          title: Text(
                            '强制杀死(SIGKILL)',
                            style: TextStyle(
                              fontSize: 13.5,
                              color: context.panel.error,
                            ),
                          ),
                          subtitle: const Text(
                            '内核直接终止,进程无法清理资源',
                            style: TextStyle(fontSize: 12),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
                const SizedBox(height: 4),
                if (signal == 'kill')
                  const _DangerNote(
                    text: 'SIGKILL 立即终止进程,未保存的数据将直接丢失,请谨慎使用',
                    strong: true,
                  )
                else
                  const SizedBox(height: 4),
                const SizedBox(height: 10),
                const _DangerNote(text: '结束系统关键进程可能导致服务不可用'),
                const SizedBox(height: 16),
                Row(
                  children: [
                    Expanded(
                      child: OutlinedButton(
                        onPressed: killing
                            ? null
                            : () => Navigator.of(killCtx).pop(),
                        style: OutlinedButton.styleFrom(
                          foregroundColor: context.panel.textMuted,
                          side: BorderSide(color: context.panel.cardBorder),
                          minimumSize: const Size.fromHeight(44),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(12),
                          ),
                        ),
                        child: const Text('取消'),
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: FilledButton(
                        onPressed: killing
                            ? null
                            : () async {
                                setSheetState(() => killing = true);
                                try {
                                  await ref
                                      .read(apiClientProvider)
                                      .post<dynamic>(
                                        '/processes/${p.pid}/kill',
                                        body: {'signal': signal},
                                      );
                                  if (killCtx.mounted) {
                                    Navigator.of(killCtx).pop();
                                  }
                                  if (detailCtx.mounted) {
                                    Navigator.of(detailCtx).pop();
                                  }
                                  if (!mounted) return;
                                  _snack('已发送结束信号');
                                  _load(silent: true);
                                } catch (e) {
                                  if (killCtx.mounted) {
                                    setSheetState(() => killing = false);
                                  }
                                  _snack(
                                    e is ApiError ? e.message : e.toString(),
                                    error: true,
                                  );
                                }
                              },
                        style: FilledButton.styleFrom(
                          backgroundColor: context.panel.error,
                          foregroundColor: Colors.white,
                          disabledBackgroundColor: context.panel.error.withValues(
                            alpha: 0.5,
                          ),
                          minimumSize: const Size.fromHeight(44),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(12),
                          ),
                        ),
                        child: killing
                            ? const SizedBox(
                                width: 18,
                                height: 18,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2,
                                  color: Colors.white,
                                ),
                              )
                            : const Text('结束进程'),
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
  }
}

/// 进程状态 chip(视觉随 StatusChip:圆点 + 文字;色复用既有语义色)。
class _StatusPill extends StatelessWidget {
  const _StatusPill({required this.status});

  final String status;

  @override
  Widget build(BuildContext context) {
    final Color color;
    switch (status) {
      case 'running':
        color = context.panel.success;
      case 'zombie':
        color = context.panel.error;
      case 'wait':
        color = context.panel.pending;
      default:
        color = context.panel.stopped;
    }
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
          Text(
            processStatusLabel(status),
            style: TextStyle(fontSize: 12, height: 1.3, color: color),
          ),
        ],
      ),
    );
  }
}

/// 危险提示条(视觉随 WarnBar,红色系)。
class _DangerNote extends StatelessWidget {
  const _DangerNote({required this.text, this.strong = false});

  final String text;
  final bool strong;

  @override
  Widget build(BuildContext context) {
    final alpha = strong ? 0.2 : 0.12;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: context.panel.error.withValues(alpha: alpha),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: context.panel.error.withValues(alpha: 0.45)),
      ),
      child: Row(
        children: [
          Icon(
            Icons.warning_amber_rounded,
            size: 16,
            color: context.panel.error.withValues(alpha: strong ? 1 : 0.9),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              text,
              style: TextStyle(
                fontSize: 12.5,
                height: 1.4,
                color: context.panel.error,
                fontWeight: strong ? FontWeight.w600 : FontWeight.w400,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
