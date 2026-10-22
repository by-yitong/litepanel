import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
// hide:进程页自带顶层 formatBytes(本地简版),避免与本页用的 core/utils 版本二义
import '../processes/processes_page.dart' hide formatBytes;

/// 资源管理页(admin):运行状态(总览/CPU/内存/网络/GPU)+ 进程管理。
/// 对齐 fnOS:底部两个平级模式 tab,进程管理是其中之一(原独立进程页入口
/// 已从应用池下线,由此页承载)。数据走 GET /system/resources,2s 轮询;
/// 网络与磁盘速率为两次采样差分;历史序列自绘折线(上限 180 点)。
class ResourcesPage extends ConsumerStatefulWidget {
  const ResourcesPage({super.key});

  @override
  ConsumerState<ResourcesPage> createState() => _ResourcesPageState();
}

class _ResourcesPageState extends ConsumerState<ResourcesPage> {
  int _mode = 0; // 0 运行状态 / 1 进程管理

  @override
  Widget build(BuildContext context) {
    // 非 admin 直接打开(理论上入口已过滤,兜底)
    if (!ref.watch(isAdminProvider)) {
      return Scaffold(
        appBar: AppBar(title: const Text('资源管理')),
        body: Center(
          child: Text('需要管理员权限',
              style: TextStyle(fontSize: 14, color: context.panel.textMuted)),
        ),
      );
    }
    return Scaffold(
      backgroundColor: context.panel.bg,
      bottomNavigationBar: _ModeBar(
        mode: _mode,
        onChanged: (m) => setState(() => _mode = m),
      ),
      // IndexedStack 保活两个子树:切到进程管理后运行状态仍在采集
      body: IndexedStack(
        index: _mode,
        children: const [_StatusPane(), ProcessesPage()],
      ),
    );
  }
}

// --------------------------------------------------------------- 模式切换栏

/// 页面底部自绘双 tab 栏(非 NavigationBar,规避其主题高度/指示器样式)。
class _ModeBar extends StatelessWidget {
  const _ModeBar({required this.mode, required this.onChanged});

