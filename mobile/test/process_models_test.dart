import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/processes/processes_page.dart';

ProcessInfo _p({
  int pid = 0,
  int ppid = 0,
  String name = '',
  String user = '',
  String status = 'unknown',
  double cpuPercent = 0,
  double memPercent = 0,
  int memory = 0,
  int threads = 0,
  String startTime = '',
}) {
  // 走 fromMap 保证与线上解析路径一致
  return ProcessInfo.fromMap({
    'pid': pid,
    'ppid': ppid,
    'name': name,
    'user': user,
    'status': status,
    'cpuPercent': cpuPercent,
    'memPercent': memPercent,
    'memory': memory,
    'threads': threads,
    'startTime': startTime,
    'command': name,
  });
}

void main() {
  test('ProcessInfo.fromMap 完整字段:RFC3339 解析 startAt,值正确落位', () {
    final p = ProcessInfo.fromMap({
      'pid': 1234,
      'ppid': 1,
      'name': 'nginx',
      'user': 'www-data',
      'status': 'running',
      'cpuPercent': 3.5,
      'memPercent': 1.25,
      'memory': 1048576,
      'threads': 4,
      'startTime': '2026-10-20T08:30:00Z',
      'command': 'nginx: worker process',
    });
    expect(p.pid, 1234);
    expect(p.ppid, 1);
    expect(p.name, 'nginx');
    expect(p.user, 'www-data');
    expect(p.status, 'running');
    expect(p.cpuPercent, 3.5);
    expect(p.memPercent, 1.25);
    expect(p.memory, 1048576);
    expect(p.threads, 4);
    expect(p.startTime, '2026-10-20T08:30:00Z');
    expect(p.startAt, isNotNull);
    expect(p.startAt!.isUtc, isTrue);
    expect(p.startAt!.year, 2026);
  });

  test('ProcessInfo.fromMap 类型容错:num 整型/浮型互转 int/double', () {
    final p = ProcessInfo.fromMap({
      'pid': 12.0, // 浮点 pid → int
      'ppid': 1.5, // 截断为 1
      'cpuPercent': 5, // 整型 → double
      'memPercent': 0,
      'memory': 2048.0, // 浮点 → int
      'threads': 3.9,
    });
    expect(p.pid, 12);
    expect(p.ppid, 1);
    expect(p.cpuPercent, 5.0);
    expect(p.memPercent, 0.0);
    expect(p.memory, 2048);
    expect(p.threads, 3);
  });

  test('ProcessInfo.fromMap 空对象:全部落缺省(status=unknown,startAt=null)', () {
    final e = ProcessInfo.fromMap({});
    expect(e.pid, 0);
    expect(e.ppid, 0);
    expect(e.name, '');
    expect(e.user, '');
    expect(e.status, 'unknown');
    expect(e.cpuPercent, 0.0);
    expect(e.memPercent, 0.0);
    expect(e.memory, 0);
    expect(e.threads, 0);
    expect(e.startTime, '');
    expect(e.startAt, isNull);
  });

  test('startTime 非法串:原样保留,startAt 解析为 null', () {
    final p = _p(name: 'kthread', startTime: 'not-a-date');
    expect(p.startTime, 'not-a-date');
    expect(p.startAt, isNull);
  });

  test('状态中文映射:契约 8 态全覆盖,未知值回退原文', () {
    expect(processStatusLabel('running'), '运行中');
    expect(processStatusLabel('sleeping'), '睡眠中');
    expect(processStatusLabel('stop'), '已停止');
    expect(processStatusLabel('zombie'), '僵尸');
    expect(processStatusLabel('idle'), '空闲');
    expect(processStatusLabel('wait'), '等待');
    expect(processStatusLabel('dead'), '已死亡');
    expect(processStatusLabel('unknown'), '未知');
    expect(processStatusLabel('garbage'), 'garbage');
    expect(kProcessStatusLabels.length, 8);
  });

  test('compareProcesses:CPU 降序为默认方向,升序反转', () {
    final a = _p(pid: 1, cpuPercent: 3.5);
    final b = _p(pid: 2, cpuPercent: 1.2);
    expect(
      compareProcesses(a, b, ProcessSortField.cpu, false),
      lessThan(0),
    ); // 降序:a 在前
    expect(compareProcesses(a, b, ProcessSortField.cpu, true), greaterThan(0));
    expect(compareProcesses(b, a, ProcessSortField.cpu, false), greaterThan(0));
  });

  test('compareProcesses:pid / 内存字段排序', () {
    final a = _p(pid: 10, memory: 100);
    final b = _p(pid: 20, memory: 300);
    expect(compareProcesses(a, b, ProcessSortField.pid, true), lessThan(0));
    expect(compareProcesses(a, b, ProcessSortField.pid, false), greaterThan(0));
    expect(compareProcesses(a, b, ProcessSortField.mem, true), lessThan(0));
    expect(compareProcesses(a, b, ProcessSortField.mem, false), greaterThan(0));
  });

  test('compareProcesses:启动时间排序,空 startTime(解析失败)升序排最前', () {
    final a = _p(pid: 1, startTime: ''); // startAt null → -1
    final b = _p(pid: 2, startTime: '2026-10-20T08:30:00Z');
    final c = _p(pid: 3, startTime: '2026-10-20T09:30:00Z');
    expect(compareProcesses(a, b, ProcessSortField.start, true), lessThan(0));
    expect(
      compareProcesses(a, b, ProcessSortField.start, false),
      greaterThan(0),
    );
    expect(
      compareProcesses(b, c, ProcessSortField.start, true),
      lessThan(0),
    ); // 早的在前
    expect(
      compareProcesses(c, b, ProcessSortField.start, true),
      greaterThan(0),
    );
  });

  test('compareProcesses:主键同值时以 pid 决胜,保证稳定', () {
    final a = _p(pid: 5, cpuPercent: 2.0);
    final b = _p(pid: 9, cpuPercent: 2.0);
    expect(compareProcesses(a, b, ProcessSortField.cpu, true), lessThan(0));
    expect(compareProcesses(a, b, ProcessSortField.cpu, false), greaterThan(0));
  });

  test('formatBytes:B 级直出,KB/MB/GB/TB 换算,≥100 取整', () {
    expect(formatBytes(0), '0 B');
    expect(formatBytes(512), '512 B');
    expect(formatBytes(1024), '1.0 KB');
    expect(formatBytes(1536), '1.5 KB');
    expect(formatBytes(204800), '200 KB'); // ≥100 取整
    expect(formatBytes(1048576), '1.0 MB');
    expect(formatBytes(1073741824), '1.0 GB');
    expect(formatBytes(2 * 1024 * 1024 * 1024 * 1024), '2.0 TB');
    expect(formatBytes(1024 * 1024 * 1024 * 1024 * 4), '4.0 TB'); // 封顶 TB 单位
  });

  test('formatDateTime:两位补零的 yyyy-MM-dd HH:mm:ss', () {
    expect(
      formatDateTime(DateTime(2026, 10, 20, 8, 5, 3)),
      '2026-10-20 08:05:03',
    );
    expect(
      formatDateTime(DateTime(2026, 1, 2, 13, 40, 55)),
      '2026-01-02 13:40:55',
    );
  });
}
