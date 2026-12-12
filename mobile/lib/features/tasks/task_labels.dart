// 任务类型/目标类型中文映射(tasks_page 与 task_detail_page 共用)。

/// Task.type → 中文(api.md 状态枚举 + v0.2 cron)。
String taskTypeLabel(String type) {
  const map = {
    'app_install': '应用安装',
    'app_uninstall': '应用卸载',
    'runtime_install': '运行环境安装',
    'runtime_uninstall': '运行环境卸载',
    'dependency': '依赖安装',
    'component_install': '组件安装',
    'cron': '计划任务',
    'sysapp_install': '系统应用安装',
    'sysapp_uninstall': '系统应用卸载',
    'image.pull': '拉取镜像',
    'compose.op': '编排操作',
  };
  return map[type] ?? type;
}

/// Task.targetType → 中文(可为 null/空)。
String taskTargetTypeLabel(String? type) {
  const map = {
    'app': '应用',
    'runtime': '运行环境',
    'component': '组件',
    'cron': '计划任务',
    'image': '镜像',
    'compose': '编排',
    'container': '容器',
  };
  if (type == null || type.isEmpty) return '--';
  return map[type] ?? type;
}