  final int mode;
  final ValueChanged<int> onChanged;

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      top: false,
      child: Container(
        height: 64,
        decoration: BoxDecoration(
          color: context.panel.bg,
          border: Border(top: BorderSide(color: context.panel.cardBorder)),
        ),
        child: Row(
          children: [
            Expanded(
              child: _ModeBarItem(
                selected: mode == 0,
                icon: Icons.query_stats_outlined,
                selectedIcon: Icons.query_stats_rounded,
                label: '运行状态',
                onTap: () => onChanged(0),
              ),
            ),
            Expanded(
              child: _ModeBarItem(
                selected: mode == 1,
                icon: Icons.layers_outlined,
                selectedIcon: Icons.layers_rounded,
                label: '进程管理',
                onTap: () => onChanged(1),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ModeBarItem extends StatelessWidget {
  const _ModeBarItem({
    required this.selected,
    required this.icon,
    required this.selectedIcon,
    required this.label,
    required this.onTap,
  });

  final bool selected;
  final IconData icon;
  final IconData selectedIcon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final color = selected ? context.panel.primary : context.panel.textMuted;
    return InkWell(
      onTap: onTap,
      child: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Icon(selected ? selectedIcon : icon, size: 24, color: color),
          const SizedBox(height: 10),
          Text(label,
              style: TextStyle(fontSize: 11, color: color),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
        ],
      ),
    );
  }
}

// --------------------------------------------------------------- 契约模型

class _Cpu {
  _Cpu._(Map<String, dynamic> d)
      : model = d['model'] as String? ?? '--',
        cores = (d['cores'] as num?)?.toInt() ?? 0,
        threads = (d['threads'] as num?)?.toInt() ?? 0,
        percent = (d['percent'] as num?)?.toDouble() ?? 0,
        user = (d['user'] as num?)?.toDouble() ?? 0,
        system = (d['system'] as num?)?.toDouble() ?? 0,
        iowait = (d['iowait'] as num?)?.toDouble() ?? 0,
        load1 = (d['load1'] as num?)?.toDouble() ?? 0,
        load5 = (d['load5'] as num?)?.toDouble() ?? 0,
        load15 = (d['load15'] as num?)?.toDouble() ?? 0,
        tempC = (d['tempC'] as num?)?.toDouble(); // 契约 *float64,可为 null

  final String model;
  final int cores;
  final int threads;
  final double percent;
  final double user;
  final double system;
  final double iowait;
  final double load1;
  final double load5;
  final double load15;
  final double? tempC;
}

class _Mem {
  _Mem._(Map<String, dynamic> d)
      : total = (d['total'] as num?)?.toInt() ?? 0,
        used = (d['used'] as num?)?.toInt() ?? 0,
        available = (d['available'] as num?)?.toInt() ?? 0,
        percent = (d['percent'] as num?)?.toDouble() ?? 0,
        swapTotal = (d['swapTotal'] as num?)?.toInt() ?? 0,
        swapUsed = (d['swapUsed'] as num?)?.toInt() ?? 0;

  final int total;
  final int used;
  final int available;
  final double percent;
  final int swapTotal;
  final int swapUsed;
}

class _Disk {
  _Disk._(Map<String, dynamic> d)
      : mount = d['mount'] as String? ?? '--',
        total = (d['total'] as num?)?.toInt() ?? 0,
        used = (d['used'] as num?)?.toInt() ?? 0,
        percent = (d['percent'] as num?)?.toDouble() ?? 0,
        readBytes = (d['readBytes'] as num?)?.toInt() ?? 0,
        writeBytes = (d['writeBytes'] as num?)?.toInt() ?? 0;

  final String mount;
  final int total;
  final int used;
  final double percent;
  final int readBytes; // 累计值,速率由前端差分
  final int writeBytes;
}

class _Gpu {
  _Gpu._(Map<String, dynamic> d)
      : name = d['name'] as String? ?? '--',
        utilPercent = (d['utilPercent'] as num?)?.toDouble() ?? 0,
        // 契约单位 MiB(nvidia-smi nounits 原值),转字节供 formatBytes
        memUsed = ((d['memUsed'] as num?)?.toInt() ?? 0) * 1024 * 1024,
        memTotal = ((d['memTotal'] as num?)?.toInt() ?? 0) * 1024 * 1024,
        tempC = (d['tempC'] as num?)?.toDouble(); // 契约 *float64,可为 null

  final String name;
  final double utilPercent;
  final int memUsed;
  final int memTotal;
  final double? tempC;
}

class _Res {
  _Res._(Map<String, dynamic> d)
      : uptime = (d['uptime'] as num?)?.toInt() ?? 0,
        cpu = _Cpu._((d['cpu'] as Map?)?.cast<String, dynamic>() ?? const {}),
        mem = _Mem._((d['mem'] as Map?)?.cast<String, dynamic>() ?? const {}),
        disks = [
          for (final e in (d['disks'] as List? ?? const []))
            if (e is Map) _Disk._(e.cast<String, dynamic>()),
        ],
        rxTotal = (d['net']?['rxTotal'] as num?)?.toInt() ?? 0,
        txTotal = (d['net']?['txTotal'] as num?)?.toInt() ?? 0,
        gpus = [
          for (final e in (d['gpus'] as List? ?? const []))
            if (e is Map) _Gpu._(e.cast<String, dynamic>()),
        ];

  final int uptime;
  final _Cpu cpu;
  final _Mem mem;
  final List<_Disk> disks;
  final int rxTotal; // 累计值,速率由前端差分
  final int txTotal;
  final List<_Gpu> gpus; // 可能为空数组
}

// --------------------------------------------------------------- 运行状态子树

class _StatusPane extends ConsumerStatefulWidget {
  const _StatusPane();

  @override
  ConsumerState<_StatusPane> createState() => _StatusPaneState();
}

class _StatusPaneState extends ConsumerState<_StatusPane> {
  static const _interval = Duration(seconds: 2);
  static const _histCap = 180; // 历史序列上限(点)

  Timer? _timer;
  _Res? _data;
  bool _loading = true;
  String? _error;

  // 历史序列(折线图数据源)
  final List<double> _cpuHist = [];
  final List<double> _memHist = [];
  final List<double> _downHist = []; // B/s
  final List<double> _upHist = []; // B/s

  // 差分基准:上一帧累计值与采样时刻
  int? _prevRx;
  int? _prevTx;
  int? _prevRead;
  int? _prevWrite;
  DateTime? _prevAt;
  String? _downRate; // null → 首帧显示 --
  String? _upRate;
  String? _readRate;
  String? _writeRate;

  @override
  void initState() {
    super.initState();
    _fetch();
    _timer = Timer.periodic(_interval, (_) => _fetch());
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  void _push(List<double> hist, double v) {
    hist.add(v);
    if (hist.length > _histCap) hist.removeAt(0);
  }

  Future<void> _fetch() async {
    final at = DateTime.now();
    try {
      final d = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
            '/system/resources',
          );
      if (!mounted) return;
      final r = _Res._(d);
      final prevAt = _prevAt;
      if (_prevRx != null &&
          _prevTx != null &&
          _prevRead != null &&
          _prevWrite != null &&
          prevAt != null) {
        final dt = at.difference(prevAt).inMilliseconds / 1000;
        if (dt > 0) {
          final down = ((r.rxTotal - _prevRx!) / dt).round().clamp(0, 1 << 40);
          final up = ((r.txTotal - _prevTx!) / dt).round().clamp(0, 1 << 40);
          final read =
              ((r.disks.fold<int>(0, (a, x) => a + x.readBytes) - _prevRead!) /
                      dt)
                  .round()
                  .clamp(0, 1 << 40);
          final write =
              ((r.disks.fold<int>(0, (a, x) => a + x.writeBytes) - _prevWrite!) /
                      dt)
                  .round()
                  .clamp(0, 1 << 40);
          _downRate = byteRate(down);
          _upRate = byteRate(up);
          _readRate = byteRate(read);
          _writeRate = byteRate(write);
          _push(_downHist, down.toDouble());
          _push(_upHist, up.toDouble());
        }
      }
      _prevRx = r.rxTotal;
      _prevTx = r.txTotal;
      _prevRead = r.disks.fold<int>(0, (a, x) => a + x.readBytes);
      _prevWrite = r.disks.fold<int>(0, (a, x) => a + x.writeBytes);
      _prevAt = at;
      _push(_cpuHist, r.cpu.percent);
      _push(_memHist, r.mem.percent);
      setState(() {
        _data = r;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : '采样失败';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('资源管理')),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _data == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null && _data == null) {
      return ErrorRetry(message: _error!, onRetry: _fetch);
    }
    return DefaultTabController(
      length: 5,
      child: Column(
        children: [
          TabBar(
            isScrollable: false,
            dividerColor: Colors.transparent,
            indicator: const BoxDecoration(color: Colors.transparent),
            labelColor: context.panel.primary,
            unselectedLabelColor: context.panel.textMuted,
            tabs: const [
              Tab(text: '总览'),
              Tab(text: 'CPU'),
              Tab(text: '内存'),
              Tab(text: '网络'),
              Tab(text: 'GPU'),
            ],
          ),
          Expanded(
            child: TabBarView(
              children: [
                _OverviewTab(
                  data: _data,
                  downRate: _downRate,
                  upRate: _upRate,
                  readRate: _readRate,
                  writeRate: _writeRate,
                ),
                _CpuTab(data: _data, hist: _cpuHist),
                _MemTab(data: _data, hist: _memHist),
                _NetTab(
                  data: _data,
                  downHist: _downHist,
                  upHist: _upHist,
                  downRate: _downRate,
                  upRate: _upRate,
                ),
                _GpuTab(data: _data),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

// --------------------------------------------------------------- 总览 tab

class _OverviewTab extends StatelessWidget {
  const _OverviewTab({
    required this.data,
    required this.downRate,
    required this.upRate,
    required this.readRate,
    required this.writeRate,
  });

  final _Res? data;
  final String? downRate;
  final String? upRate;
  final String? readRate;
  final String? writeRate;

  @override
  Widget build(BuildContext context) {
    final r = data;
    if (r == null) return const SizedBox.shrink();
    final ringSize = (MediaQuery.of(context).size.width - 32 - 32 - 24) / 3;
    final gpu = r.gpus.isNotEmpty ? r.gpus.first : null;
    String? temp(double? t) => t == null ? null : '${t.round()}°C';

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        PanelCard(
          child: Row(
            children: [
              Expanded(
                child: Text('本次运行时间',
                    style:
                        TextStyle(fontSize: 12, color: context.panel.textMuted)),
              ),
              Text(formatDuration(r.uptime),
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 14, weight: FontWeight.w600)),
            ],
          ),
        ),
        const SizedBox(height: 12),
        PanelCard(
          child: Column(
            children: [
              Row(
                children: [
                  _ring(context, 'CPU', r.cpu.percent, ringSize),
                  const SizedBox(width: 12),
                  _ring(context, '内存', r.mem.percent, ringSize,
                      center: formatBytes(r.mem.used)),
                  const SizedBox(width: 12),
                  _ring(context, 'GPU', gpu?.utilPercent ?? 0, ringSize),
                ],
              ),
              const SizedBox(height: 12),
              Row(
                children: [
                  Expanded(
                    child: StatMiniCard(title: '网络', lines: [
                      ('↑', upRate ?? '--'),
                      ('↓', downRate ?? '--'),
                    ]),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: StatMiniCard(title: '硬盘', lines: [
                      ('读', readRate ?? '--'),
                      ('写', writeRate ?? '--'),
                    ]),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: StatMiniCard(title: '温度', lines: [
                      ('CPU', temp(r.cpu.tempC) ?? '--'),
                      ('GPU', temp(gpu?.tempC) ?? '--'),
                    ]),
                  ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        SectionTitle(icon: Icons.storage_outlined, title: '磁盘'),
        const SizedBox(height: 12),
        for (final d in r.disks) ...[
          PanelCard(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
            child: Row(
              children: [
                Icon(Icons.storage_outlined,
                    size: 20, color: context.panel.textMuted),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(d.mount,
                          style: const TextStyle(fontSize: 14),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis),
                      const SizedBox(height: 2),
                      Text(
                        '${formatBytes(d.used)} / ${formatBytes(d.total)} · ${d.percent}%',
                        style: TextStyle(
                            fontSize: 11, color: context.panel.textMuted),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 10),
                RingProgress(
                  percent: d.percent,
                  centerLabel: '${d.percent.round()}%',
                  size: 36,
                ),
              ],
            ),
          ),
          const SizedBox(height: 8),
        ],
      ],
    );
  }

  Widget _ring(BuildContext context, String label, double percent, double size, {String? center}) {
    return Column(
      children: [
        RingProgress(
          percent: percent,
          centerLabel: center ?? '${percent.round()}%',
          size: size,
        ),
        const SizedBox(height: 6),
        Text(label,
            style:
                TextStyle(fontSize: 12, color: context.panel.textMuted)),
      ],
    );
  }
}

// --------------------------------------------------------------- CPU tab

class _CpuTab extends StatelessWidget {
  const _CpuTab({required this.data, required this.hist});

  final _Res? data;
  final List<double> hist;

  @override
  Widget build(BuildContext context) {
    final r = data;
    if (r == null) return const SizedBox.shrink();
    final c = r.cpu;
    final t = c.tempC;

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        PanelCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text('CPU',
                  style:
                      TextStyle(fontSize: 14, fontWeight: FontWeight.w600)),
              const SizedBox(height: 4),
              Text(c.model,
                  style: TextStyle(
                      fontSize: 11, color: context.panel.textMuted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
              const SizedBox(height: 2),
              Text('${c.cores} 核 | ${c.threads} 线程',
                  style: TextStyle(
                      fontSize: 12, color: context.panel.textMuted)),
              const SizedBox(height: 12),
              SizedBox(
                height: 160,
                width: double.infinity,
                child: _HistoryChart(
                  series: [(data: hist, color: context.panel.primary)],
                  maxY: 100,
                  fill: true,
                ),
              ),
              const SizedBox(height: 16),
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text('${c.percent.toStringAsFixed(1)}%',
                          style: monoStyle(
                              fontSize: 26,
                              color: context.panel.primary,
                              weight: FontWeight.w600)),
                      const SizedBox(height: 2),
                      Text('利用率',
                          style: TextStyle(
                              fontSize: 11, color: context.panel.textMuted)),
                    ],
                  ),
                  const Spacer(),
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      _kv(context, '用户', '${c.user.toStringAsFixed(1)}%'),
                      _kv(context, '系统', '${c.system.toStringAsFixed(1)}%'),
                      _kv(context, 'I/O等待', '${c.iowait.toStringAsFixed(1)}%'),
                    ],
                  ),
                  const Spacer(),
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text('CPU 温度',
                          style: TextStyle(
                              fontSize: 11, color: context.panel.textMuted)),
                      const SizedBox(height: 2),
                      Text(t == null ? '--' : '${t.round()}°C',
                          style: monoStyle(color: context.panel.textPrimary, fontSize: 14)),
                    ],
                  ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),
        PanelCard(
          child: Row(
            children: [
              Expanded(child: _load(context, c.load1, '/1分钟')),
              Expanded(child: _load(context, c.load5, '/5分钟')),
              Expanded(child: _load(context, c.load15, '/15分钟')),
            ],
          ),
        ),
      ],
    );
  }

  Widget _kv(BuildContext context, String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 1),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(label,
              style: TextStyle(
                  fontSize: 11, color: context.panel.textMuted)),
          const SizedBox(width: 6),
          Text(value, style: monoStyle(color: context.panel.textPrimary, fontSize: 13)),
        ],
      ),
    );
  }

  Widget _load(BuildContext context, double v, String label) {
    return Column(
      children: [
        Text(v.toStringAsFixed(2), style: monoStyle(color: context.panel.textPrimary, fontSize: 16)),
        const SizedBox(height: 2),
        Text(label,
            style:
                TextStyle(fontSize: 11, color: context.panel.textMuted)),
      ],
    );
  }
}

// --------------------------------------------------------------- 内存 tab

class _MemTab extends StatelessWidget {
  const _MemTab({required this.data, required this.hist});

  final _Res? data;
  final List<double> hist;

  @override
  Widget build(BuildContext context) {
    final r = data;
    if (r == null) return const SizedBox.shrink();
    final m = r.mem;

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        PanelCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text('内存',
                  style:
                      TextStyle(fontSize: 14, fontWeight: FontWeight.w600)),
              const SizedBox(height: 12),
              SizedBox(
                height: 160,
                width: double.infinity,
                child: _HistoryChart(
                  series: [(data: hist, color: context.panel.primary)],
                  maxY: 100,
                  fill: true,
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),
        Row(
          children: [
            Expanded(
              child: StatMiniCard(title: '内存', lines: [
                ('已用', formatBytes(m.used)),
                ('可用', formatBytes(m.available)),
                ('总量', formatBytes(m.total)),
              ]),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: StatMiniCard(title: '交换', lines: [
                ('已用', formatBytes(m.swapUsed)),
                ('总量', formatBytes(m.swapTotal)),
              ]),
            ),
          ],
        ),
      ],
    );
  }
}

// --------------------------------------------------------------- 网络 tab

class _NetTab extends StatelessWidget {
  const _NetTab({
    required this.data,
    required this.downHist,
    required this.upHist,
    required this.downRate,
    required this.upRate,
  });

  final _Res? data;
  final List<double> downHist;
  final List<double> upHist;
  final String? downRate;
  final String? upRate;

  @override
  Widget build(BuildContext context) {
    final r = data;
    if (r == null) return const SizedBox.shrink();

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        PanelCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  _legend(context, context.panel.primary, '↓下行'),
                  const SizedBox(width: 16),
                  _legend(context, const Color(0xFF14B8A6), '↑上行'),
                ],
              ),
              const SizedBox(height: 12),
              SizedBox(
                height: 160,
                width: double.infinity,
                child: _HistoryChart(
                  series: [
                    (data: downHist, color: context.panel.primary),
                    (data: upHist, color: const Color(0xFF14B8A6)),
                  ],
                  fill: false, // 速率量纲不定,纵轴自动缩放
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),
        Row(
          children: [
            Expanded(
              child: StatMiniCard(title: '当前速率', lines: [
                ('↓', downRate ?? '--'),
                ('↑', upRate ?? '--'),
              ]),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: StatMiniCard(title: '累计', lines: [
                ('接收', formatBytes(r.rxTotal)),
                ('发送', formatBytes(r.txTotal)),
              ]),
            ),
          ],
        ),
      ],
    );
  }

  Widget _legend(BuildContext context, Color color, String label) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          width: 10,
          height: 10,
          decoration: BoxDecoration(
            color: color,
            borderRadius: BorderRadius.circular(3),
          ),
        ),
        const SizedBox(width: 6),
        Text(label,
            style:
                TextStyle(fontSize: 11, color: context.panel.textMuted)),
      ],
    );
  }
}

