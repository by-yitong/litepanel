import 'package:flutter/material.dart';

import '../theme/theme.dart';

/// 迷你指标卡:标题 + 键值行列表。
class StatMiniCard extends StatelessWidget {
  const StatMiniCard({super.key, required this.title, required this.lines});

  final String title;
  final List<(String, String)> lines; // (label, value)

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
      decoration: BoxDecoration(
        color: context.panel.inputFill,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: context.panel.cardBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(title,
              style: TextStyle(fontSize: 12, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 4),
          for (final (label, value) in lines)
            Padding(
              padding: const EdgeInsets.only(top: 1),
              child: Row(
                children: [
                  if (label.isNotEmpty) ...[
                    Text(label,
                        style:
                            TextStyle(fontSize: 12, color: context.panel.textMuted)),
                    const SizedBox(width: 4),
                  ],
                  Flexible(
                    child: Text(value,
                        style: monoStyle(color: context.panel.textPrimary, fontSize: 12),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis),
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}
