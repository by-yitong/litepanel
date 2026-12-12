/// 回收站数据模型(契约:任务卡 C · GET /api/v1/trash/files|databases|config)。
library;

import '../../core/utils/format.dart';

/// 文件回收站条目(GET /trash/files → items[])。
class TrashFileItem {
  const TrashFileItem({
    required this.id,
    required this.name,
    required this.origPathView,
    required this.isDir,
    required this.size,
    required this.ownerId,
    required this.ownerUsername,
    required this.deletedAt,
    required this.expiresAt,
  });

  factory TrashFileItem.fromMap(Map<String, dynamic> d) {
    return TrashFileItem(
      id: (d['id'] as num?)?.toInt() ?? 0,
      name: d['name'] as String? ?? '',
      origPathView: d['origPathView'] as String? ?? '',
      isDir: d['isDir'] == true,
      size: (d['size'] as num?)?.toInt() ?? -1,
      ownerId: (d['ownerId'] as num?)?.toInt() ?? 0,
      ownerUsername: d['ownerUsername'] as String? ?? '',
      deletedAt: d['deletedAt'] as String? ?? '',
      expiresAt: d['expiresAt'] as String? ?? '',
    );
  }

  final int id;
  final String name;

  /// 原路径(后端已按权限脱敏的展示串,直接展示,不用于拼接请求)。
  final String origPathView;
  final bool isDir;
  final int size; // 字节;<0 表示未知
  final int ownerId;
  final String ownerUsername;

  /// RFC3339 原文,展示时经 [formatTime] 本地化;空串表示缺失。
  final String deletedAt;
  final String expiresAt;

  String get sizeLabel => size < 0 ? '—' : formatBytes(size);
  String get deletedLabel => deletedAt.isEmpty ? '—' : formatTime(deletedAt);
  String get expiresLabel => expiresAt.isEmpty ? '—' : formatTime(expiresAt);
}

/// 数据库回收站条目(GET /trash/databases → items[])。
class TrashDbItem {
  const TrashDbItem({
    required this.id,
    required this.serverId,
    required this.serverName,
    required this.dbType,
    required this.name,
    required this.size,
    required this.ownerId,
    required this.ownerUsername,
    required this.deletedAt,
    required this.expiresAt,
  });

  factory TrashDbItem.fromMap(Map<String, dynamic> d) {
    return TrashDbItem(
      id: (d['id'] as num?)?.toInt() ?? 0,
      serverId: (d['serverId'] as num?)?.toInt() ?? 0,
      serverName: d['serverName'] as String? ?? '',
      dbType: d['dbType'] as String? ?? '',
      name: d['name'] as String? ?? '',
      size: (d['size'] as num?)?.toInt() ?? -1,
      ownerId: (d['ownerId'] as num?)?.toInt() ?? 0,
      ownerUsername: d['ownerUsername'] as String? ?? '',
      deletedAt: d['deletedAt'] as String? ?? '',
      expiresAt: d['expiresAt'] as String? ?? '',
    );
  }

  final int id;
  final int serverId;
  final String serverName;

  /// mysql | postgres | sqlite。
  final String dbType;
  final String name;
  final int size; // 字节;<0 表示未知
  final int ownerId;
  final String ownerUsername;
  final String deletedAt;
  final String expiresAt;

  String get engineLabel => switch (dbType) {
        'postgres' => 'PostgreSQL',
        'sqlite' => 'SQLite',
        _ => 'MySQL',
      };

  String get sizeLabel => size < 0 ? '—' : formatBytes(size);
  String get deletedLabel => deletedAt.isEmpty ? '—' : formatTime(deletedAt);
  String get expiresLabel => expiresAt.isEmpty ? '—' : formatTime(expiresAt);
}
