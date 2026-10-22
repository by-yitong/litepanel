/// SQLite 文件库数据模型(结构对应 docs/api/database-sqlite.md)。
library;

import '../../core/utils/format.dart';

/// 文件库名白名单校验(契约「安全规则」):^[A-Za-z0-9_]+$,1-64 字符。
String? sqliteNameValidator(String? v) {
  final s = v?.trim() ?? '';
  if (s.isEmpty) return '请输入文件库名';
  if (s.length > 64) return '文件库名最长 64 字符';
  if (!RegExp(r'^[A-Za-z0-9_]+$').hasMatch(s)) return '仅允许字母、数字、下划线';
  return null;
}

/// 文件库记录(sizeBytes/tables = -1 表示磁盘统计失败,展示「—」)。
class SqliteFile {
  const SqliteFile({
    required this.id,
    required this.name,
    required this.sizeBytes,
    required this.tables,
    required this.ownerId,
    required this.ownerName,
  });

  factory SqliteFile.fromMap(Map<String, dynamic> d) {
    return SqliteFile(
      id: (d['id'] as num?)?.toInt() ?? 0,
      name: d['name'] as String? ?? '',
      sizeBytes: (d['sizeBytes'] as num?)?.toInt() ?? -1,
      tables: (d['tables'] as num?)?.toInt() ?? -1,
      ownerId: (d['ownerId'] as num?)?.toInt() ?? 0,
      ownerName: d['ownerName'] as String? ?? '',
    );
  }

  final int id;
  final String name;
  final int sizeBytes;
  final int tables;
  final int ownerId;
  final String ownerName;

  /// 大小展示(人性化字节;统计失败 → 「—」)。
  String get sizeLabel => sizeBytes < 0 ? '—' : formatBytes(sizeBytes);

  /// 表数展示(统计失败 → 「—」)。
  String get tablesLabel => tables < 0 ? '—' : '$tables 表';
}

/// 表清单项(GET /db/sqlite/files/:id/tables)。
class SqliteTable {
  const SqliteTable({required this.name, required this.columns});

  factory SqliteTable.fromMap(Map<String, dynamic> d) {
    return SqliteTable(
      name: d['name'] as String? ?? '',
      columns: (d['columns'] as num?)?.toInt() ?? 0,
    );
  }

  final String name;
  final int columns;
}
