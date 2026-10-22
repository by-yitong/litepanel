import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme/theme.dart';

/// 圆环进度:底环/进度色经主题注入,线宽 8,圆角端点。
class RingProgress extends StatelessWidget {
  const RingProgress({
    super.key,
    required this.percent,
    required this.centerLabel,
    this.subLabel,
    required this.size,
  });

  final double percent; // 0-100
  final String centerLabel;
  final String? subLabel;
  final double size;

  @override
  Widget build(BuildContext context) {
    final p = percent.clamp(0.0, 100.0);
    return SizedBox(
      width: size,
      height: size,
      child: Stack(
        alignment: Alignment.center,
        children: [
          CustomPaint(
            size: Size.square(size),
            painter: _RingPainter(
              percent: p / 100,
              track: context.panel.ringTrack,
              progress: context.panel.primary,
            ),
          ),
          Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(centerLabel, style: monoStyle(color: context.panel.textPrimary, fontSize: size * 0.17, weight: FontWeight.w600)),
              if (subLabel != null) ...[
                const SizedBox(height: 2),
                Text(subLabel!,
                    style: TextStyle(fontSize: size * 0.1, color: context.panel.textMuted)),
              ],
            ],
          ),
        ],
      ),
    );
  }
}

class _RingPainter extends CustomPainter {
  _RingPainter({required this.percent, required this.track, required this.progress});

  final double percent;
  final Color track;
  final Color progress;

  @override
  void paint(Canvas canvas, Size size) {
    const stroke = 8.0;
    final rect = Offset.zero & size;
    final inset = rect.deflate(stroke / 2);

    final trackPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke
      ..color = track;
    canvas.drawArc(inset, 0, math.pi * 2, false, trackPaint);

    if (percent > 0) {
      final progressPaint = Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = stroke
        ..strokeCap = StrokeCap.round
        ..color = progress;
      canvas.drawArc(inset, -math.pi / 2, math.pi * 2 * percent, false, progressPaint);
    }
  }

  @override
  bool shouldRepaint(_RingPainter oldDelegate) =>
      oldDelegate.percent != percent ||
      oldDelegate.track != track ||
      oldDelegate.progress != progress;
}
