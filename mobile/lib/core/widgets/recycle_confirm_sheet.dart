import 'package:flutter/material.dart';

import '../theme/theme.dart';
import 'confirm_sheet.dart';

/// 删除确认结果:点遮罩/返回键 = null(取消)。
enum RecycleDeleteChoice { recycle, permanent }

/// 回收站式删除确认弹层:默认「移入回收站」,另提供「永久删除」危险选项
/// (文案需说明不可恢复)。与 ConfirmSheet 同风格,用于接回收站的删除流程。
/// [confirmPermanent] 为 true 时,「永久删除」被点下后、返回结果前还需通过
/// 一道 ConfirmSheet 危险二次确认(适合一键即发请求、无更强确认的调用方,
/// 如文件删除);「移入回收站」路径永不加确认。默认关闭:调用方若已有更强
/// 确认(如数据库删除的输库名确认)则无需开启,避免三重确认。
class RecycleDeleteSheet extends StatelessWidget {
  const RecycleDeleteSheet({
    super.key,
    required this.title,
    this.message,
    this.recycleLabel = '移入回收站',
    this.permanentLabel = '永久删除',
    this.confirmPermanent = false,
  });

  final String title;
  final String? message;
  final String recycleLabel;
  final String permanentLabel;
  final bool confirmPermanent;

  static Future<RecycleDeleteChoice?> show(
    BuildContext context, {
    required String title,
    String? message,
    String recycleLabel = '移入回收站',
    String permanentLabel = '永久删除',
    bool confirmPermanent = false,
  }) async {
    final choice = await showModalBottomSheet<RecycleDeleteChoice>(
      context: context,
      builder: (_) => RecycleDeleteSheet(
        title: title,
        message: message,
        recycleLabel: recycleLabel,
        permanentLabel: permanentLabel,
        confirmPermanent: confirmPermanent,
      ),
    );
    // 二次确认仅挂在「永久删除」路径;移入回收站/取消原样返回。
    if (choice != RecycleDeleteChoice.permanent || !confirmPermanent) {
      return choice;
    }
    if (!context.mounted) return null;
    final ok = await ConfirmSheet.show(
      context,
      title: '确定$permanentLabel?此操作不可恢复。',
      danger: true,
      confirmLabel: permanentLabel,
    );
    return ok ? RecycleDeleteChoice.permanent : null;
  }

  @override
  Widget build(BuildContext context) {
    final msg = message;
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Text(
                title,
                textAlign: TextAlign.center,
                style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
              ),
            ),
            if (msg != null && msg.isNotEmpty) ...[
              const SizedBox(height: 4),
              Text(
                msg,
                textAlign: TextAlign.center,
                style: TextStyle(
                    fontSize: 13, height: 1.5, color: context.panel.textMuted),
              ),
            ],
            const SizedBox(height: 14),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () => Navigator.of(context).pop(),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: context.panel.textMuted,
                      side: BorderSide(color: context.panel.cardBorder),
                      minimumSize: const Size.fromHeight(44),
                      shape:
                          RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                    ),
                    child: const Text('取消'),
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: FilledButton(
                    onPressed: () =>
                        Navigator.of(context).pop(RecycleDeleteChoice.recycle),
                    child: Text(recycleLabel),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 8),
            // 危险项独立一行全宽,与默认动作在视觉上分离
            FilledButton(
              onPressed: () =>
                  Navigator.of(context).pop(RecycleDeleteChoice.permanent),
              style: FilledButton.styleFrom(
                backgroundColor: context.panel.error,
                foregroundColor: Colors.white,
                minimumSize: const Size.fromHeight(44),
                shape:
                    RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
              ),
              child: Text(permanentLabel),
            ),
          ],
        ),
      ),
    );
  }
}
