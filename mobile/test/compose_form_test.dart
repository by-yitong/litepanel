import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/docker/compose_page.dart';

void main() {
  const validContent = '''
services:
  app:
    image: nginx:1.27
    ports:
      - "8080:80"
''';

  test('合法名 + 合法内容 → null', () {
    expect(validateComposeForm('blog', validContent), isNull);
    expect(validateComposeForm('a', validContent), isNull);
    expect(validateComposeForm('my-app_2', validContent), isNull);
  });

  test('大写名 / 横线开头 / 超 64 长 → 名称不合法', () {
    expect(validateComposeForm('Blog', validContent),
        '编排名称不合法: Blog');
    expect(validateComposeForm('-bad', validContent),
        '编排名称不合法: -bad');
    final tooLong = 'a' * 65; // 规则上限 1+63=64
    expect(validateComposeForm(tooLong, validContent),
        '编排名称不合法: $tooLong');
  });

  test('恰 64 字符的名称为合法边界', () {
    final name = 'a${'b' * 63}'; // 首字符 1 + 后续 63 = 64
    expect(name.length, 64);
    expect(validateComposeForm(name, validContent), isNull);
  });

  test('空内容 / 纯空白内容 → 内容不能为空', () {
    expect(validateComposeForm('blog', ''), '编排内容不能为空');
    expect(validateComposeForm('blog', ' \n\t '), '编排内容不能为空');
  });

  test('内容超过 256KB → 超限提示;恰 256KB 为合法边界', () {
    final over = 'x' * (256 * 1024 + 1);
    expect(validateComposeForm('blog', over), '编排内容不能超过 256KB');
    final edge = 'x' * (256 * 1024);
    expect(validateComposeForm('blog', edge), isNull);
  });

  test('名称不合法优先于内容错误', () {
    expect(validateComposeForm('Blog', ''), '编排名称不合法: Blog');
  });
}
