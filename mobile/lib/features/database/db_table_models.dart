/// 表级管理数据模型(docs/api/database.md 第 21 节;PG 差异见 database-pg.md §20,
/// SQLite 差异见 database-sqlite.md §7)。三引擎端点同形,统一挂在 basePath 下。
library;

/// 数据库引擎(决定类型白名单等差异)。
enum DbEngine { mysql, pg, sqlite }

/// 表清单条目。MySQL/PG:`{name, rows, sizeKB, comment}`(rows/sizeKB 统计未知为 null);
/// SQLite 沿用旧端点 `[{name, columns}]`,rows/sizeKB/comment 缺失 → null/空串。
class DbTableInfo {
  const DbTableInfo({
    required this.name,
    required this.rows,
    required this.sizeKB,
    required this.comment,
  });

  factory DbTableInfo.fromMap(Map<String, dynamic> d) {
    return DbTableInfo(
      name: d['name'] as String? ?? '',
      rows: (d['rows'] as num?)?.toInt(),
      sizeKB: (d['sizeKB'] as num?)?.toDouble(),
      comment: d['comment'] as String? ?? '',
    );
  }

  final String name;
  final int? rows;
  final double? sizeKB;
  final String comment;

  /// 行数展示(统计未知 → 「—」)。
  String get rowsLabel => rows == null ? '—' : '$rows 行';

  /// 大小展示(统计未知 → 「—」;≥1024 KB 换算 MB)。
  String get sizeLabel {
    final kb = sizeKB;
    if (kb == null) return '—';
    if (kb >= 1024) return '${(kb / 1024).toStringAsFixed(2)} MB';
    if (kb <= 0) return '0 KB';
    return '${kb.toStringAsFixed(1)} KB';
  }
}

/// 表结构 - 列(information_schema / pragma_table_info 口径;key="PRI" 即主键列)。
class DbTableColumn {
  const DbTableColumn({
    required this.name,
    required this.type,
    required this.nullable,
    required this.key,
    required this.defaultValue,
    required this.extra,
    required this.comment,
  });

  factory DbTableColumn.fromMap(Map<String, dynamic> d) {
    return DbTableColumn(
      name: d['name'] as String? ?? '',
      type: d['type'] as String? ?? '',
      nullable: d['nullable'] == true,
      key: d['key'] as String? ?? '',
      defaultValue: d['default'] as String?,
      extra: d['extra'] as String? ?? '',
      comment: d['comment'] as String? ?? '',
    );
  }

  final String name;
  final String type;
  final bool nullable;
  final String key;
  final String? defaultValue; // SQL 文本,无默认 → null
  final String extra;
  final String comment;

  bool get isPrimaryKey => key == 'PRI';
}

/// 表结构 - 索引(MySQL/SQLite 带列集合、definition 可能空;PG 为 indexdef 原文、列集合空)。
class DbTableIndex {
  const DbTableIndex({
    required this.name,
    required this.unique,
    required this.columns,
    required this.definition,
  });

  factory DbTableIndex.fromMap(Map<String, dynamic> d) {
    return DbTableIndex(
      name: d['name'] as String? ?? '',
      unique: d['unique'] == true,
      columns: [
        for (final c in (d['columns'] as List? ?? const [])) c as String,
      ],
      definition: d['definition'] as String? ?? '',
    );
  }

  final String name;
  final bool unique;
  final List<String> columns;
  final String definition;

  /// 定义展示:优先 definition 原文,缺失时回退列集合。
  String get display => definition.isNotEmpty ? definition : columns.join(', ');
}

/// 表结构(GET $base/tables/:table)。
class DbTableStructure {
  const DbTableStructure({
    required this.columns,
    required this.indexes,
    required this.primaryKey,
  });

  factory DbTableStructure.fromMap(Map<String, dynamic> d) {
    return DbTableStructure(
      columns: [
        for (final c in (d['columns'] as List? ?? const []))
          DbTableColumn.fromMap((c as Map).cast<String, dynamic>()),
      ],
      indexes: [
        for (final c in (d['indexes'] as List? ?? const []))
          DbTableIndex.fromMap((c as Map).cast<String, dynamic>()),
      ],
      primaryKey: [
        for (final c in (d['primaryKey'] as List? ?? const [])) c as String,
      ],
    );
  }

  final List<DbTableColumn> columns;
  final List<DbTableIndex> indexes;
  final List<String> primaryKey;

  bool get hasPrimaryKey => primaryKey.isNotEmpty;
}

