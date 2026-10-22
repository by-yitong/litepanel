import 'package:flutter/material.dart';

import '../theme/theme.dart';

/// 图标入口:squircle(圆角 14 的彩色柔和渐变底块 + 白图标)+ 次色标签。
/// 可选 [badge](如加减号徽标)叠在图标右上角(只叠图标不叠标签)。
/// [size] 控制图标块边长(默认 52,保持原视觉;小网格传 44):
/// 图标取 size*0.48,标签字号 52 及以上用 12、更小用 11。
class IconTile extends StatelessWidget {
  const IconTile({
    super.key,
    required this.icon,
    required this.label,
    required this.color,
    required this.onTap,
    this.badge,
    this.size = 52,
  });

  final IconData icon;
  final String label;
  final Color color;
  final VoidCallback onTap;
  final Widget? badge;
  final double size;

  @override
  Widget build(BuildContext context) {
    final double iconSize = size * 0.48;
    final double labelSize = size >= 52 ? 12 : 11;
    final double radius = size * 14 / 52;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(radius),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Stack(
            clipBehavior: Clip.none,
            children: [
              Container(
                width: size,
                height: size,
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(radius),
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: [color, Color.lerp(color, Colors.white, 0.28)!],
                  ),
                  boxShadow: [
                    BoxShadow(
                      color: color.withValues(alpha: 0.25),
                      blurRadius: 10,
                      offset: const Offset(0, 3),
                    ),
                  ],
                ),
                child: Icon(icon, color: Colors.white, size: iconSize),
              ),
              if (badge != null) Positioned(top: -4, right: -2, child: badge!),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            label,
            style: TextStyle(fontSize: labelSize, color: context.panel.textMuted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }
}
