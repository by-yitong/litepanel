/// 计划任务数据模型(结构对应 docs/api/cron.md)。
library;

/// CronJob 列表项(列表接口附加服务端计算的 nextRunAt)。
class CronJob {
  const CronJob({
    required this.id,
    required this.name,
    required this.spec,
    required this.type,
    required this.command,
    required this.enabled,
    required this.lastStatus,
    this.lastRunAt,
    this.nextRunAt,
  });

  factory CronJob.fromMap(Map<String, dynamic> d) {
    return CronJob(
      id: (d['id'] as num?)?.toInt() ?? 0,
      name: d['name'] as String? ?? '',
      spec: d['spec'] as String? ?? '',
      type: d['type'] as String? ?? 'shell',
      command: d['command'] as String? ?? '',
      enabled: d['enabled'] as bool? ?? false,
      lastStatus: d['lastStatus'] as String? ?? '',
      lastRunAt: d['lastRunAt'] as String?,
      nextRunAt: d['nextRunAt'] as String?,
    );
  }

  final int id;
  final String name;
  final String spec;
  final String type; // shell | url
  final String command;
  final bool enabled;
  final String lastStatus; // '' | running | success | failed
  final String? lastRunAt;
  final String? nextRunAt; // 禁用时为 null
}

/// 执行历史记录(任务中心 Task 实体,按 targetType=cron 过滤)。
class CronRun {
  const CronRun({
    required this.id,
    required this.status,
    this.createdAt,
    this.startedAt,
    this.finishedAt,
  });

  factory CronRun.fromMap(Map<String, dynamic> d) {
    return CronRun(
      id: (d['id'] as num?)?.toInt() ?? 0,
      status: d['status'] as String? ?? 'unknown',
      createdAt: d['createdAt'] as String?,
      startedAt: d['startedAt'] as String?,
      finishedAt: d['finishedAt'] as String?,
    );
  }

  final int id;
  final String status;
  final String? createdAt;
  final String? startedAt;
  final String? finishedAt;
}