// --------------------------------------------------------------- GPU tab

class _GpuTab extends StatelessWidget {
  const _GpuTab({required this.data});

  final _Res? data;

  @override
  Widget build(BuildContext context) {
    final r = data;
    if (r == null) return const SizedBox.shrink();
    if (r.gpus.isEmpty) {
      return const Center(child: EmptyState(text: '未检测到 GPU'));
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        for (final g in r.gpus) ...[
          PanelCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(g.name,
                    style: const TextStyle(
                        fontSize: 14, fontWeight: FontWeight.w600),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
                const SizedBox(height: 12),
                Row(
                  children: [
                    RingProgress(
                      percent: g.utilPercent,
                      centerLabel: '${g.utilPercent.round()}%',
                      size: 64,
                    ),
                    const SizedBox(width: 16),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '显存 ${formatBytes(g.memUsed)} / ${formatBytes(g.memTotal)}',
                            style: const TextStyle(fontSize: 13),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          const SizedBox(height: 6),
                          Text(
                            '温度 ${g.tempC == null ? '--' : '${g.tempC!.round()}°C'}',
                            style: TextStyle(
                                fontSize: 13, color: context.panel.textMuted),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
        ],
      ],
    );
  }
}

// --------------------------------------------------------------- 自绘折线图

/// 历史序列折线图(CustomPainter 自绘,不引入图表依赖):
/// 0..maxY 纵轴,4 条网格横线(25/50/75/100%),折线 2px + 右端小圆点;
/// [fill] 时首条序列底部淡填充 primary 8%。maxY 缺省取全体点最大值(≥1)。
class _HistoryChart extends StatelessWidget {
  const _HistoryChart({required this.series, this.maxY, this.fill = false});

  final List<({List<double> data, Color color})> series;
  final double? maxY;
  final bool fill;

  @override
  Widget build(BuildContext context) {
    return CustomPaint(
      size: Size.infinite,
      painter: _HistoryChartPainter(
        series: series,
        maxY: maxY,
        fill: fill,
        gridColor: context.panel.cardBorder,
        accent: context.panel.primary,
      ),
    );
  }
}

class _HistoryChartPainter extends CustomPainter {
  _HistoryChartPainter({
    required this.series,
    required this.maxY,
    required this.fill,
    required this.gridColor,
    required this.accent,
  });

  final List<({List<double> data, Color color})> series;
  final double? maxY;
  final bool fill;
  final Color gridColor;
  final Color accent;

  @override
  void paint(Canvas canvas, Size size) {
    final grid = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1
      ..color = gridColor;
    for (final f in const [0.25, 0.5, 0.75, 1.0]) {
      final y = size.height * (1 - f);
      canvas.drawLine(Offset(0, y), Offset(size.width, y), grid);
    }

    var peak = maxY ?? 0.0;
    if (maxY == null) {
      for (final s in series) {
        for (final v in s.data) {
          if (v > peak) peak = v;
        }
      }
      if (peak < 1) peak = 1;
    }

    for (var i = 0; i < series.length; i++) {
      final pts = series[i].data;
      final color = series[i].color;
      if (pts.isEmpty) continue;
      final n = pts.length;
      double xAt(int idx) => n <= 1 ? 0 : size.width * idx / (n - 1);
      double yAt(double v) =>
          size.height - (v / peak * size.height).clamp(0.0, size.height);

      final path = Path();
      for (var j = 0; j < n; j++) {
        final p = Offset(xAt(j), yAt(pts[j]));
        if (j == 0) {
          path.moveTo(p.dx, p.dy);
        } else {
          path.lineTo(p.dx, p.dy);
        }
      }
      if (fill && i == 0 && n >= 2) {
        final area = Path.from(path)
          ..lineTo(xAt(n - 1), size.height)
          ..lineTo(xAt(0), size.height)
          ..close();
        canvas.drawPath(
            area, Paint()..color = accent.withValues(alpha: 0.08));
      }
      canvas.drawPath(
        path,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2
          ..strokeCap = StrokeCap.round
          ..strokeJoin = StrokeJoin.round
          ..color = color,
      );
      // 右端小圆点
      final last = Offset(xAt(n - 1), yAt(pts.last));
      canvas.drawCircle(last, 3, Paint()..color = color);
    }
  }

  @override
  bool shouldRepaint(_HistoryChartPainter oldDelegate) =>
      oldDelegate.series != series ||
      oldDelegate.maxY != maxY ||
      oldDelegate.fill != fill ||
      oldDelegate.gridColor != gridColor ||
      oldDelegate.accent != accent;
}
