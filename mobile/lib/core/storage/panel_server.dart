// 多服务器模型与纯函数(可单测):规范化、id 生成、条目增删、旧版单服务器迁移合成。
// 存储落盘见 AppStore(servers 列表存 litepanel_prefs.json,token 按 `token_<id>` 存 secure_storage)。

/// 面板服务器条目。url 为唯一键(规范化后比较),id 由 url 派生。
class PanelServer {
  const PanelServer({
    required this.id,
    required this.name,
    required this.url,
    this.username,
    this.role,
    this.remark,
    required this.addedAt,
  });

  final String id;
  final String name;
  final String url;
  final String? username;
  final String? role;
  final String? remark; // 用户自定义备注(可空,空串视同无)
  final String addedAt; // ISO8601

  PanelServer copyWith({String? name, String? username, String? role, String? remark}) {
    return PanelServer(
      id: id,
      name: name ?? this.name,
      url: url,
      username: username ?? this.username,
      role: role ?? this.role,
      remark: remark ?? this.remark,
      addedAt: addedAt,
    );
  }

  Map<String, Object?> toJson() => {
        'id': id,
        'name': name,
        'url': url,
        if (username != null) 'username': username,
        if (role != null) 'role': role,
        if (remark != null) 'remark': remark,
        'addedAt': addedAt,
      };

  factory PanelServer.fromJson(Map<String, Object?> json) {
    final url = normalizeServerUrl((json['url'] as String?) ?? '');
    return PanelServer(
      id: (json['id'] as String?) ?? serverIdFromUrl(url),
      name: (json['name'] as String?) ?? hostOfUrl(url),
      url: url,
      username: json['username'] as String?,
      role: json['role'] as String?,
      remark: json['remark'] as String?,
      addedAt: (json['addedAt'] as String?) ?? '',
    );
  }
}

/// 规范化服务器地址:trim → 去尾 / → 无 scheme 补 http://(与登录页 _normalize 一致)。
String normalizeServerUrl(String raw) {
  var v = raw.trim();
  while (v.endsWith('/')) {
    v = v.substring(0, v.length - 1);
  }
  if (v.isNotEmpty && !v.contains('://')) {
    v = 'http://$v';
  }
  return v;
}

String hostOfUrl(String url) {
  final host = Uri.tryParse(url)?.host;
  if (host == null || host.isEmpty) return url;
  return host;
}

/// url 派生的稳定 id(FNV-1a 32 位 hex,免 crypto 依赖)。
/// 同一规范化 url 恒得同一 id;少量服务器场景碰撞概率可忽略。
String serverIdFromUrl(String url) {
  var h = 0x811c9dc5;
  for (final cu in url.codeUnits) {
    h ^= cu;
    h = (h * 0x01000193) & 0xFFFFFFFF;
  }
  return h.toRadixString(16).padLeft(8, '0');
}

String _defaultName(String url) => hostOfUrl(url);

/// 新增/更新:url 相同视为同一台(沿用旧 id 与 addedAt,更新其余字段)。
List<PanelServer> upsertServerList(List<PanelServer> servers, PanelServer incoming) {
  final i = servers.indexWhere((s) => s.url == incoming.url);
  if (i < 0) return [...servers, incoming];
  final old = servers[i];
  final merged = incoming.copyWith(
    name: incoming.name.isNotEmpty ? incoming.name : old.name,
    username: incoming.username ?? old.username,
    role: incoming.role ?? old.role,
    remark: incoming.remark ?? old.remark,
  );
  final next = [...servers];
  next[i] = PanelServer(
    id: old.id,
    name: merged.name,
    url: old.url,
    username: merged.username,
    role: merged.role,
    remark: merged.remark,
    addedAt: old.addedAt,
  );
  return next;
}

/// 删除条目:若删的是活跃服务器,活跃位切到剩余第一台;删空则为 null。
({List<PanelServer> servers, String? activeId}) removeServerResult(
    List<PanelServer> servers, String id, String? activeId) {
  final next = servers.where((s) => s.id != id).toList();
  if (id != activeId) return (servers: next, activeId: activeId);
  return (servers: next, activeId: next.isEmpty ? null : next.first.id);
}