/// 分页数据(GET $base/tables/:table/rows)。rows 元素仅 string/number/bool/null。
class DbRowsPage {
  const DbRowsPage({
    required this.total,
    required this.page,
    required this.pageSize,
    required this.columns,
    required this.rows,
  });

  factory DbRowsPage.fromMap(Map<String, dynamic> d) {
    return DbRowsPage(
      total: (d['total'] as num?)?.toInt() ?? 0,
      page: (d['page'] as num?)?.toInt() ?? 1,
      pageSize: (d['pageSize'] as num?)?.toInt() ?? 20,
      columns: [
        for (final c in (d['columns'] as List? ?? const [])) c as String,
      ],
      rows: [
        for (final r in (d['rows'] as List? ?? const []))
          [for (final v in (r as List)) v as Object?],
      ],
    );
  }

  final int total;
  final int page;
  final int pageSize;
  final List<String> columns;
  final List<List<Object?>> rows;

  /// 总页数(至少 1,供「第 x / y 页」展示)。
  int get totalPages => total <= 0 ? 1 : (total + pageSize - 1) ~/ pageSize;
}

/// 行值嗅探:输入文本 → 服务端 JSON 值。
/// 'true'/'false' → bool;可解析为数字 → num(Infinity/NaN 非法 JSON,回退 string);其余(含空串)→ string。
Object? sniffRowValue(String raw) {
  if (raw == 'true') return true;
  if (raw == 'false') return false;
  final n = num.tryParse(raw);
  if (n != null && n.isFinite) return n;
  return raw;
}

/// 标识符校验(表名/字段名,契约「安全规则」):^[A-Za-z0-9_]+$。
String? tableIdentifierValidator(String? v, {String label = '名称'}) {
  final s = v?.trim() ?? '';
  if (s.isEmpty) return '请输入$label';
  if (!RegExp(r'^[A-Za-z0-9_]+$').hasMatch(s)) return '仅允许字母、数字、下划线';
  return null;
}

/// 建表字段长度:空 或 ^\d{1,4}(,\d{1,4})?$(违规 400「长度格式应为 20 或 10,2」)。
String? columnLengthValidator(String? v) {
  final s = v?.trim() ?? '';
  if (s.isEmpty) return null;
  if (!RegExp(r'^\d{1,4}(,\d{1,4})?$').hasMatch(s)) return '长度格式应为 20 或 10,2';
  return null;
}

/// 建表字段默认值:非空时可打印 ASCII,且不含 ' " \ ;(服务端 400 口径)。
String? columnDefaultValueValidator(String? v) {
  final s = v ?? '';
  if (s.isEmpty) return null;
  if (s.codeUnits.any((c) => c < 0x20 || c > 0x7E)) return '默认值仅支持可打印 ASCII';
  if (s.contains(RegExp(r'''['"\\;]'''))) return '默认值不能包含引号、反斜杠与分号';
  return null;
}

/// 建表注释(表/列):≤500 字符。
String? tableCommentValidator(String? v) {
  if ((v ?? '').length > 500) return '注释不能超过 500 字符';
  return null;
}

/// 建表字段类型白名单(大小写不敏感;mysql §21.7 / pg §20.7 / sqlite §7.6)。
const List<String> dbColumnTypesMysql = [
  'TINYINT',
  'SMALLINT',
  'INT',
  'BIGINT',
  'DECIMAL',
  'FLOAT',
  'DOUBLE',
  'CHAR',
  'VARCHAR',
  'TEXT',
  'DATE',
  'DATETIME',
  'TIMESTAMP',
  'TIME',
  'BLOB',
  'JSON',
  'BOOLEAN',
];

const List<String> dbColumnTypesPg = [
  'SMALLINT',
  'INTEGER',
  'BIGINT',
  'DECIMAL',
  'NUMERIC',
  'REAL',
  'DOUBLE PRECISION',
  'CHAR',
  'VARCHAR',
  'TEXT',
  'DATE',
  'TIME',
  'TIMESTAMP',
  'TIMESTAMPTZ',
  'BOOLEAN',
  'JSON',
  'JSONB',
  'BYTEA',
  'SERIAL',
  'BIGSERIAL',
];

const List<String> dbColumnTypesSqlite = [
  'INTEGER',
  'REAL',
  'TEXT',
  'BLOB',
  'NUMERIC',
  'BOOLEAN',
  'DATE',
  'DATETIME',
];

List<String> dbColumnTypesFor(DbEngine engine) => switch (engine) {
  DbEngine.mysql => dbColumnTypesMysql,
  DbEngine.pg => dbColumnTypesPg,
  DbEngine.sqlite => dbColumnTypesSqlite,
};
