import 'package:flutter/material.dart';

import '../theme/theme.dart';

/// 底部确认弹层,返回 bool(点遮罩/返回 = false)。
class ConfirmSheet extends StatelessWidget {
  const ConfirmSheet({
    super.key,
    required this.title,
    this.danger = false,
    this.confirmLabel = '确认',
  });

  final String title;
  final bool danger;
  final String confirmLabel;

  static Future<bool> show(
    BuildContext context, {
    required String title,
    bool danger = false,
    String confirmLabel = '确认',
  }) async {
    final res = await showModalBottomSheet<bool>(
      context: context,
      builder: (_) => ConfirmSheet(title: title, danger: danger, confirmLabel: confirmLabel),
    );
    return res ?? false;
  }

  @override
  Widget build(BuildContext context) {
    final actionColor = danger ? context.panel.error : context.panel.primary;
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.fromLTRB(
            20, 0, 20, 20 + MediaQuery.of(context).viewInsets.bottom * 0),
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
            const SizedBox(height: 12),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () => Navigator.of(context).pop(false),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: context.panel.textMuted,
                      side: BorderSide(color: context.panel.cardBorder),
                      minimumSize: const Size.fromHeight(44),
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                    ),
                    child: const Text('取消'),
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: FilledButton(
                    onPressed: () => Navigator.of(context).pop(true),
                    style: FilledButton.styleFrom(
                      backgroundColor: actionColor,
                      minimumSize: const Size.fromHeight(44),
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                    ),
                    child: Text(confirmLabel),
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