/// 旧版单服务器升级:serverUrl 非空时合成一条服务器条目(老用户无感迁移)。
PanelServer? synthesizeLegacyServer({
  required String? serverUrl,
  String? username,
  String? role,
  String? name,
  DateTime? now,
}) {
  final url = normalizeServerUrl(serverUrl ?? '');
  if (url.isEmpty) return null;
  return PanelServer(
    id: serverIdFromUrl(url),
    name: (name != null && name.isNotEmpty) ? name : _defaultName(url),
    url: url,
    username: username,
    role: role,
    addedAt: (now ?? DateTime.now()).toIso8601String(),
  );
}

/// 从 JSON 仓恢复 servers 列表,容忍脏数据(非列表/缺字段条目跳过)。
List<PanelServer> parseServers(Object? raw) {
  if (raw is! List) return const [];
  final out = <PanelServer>[];
  for (final e in raw) {
    if (e is! Map) continue;
    try {
      final s = PanelServer.fromJson(e.cast<String, Object?>());
      if (s.url.isNotEmpty) out.add(s);
    } catch (_) {
      // 单条损坏不影响其余条目
    }
  }
  return out;
}

// --------------------------------------------------------------- 服务器指标

/// 服务器指标快照(GET /dashboard/overview 的精简视图,字段解析与首页 _Overview 同源)。
class ServerMetrics {
  const ServerMetrics({
    required this.cpuPercent,
    required this.memPercent,
    required this.memUsed,
    required this.memTotal,
    required this.diskPercent,
    required this.load1,
    required this.uptime,
  });

  final double cpuPercent;
  final double memPercent;
  final int memUsed;
  final int memTotal;
  final double diskPercent;
  final double load1;
  final int uptime; // 秒
}

/// /dashboard/overview 的 data → [ServerMetrics](缺字段容错为 0;空对象由调用方判 null)。
ServerMetrics parseServerMetrics(Map<String, dynamic> d) {
  return ServerMetrics(
    cpuPercent: (d['cpu']?['percent'] as num?)?.toDouble() ?? 0,
    memPercent: (d['mem']?['percent'] as num?)?.toDouble() ?? 0,
    memUsed: (d['mem']?['used'] as num?)?.toInt() ?? 0,
    memTotal: (d['mem']?['total'] as num?)?.toInt() ?? 0,
    diskPercent: (d['disk']?['percent'] as num?)?.toDouble() ?? 0,
    load1: (d['load']?['load1'] as num?)?.toDouble() ?? 0,
    uptime: (d['uptime'] as num?)?.toInt() ?? 0,
  );
}

// --------------------------------------------------------------- 列表排序

/// 服务器列表排序模式(会话级,不持久化)。
enum ServerSortMode { added, name, cpu, mem, disk, uptime }

const kServerSortLabels = {
  ServerSortMode.added: '默认',
  ServerSortMode.name: '名称',
  ServerSortMode.cpu: 'CPU',
  ServerSortMode.mem: '内存',
  ServerSortMode.disk: '磁盘',
  ServerSortMode.uptime: '运行时长',
};

/// 排序(纯函数):added = 添加顺序原样;name = 名称升序(忽略大小写);
/// 指标项按值降序、无指标(缺 key 或值 null)排最后;同键保持原相对顺序(稳定)。
List<PanelServer> sortServers(
  List<PanelServer> servers,
  Map<String, ServerMetrics?> metrics,
  ServerSortMode mode,
) {
  if (mode == ServerSortMode.added) return List.of(servers);
  double? valueOf(String id) {
    final m = metrics[id];
    return switch (mode) {
      ServerSortMode.cpu => m?.cpuPercent,
      ServerSortMode.mem => m?.memPercent,
      ServerSortMode.disk => m?.diskPercent,
      ServerSortMode.uptime => m?.uptime.toDouble(),
      _ => null,
    };
  }

  // 带 index 装饰排序,保证稳定(Dart List.sort 不保证稳定)
  final decorated = [...servers.indexed];
  decorated.sort((a, b) {
    final (ai, sa) = a;
    final (bi, sb) = b;
    if (mode == ServerSortMode.name) {
      final c = sa.name.toLowerCase().compareTo(sb.name.toLowerCase());
      return c != 0 ? c : ai.compareTo(bi);
    }
    final va = valueOf(sa.id);
    final vb = valueOf(sb.id);
    if (va == null && vb == null) return ai.compareTo(bi);
    if (va == null) return 1; // 无指标排最后
    if (vb == null) return -1;
    final c = vb.compareTo(va); // 降序
    return c != 0 ? c : ai.compareTo(bi);
  });
  return decorated.map((e) => e.$2).toList();
}
