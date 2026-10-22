import 'package:flutter/material.dart';

import '../theme/theme.dart';

/// 语义状态 chip(小面积圆点+文字,按语义色映射)。
class StatusChip extends StatelessWidget {
  const StatusChip({super.key, required this.status});

  final String status;

  static const Map<String, String> _labels = {
    'installing': '安装中',
    'running': '运行中',
    'stopped': '已停止',
    'uninstalling': '卸载中',
    'error': '异常',
    'failed': '失败',
    'success': '成功',
    'pending': '等待中',
    'canceled': '已取消',
    'ready': '就绪',
    'unknown': '未知',
    'enabled': '已启用',
    'disabled': '已停用',
  };

  @override
  Widget build(BuildContext context) {
    final color = statusColor(status);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 5),
          Text(
            _labels[status] ?? status,
            style: TextStyle(fontSize: 12, height: 1.3, color: color),
          ),
        ],
      ),
    );
  }
}
