// Docker 集中主页纯函数模型(可单测):
// 容器状态分组、Compose 项目状态判定、Docker 相关任务类型集合、
// 创建容器(POST /apps mode=docker)请求体清洗。

/// GET /containers 的 state → 主页统计分组:
/// running→running;paused/restarting/dead→abnormal;
/// 其余(exited/created/removing/未知/空)→idle。
enum ContainerStateGroup { running, abnormal, idle }

ContainerStateGroup groupContainerState(String state) {
  switch (state) {
    case 'running':
      return ContainerStateGroup.running;
    case 'paused':
    case 'restarting':
    case 'dead':
      return ContainerStateGroup.abnormal;
    default:
      return ContainerStateGroup.idle;
  }
}

/// docker compose ls 的 status 形如 "running(2)" / "exited(1)":
/// 非空且(trim + 小写后)以 running 开头视为运行中。
bool composeStatusIsRunning(String? status) {
  if (status == null) return false;
  return status.trim().toLowerCase().startsWith('running');
}

/// Docker 主页「进行中」卡关注的任务类型
/// (镜像拉取 / 编排操作 / 应用安装,见 task_labels.dart)。
const Set<String> kDockerTaskTypes = {'image.pull', 'compose.op', 'app_install'};

int? _parsePort(String raw) {
  final n = int.tryParse(raw.trim());
  return (n != null && n >= 1 && n <= 65535) ? n : null;
}

/// 创建容器请求体清洗(不校验业务,只做清洗):
/// - name/image trim;description trim 后空则省略键;
/// - ports:host/container 均为 1-65535 整数且 protocol 为 tcp/udp 才保留,其余整行丢弃;
/// - volumes/env:任一侧 trim 为空整行丢弃,保留值一律 trim。
Map<String, Object?> buildCreateContainerPayload({
  required String name,
  String? description,
  required String image,
  required bool autoStart,
  required List<({String host, String container, String protocol})> ports,
  required List<({String host, String container})> volumes,
  required List<({String name, String value})> env,
}) {
  final portItems = <Map<String, Object?>>[];
  for (final p in ports) {
    final host = _parsePort(p.host);
    final container = _parsePort(p.container);
    if (host == null || container == null) continue;
    if (p.protocol != 'tcp' && p.protocol != 'udp') continue;
    portItems.add({'host': host, 'container': container, 'protocol': p.protocol});
  }

  final volumeItems = <Map<String, Object?>>[];
  for (final v in volumes) {
    final host = v.host.trim();
    final container = v.container.trim();
    if (host.isEmpty || container.isEmpty) continue;
    volumeItems.add({'host': host, 'container': container});
  }

  final envItems = <Map<String, Object?>>[];
  for (final e in env) {
    final key = e.name.trim();
    final value = e.value.trim();
    if (key.isEmpty || value.isEmpty) continue;
    envItems.add({'name': key, 'value': value});
  }

  final desc = (description ?? '').trim();
  return <String, Object?>{
    'name': name.trim(),
    if (desc.isNotEmpty) 'description': desc,
    'mode': 'docker',
    'image': image.trim(),
    'ports': portItems,
    'volumes': volumeItems,
    'env': envItems,
    'autoStart': autoStart,
  };
}
