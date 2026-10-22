/// PostgreSQL 管理数据模型(结构对应 docs/api/database-pg.md;服务器密码不回传)。
library;

/// 密码白名单校验(契约「安全规则」):非空、可打印 ASCII、且不含 ' " \。
String? pgPasswordValidator(String? v) {
  if (v == null || v.isEmpty) return '请输入密码';
  if (v.codeUnits.any((c) => c < 0x20 || c > 0x7E)) return '密码仅支持可打印 ASCII 字符';
  if (v.contains(RegExp(r'''['"\\]'''))) return '密码不能包含单引号、双引号或反斜杠';
  return null;
}

/// 服务器接入记录(kind:docker | remote | local)。
class PgServer {
  const PgServer({
    required this.id,
    required this.name,
    required this.kind,
    required this.host,
    required this.port,
    required this.containerName,
    required this.username,
    required this.remark,
  });

  factory PgServer.fromMap(Map<String, dynamic> d) {
    return PgServer(
      id: (d['id'] as num?)?.toInt() ?? 0,
      name: d['name'] as String? ?? '',
      kind: d['kind'] as String? ?? 'docker',
      host: d['host'] as String? ?? '',
      port: (d['port'] as num?)?.toInt() ?? 0,
      containerName: d['containerName'] as String? ?? '',
      username: d['username'] as String? ?? '',
      remark: d['remark'] as String? ?? '',
    );
  }

  final int id;
  final String name;
  final String kind; // docker | remote | local
  final String host;
  final int port;
  final String containerName;
  final String username;
  final String remark;

  /// kind 徽标文案。
  String get kindLabel => switch (kind) {
        'remote' => '远程',
        'local' => '本机',
        _ => 'Docker',
      };

  /// 列表副标题:remote → host:port;local → 127.0.0.1:port(0 视为默认 5432);docker → 容器名。
  String get subtitle => switch (kind) {
        'remote' => '$host:$port',
        'local' => '127.0.0.1:${port > 0 ? port : 5432}',
        _ => containerName,
      };
}

/// 库(v0.8 起附面板记账的每库专属账号凭据;历史库/无账号 → 空串)。
class PgDatabase {
  const PgDatabase({
    required this.name,
    required this.sizeMB,
    required this.encoding,
    required this.username,
    required this.password,
  });

  factory PgDatabase.fromMap(Map<String, dynamic> d) {
    return PgDatabase(
      name: d['name'] as String? ?? '',
      sizeMB: (d['sizeMB'] as num?)?.toDouble() ?? 0,
      encoding: d['encoding'] as String? ?? '',
      username: d['username'] as String? ?? '',
      password: d['password'] as String? ?? '',
    );
  }

  final String name;
  final double sizeMB;
  final String encoding;
  final String username;
  final String password;

  /// 是否有面板创建的专属账号(决定能否改密)。
  bool get hasAccount => username.isNotEmpty;
}

/// 连接测试结果(POST /db/pg/servers/:id/test → {ok, message, version};
/// ok=false 时 message 为失败原因,version 如 "16.2")。
class PgTestResult {
  const PgTestResult({
    required this.ok,
    required this.message,
    required this.version,
  });

  factory PgTestResult.fromMap(Map<String, dynamic> d) {
    return PgTestResult(
      ok: d['ok'] == true,
      message: d['message'] as String? ?? '',
      version: d['version'] as String? ?? '',
    );
  }

  final bool ok;
  final String message;
  final String version;
}

/// 连接信息(admin,含明文密码;dockerHost/externalHost 仅 local 时探测,否则 null)。
class PgConnInfo {
  const PgConnInfo({
    required this.kind,
    required this.host,
    required this.port,
    required this.username,
    required this.password,
    this.dockerHost,
    this.externalHost,
  });

  factory PgConnInfo.fromMap(Map<String, dynamic> d) {
    return PgConnInfo(
      kind: d['kind'] as String? ?? '',
      host: d['host'] as String? ?? '',
      port: (d['port'] as num?)?.toInt() ?? 0,
      username: d['username'] as String? ?? '',
      password: d['password'] as String? ?? '',
      dockerHost: d['dockerHost'] as String?,
      externalHost: d['externalHost'] as String?,
    );
  }

  final String kind;
  final String host;
  final int port;
  final String username;
  final String password;
  final String? dockerHost;
  final String? externalHost;
}
