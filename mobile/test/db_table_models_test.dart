import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/database/db_table_models.dart';

void main() {
  test(
    'DbTableInfo 完整字段解析;SQLite 旧格式(name/columns)缺 rows/sizeKB/comment 容忍为 null/空串',
    () {
      final full = DbTableInfo.fromMap({
        'name': 'posts',
        'rows': 42,
        'sizeKB': 12.5,
        'comment': '文章表',
      });
      expect(full.name, 'posts');
      expect(full.rows, 42);
      expect(full.sizeKB, 12.5);
      expect(full.comment, '文章表');
      expect(full.rowsLabel, '42 行');
      expect(full.sizeLabel, '12.5 KB');

      // SQLite 旧端点:{name, columns},rows/sizeKB/comment 缺失
      final legacy = DbTableInfo.fromMap({'name': 'logs', 'columns': 3});
      expect(legacy.name, 'logs');
      expect(legacy.rows, isNull);
      expect(legacy.sizeKB, isNull);
      expect(legacy.comment, '');
      expect(legacy.rowsLabel, '—');
      expect(legacy.sizeLabel, '—');
    },
  );

  test('DbTableStructure 解析列/索引/主键,default 缺失为 null,key=PRI 识别主键', () {
    final s = DbTableStructure.fromMap({
      'columns': [
        {
          'name': 'id',
          'type': 'int unsigned',
          'nullable': false,
          'key': 'PRI',
          'default': null,
          'extra': 'auto_increment',
          'comment': '',
        },
        {
          'name': 'title',
          'type': 'varchar(200)',
          'nullable': true,
          'key': '',
          'default': 'abc',
        },
      ],
      'indexes': [
        {
          'name': 'PRIMARY',
          'unique': true,
          'columns': ['id'],
          'definition': '',
        },
        {
          'name': 'idx_views',
          'unique': false,
          'columns': [],
          'definition': 'CREATE INDEX idx_views ON posts(views)',
        },
      ],
      'primaryKey': ['id'],
    });
    expect(s.columns.length, 2);
    expect(s.columns[0].isPrimaryKey, isTrue);
    expect(s.columns[0].defaultValue, isNull);
    expect(s.columns[0].extra, 'auto_increment');
    expect(s.columns[1].isPrimaryKey, isFalse);
    expect(s.columns[1].defaultValue, 'abc');
    expect(s.columns[1].nullable, isTrue);
    expect(s.hasPrimaryKey, isTrue);
    // definition 空时回退列集合,有 definition 用原文
    expect(s.indexes[0].display, 'id');
    expect(s.indexes[1].display, 'CREATE INDEX idx_views ON posts(views)');
    expect(s.indexes[1].unique, isFalse);

    // 空结构:无主键
    final empty = DbTableStructure.fromMap({});
    expect(empty.columns, isEmpty);
    expect(empty.primaryKey, isEmpty);
    expect(empty.hasPrimaryKey, isFalse);
  });

  test('DbRowsPage 解析 total/分页/列/行值(num/string/bool/null),totalPages 向上取整', () {
    final p = DbRowsPage.fromMap({
      'total': 41,
      'page': 2,
      'pageSize': 20,
      'columns': ['id', 'title', 'draft', 'score'],
      'rows': [
        [1, 'hello', true, 3.5],
        [2, null, false, null],
      ],
    });
    expect(p.total, 41);
    expect(p.page, 2);
    expect(p.pageSize, 20);
    expect(p.columns, ['id', 'title', 'draft', 'score']);
    expect(p.rows[0][0], 1);
    expect(p.rows[0][1], 'hello');
    expect(p.rows[0][2], isTrue);
    expect(p.rows[0][3], 3.5);
    expect(p.rows[1][1], isNull);
    expect(p.totalPages, 3); // 41/20 → 3 页
    expect(DbRowsPage.fromMap({'total': 0, 'pageSize': 20}).totalPages, 1);
  });

  test(
    'sniffRowValue:true/false → bool,可解析数字 → num,其余(含空串/Infinity)→ string',
    () {
      expect(sniffRowValue('true'), isTrue);
      expect(sniffRowValue('false'), isFalse);
      expect(sniffRowValue('42'), 42);
      expect(sniffRowValue('3.5'), 3.5);
      expect(sniffRowValue('-7'), -7);
      // Infinity/NaN 非法 JSON,回退 string
      expect(sniffRowValue('Infinity'), 'Infinity');
      expect(sniffRowValue('NaN'), 'NaN');
      expect(sniffRowValue('abc'), 'abc');
      expect(sniffRowValue(''), '');
      expect(sniffRowValue('007'), 7); // 前导零数字串可解析 → num(契约:可解析为数字即传 num)
    },
  );

  test('columnLengthValidator:空/20/10,2 通过,超 4 位、多段、非数字拒绝', () {
    expect(columnLengthValidator(''), isNull);
    expect(columnLengthValidator(null), isNull);
    expect(columnLengthValidator('200'), isNull);
    expect(columnLengthValidator('10,2'), isNull);
    expect(columnLengthValidator('1234'), isNull);
    expect(columnLengthValidator('12345'), isNotNull);
    expect(columnLengthValidator('10,2,3'), isNotNull);
    expect(columnLengthValidator('abc'), isNotNull);
    expect(columnLengthValidator('-2'), isNotNull);
  });

  test(
    'tableIdentifierValidator / columnDefaultValueValidator / tableCommentValidator',
    () {
      // 标识符:^[A-Za-z0-9_]+$
      expect(tableIdentifierValidator('posts_2'), isNull);
      expect(tableIdentifierValidator(''), isNotNull);
      expect(tableIdentifierValidator('post-s'), isNotNull);
      expect(tableIdentifierValidator('post s'), isNotNull);

      // 默认值:可打印 ASCII 且不含 ' " \ ;
      expect(columnDefaultValueValidator(''), isNull);
      expect(columnDefaultValueValidator('CURRENT_TIMESTAMP'), isNull);
      expect(columnDefaultValueValidator('0'), isNull);
      expect(columnDefaultValueValidator("a'b"), isNotNull);
      expect(columnDefaultValueValidator('a"b'), isNotNull);
      expect(columnDefaultValueValidator(r'a\b'), isNotNull);
      expect(columnDefaultValueValidator('a;b'), isNotNull);
      expect(columnDefaultValueValidator('中文'), isNotNull);

      // 注释:≤500 字符
      expect(tableCommentValidator('文章表'), isNull);
      expect(tableCommentValidator('a' * 500), isNull);
      expect(tableCommentValidator('a' * 501), isNotNull);
    },
  );
}
