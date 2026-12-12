import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/widgets/recycle_confirm_sheet.dart';

/// 打开 RecycleDeleteSheet 并依次点击 [taps] 中的按钮文本,返回最终选择结果。
Future<RecycleDeleteChoice?> _openAndTap(
  WidgetTester tester, {
  required bool confirmPermanent,
  required List<String> taps,
}) async {
  RecycleDeleteChoice? result;
  await tester.pumpWidget(MaterialApp(
    home: Scaffold(
      body: Builder(
        builder: (context) => Center(
          child: ElevatedButton(
            onPressed: () async {
              result = await RecycleDeleteSheet.show(
                context,
                title: '删除 a.txt?',
                confirmPermanent: confirmPermanent,
              );
            },
            child: const Text('open'),
          ),
        ),
      ),
    ),
  ));
  await tester.tap(find.text('open'));
  await tester.pumpAndSettle();
  for (final label in taps) {
    await tester.tap(find.text(label));
    await tester.pumpAndSettle();
  }
  await tester.pump();
  return result;
}

void main() {
  testWidgets('confirmPermanent 开启:永久删除需二次确认,二次取消返回 null', (tester) async {
    final result = await _openAndTap(
      tester,
      confirmPermanent: true,
      taps: ['永久删除', '取消'], // 第一层选永久删除 → 第二层 ConfirmSheet 取消
    );
    expect(result, isNull);
    expect(find.text('确定永久删除?此操作不可恢复。'), findsNothing);
  });

  testWidgets('confirmPermanent 开启:二次确认通过才返回 permanent', (tester) async {
    final result = await _openAndTap(
      tester,
      confirmPermanent: true,
      taps: ['永久删除', '永久删除'], // 第一层选永久删除 → 第二层确认
    );
    expect(result, RecycleDeleteChoice.permanent);
  });

  testWidgets('confirmPermanent 开启:移入回收站不触发二次确认,直接返回 recycle', (tester) async {
    final result = await _openAndTap(
      tester,
      confirmPermanent: true,
      taps: ['移入回收站'],
    );
    expect(result, RecycleDeleteChoice.recycle);
    expect(find.text('确定永久删除?此操作不可恢复。'), findsNothing);
  });

  testWidgets('confirmPermanent 关闭(数据库调用方):永久删除原样返回,无二次确认', (tester) async {
    final result = await _openAndTap(
      tester,
      confirmPermanent: false,
      taps: ['永久删除'],
    );
    expect(result, RecycleDeleteChoice.permanent);
    expect(find.text('确定永久删除?此操作不可恢复。'), findsNothing);
  });

  testWidgets('第一层取消返回 null', (tester) async {
    final result = await _openAndTap(
      tester,
      confirmPermanent: true,
      taps: ['取消'],
    );
    expect(result, isNull);
  });
}
