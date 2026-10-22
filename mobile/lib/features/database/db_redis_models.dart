/// Redis 管理数据模型(结构对应 docs/api/database-redis.md;实例密码不回传)。
library;

/// 服务器接入记录(kind:docker | remote | local;Redis 无 username,服务端恒存空)。
class RedisServer {
  const RedisServer({
    required this.id,
    required this.name,
    required this.kind,
    required this.host,
    required this.port,
    required this.containerName,
    required this.remark,
  });

  factory RedisServer.fromMap(Map<String, dynamic> d) {
    return RedisServer(
      id: (d['id'] as num?)?.toInt() ?? 0,
      name: d['name'] as String? ?? '',
      kind: d['kind'] as String? ?? 'docker',
      host: d['host'] as String? ?? '',
      port: (d['port'] as num?)?.toInt() ?? 0,
      containerName: d['containerName'] as String? ?? '',
      remark: d['remark'] as String? ?? '',
    );
  }

  final int id;
  final String name;
  final String kind; // docker | remote | local
  final String host;
  final int port;
  final String containerName;
  final String remark;

  /// kind 徽标文案。
  String get kindLabel => switch (kind) {
        'remote' => '远程',
        'local' => '本机',
        _ => 'Docker',
      };

  /// 列表副标题:docker → 容器名;remote → host:port;local → 127.0.0.1:port(0 视为默认 6379)。
  String get subtitle => switch (kind) {
        'remote' => '$host:$port',
        'local' => '127.0.0.1:${port > 0 ? port : 6379}',
        _ => containerName,
      };
}

/// keyspace 单库计数(INFO keyspace;列表徽标用,如 db0:3)。
class RedisDbKeys {
  const RedisDbKeys({required this.db, required this.keys});

  factory RedisDbKeys.fromMap(Map<String, dynamic> d) {
    return RedisDbKeys(
      db: (d['db'] as num?)?.toInt() ?? 0,
      keys: (d['keys'] as num?)?.toInt() ?? 0,
    );
  }

  final int db;
  final int keys;

  /// 徽标文案,如 db0:3。
  String get label => 'db$db:$keys';
}

/// INFO 概览(GET /db/redis/servers/:id/stats;maxMemoryBytes 0 = 未设置)。
class RedisStats {
  const RedisStats({
    required this.version,
    required this.uptimeSeconds,
    required this.connectedClients,
    required this.usedMemoryBytes,
    required this.maxMemoryBytes,
    required this.maxMemoryPolicy,
    required this.totalKeys,
    required this.keysPerDb,
    required this.aofEnabled,
  });

  factory RedisStats.fromMap(Map<String, dynamic> d) {
    return RedisStats(
      version: d['version'] as String? ?? '',
      uptimeSeconds: (d['uptimeSeconds'] as num?)?.toInt() ?? 0,
      connectedClients: (d['connectedClients'] as num?)?.toInt() ?? 0,
      usedMemoryBytes: (d['usedMemoryBytes'] as num?)?.toInt() ?? 0,
      maxMemoryBytes: (d['maxMemoryBytes'] as num?)?.toInt() ?? 0,
      maxMemoryPolicy: d['maxMemoryPolicy'] as String? ?? '',
      totalKeys: (d['totalKeys'] as num?)?.toInt() ?? 0,
      keysPerDb: [
        for (final e in (d['keysPerDb'] as List? ?? const []))
          RedisDbKeys.fromMap((e as Map).cast<String, dynamic>()),
      ],
      aofEnabled: d['aofEnabled'] == true,
    );
  }

  final String version;
  final int uptimeSeconds;
  final int connectedClients;
  final int usedMemoryBytes;
  final int maxMemoryBytes; // 0 = 未设置 maxmemory
  final String maxMemoryPolicy;
  final int totalKeys;
  final List<RedisDbKeys> keysPerDb;
  final bool aofEnabled;
}

/// Key 列表项(SCAN 结果;ttlSeconds -1 = 永久)。
class RedisKeySummary {
  const RedisKeySummary({
    required this.name,
    required this.type,
    required this.ttlSeconds,
  });

  factory RedisKeySummary.fromMap(Map<String, dynamic> d) {
    return RedisKeySummary(
      name: d['name'] as String? ?? '',
      type: d['type'] as String? ?? '',
      ttlSeconds: (d['ttlSeconds'] as num?)?.toInt() ?? -1,
    );
  }

  final String name;
  final String type;
  final int ttlSeconds;
}

/// Key 详情(value 为服务端拼好的预览文本;stream 等类型为「暂不支持预览」提示)。
class RedisKeyDetail {
  const RedisKeyDetail({
    required this.name,
    required this.type,
    required this.ttlSeconds,
    required this.value,
  });

  factory RedisKeyDetail.fromMap(Map<String, dynamic> d) {
    return RedisKeyDetail(
      name: d['name'] as String? ?? '',
      type: d['type'] as String? ?? '',
      ttlSeconds: (d['ttlSeconds'] as num?)?.toInt() ?? -1,
      value: d['value'] as String? ?? '',
    );
  }

  final String name;
  final String type;
  final int ttlSeconds;
  final String value;
}

/// SCAN 单页结果(cursor 为下一页游标,"0" = 遍历结束)。
class RedisKeyScanPage {
  const RedisKeyScanPage({required this.cursor, required this.keys});

  factory RedisKeyScanPage.fromMap(Map<String, dynamic> d) {
    return RedisKeyScanPage(
      cursor: d['cursor'] as String? ?? '0',
      keys: [
        for (final e in (d['keys'] as List? ?? const []))
          RedisKeySummary.fromMap((e as Map).cast<String, dynamic>()),
      ],
    );
  }

  final String cursor;
  final List<RedisKeySummary> keys;

  /// 是否还有下一页(响应 cursor 非 "0")。
  bool get hasMore => cursor != '0';
}

/// TTL 展示:-1 = 「永久」,否则「x 秒」。
String redisTtlLabel(int ttlSeconds) => ttlSeconds < 0 ? '永久' : '$ttlSeconds 秒';

/// 连接信息(GET /db/redis/servers/:id/conn-info,admin,含明文密码;
/// dockerHost/externalHost 仅 kind=local 探测,其余恒 null;Redis 无 username,契约恒空串)。
class RedisConnInfo {
  const RedisConnInfo({
    required this.kind,
    required this.host,
    required this.port,
    required this.password,
    required this.dockerHost,
    required this.externalHost,
  });

  factory RedisConnInfo.fromMap(Map<String, dynamic> d) {
    return RedisConnInfo(
      kind: d['kind'] as String? ?? '',
      host: d['host'] as String? ?? '',
      port: (d['port'] as num?)?.toInt() ?? 0,
      password: d['password'] as String? ?? '',
      dockerHost: d['dockerHost'] as String?,
      externalHost: d['externalHost'] as String?,
    );
  }

  final String kind;
  final String host;
  final int port;
  final String password;
  final String? dockerHost;
  final String? externalHost;
}

/// 实例密码校验(PUT /db/redis/servers/:id/password):空 = 取消密码(合法);
/// 非空须 1-128 字符且不含空白字符。
String? redisPasswordValidator(String? v) {
  final s = v ?? '';
  if (s.isEmpty) return null;
  if (s.length > 128) return '密码过长(1-128 字符)';
  if (s.contains(RegExp(r'\s'))) return '密码不能包含空格或换行';
  return null;
}
