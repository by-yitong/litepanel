import 'package:flutter/material.dart';

/// 语义警示色(非主题色,仅小面积提示条;非绿/紫,避免大面积 amber)。
const Color kWarnColor = Color(0xFFE8A33D);

/// 黄色提示条(站点 / 系统软件商店 / 防火墙等模式或能力警示共用视觉)。
class WarnBar extends StatelessWidget {
  const WarnBar({super.key, required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: kWarnColor.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: kWarnColor.withValues(alpha: 0.45)),
      ),
      child: Row(
        children: [
          const Icon(Icons.warning_amber_rounded, size: 16, color: kWarnColor),
          const SizedBox(width: 8),
          Expanded(
            child: Text(text,
                style: const TextStyle(fontSize: 12.5, height: 1.4, color: kWarnColor)),
          ),
        ],
      ),
    );
  }
}
