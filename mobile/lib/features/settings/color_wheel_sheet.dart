import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../../core/theme/theme.dart';

/// 色轮手势位置 → HSV:中心相对坐标换算角度(hue 0-360)与半径比(sat,clamp 0-1)。
/// 约定与 [_WheelPainter] 绘制一致:正右 = hue 0,顺时针增大(屏幕坐标系 atan2),
/// 中心 sat 0(白)→ 外圈 sat 1(满饱和)。
({double hue, double sat}) wheelPosToHueSat(Offset p, double size) {
  final d = p - Offset(size / 2, size / 2);
  var hue = math.atan2(d.dy, d.dx) * 180 / math.pi;
  if (hue < 0) hue += 360;
  return (hue: hue, sat: (d.distance / (size / 2)).clamp(0.0, 1.0));
}

/// HSV → 不透明 Color(hue 0-360 / sat 0-1 / value 0-1)。
/// (Flutter 3.44 的 HSVColor 构造器实名 fromAHSV,即任务卡所述 fromAHSB。)
Color wheelColor(double hue, double sat, double value) =>
    HSVColor.fromAHSV(1, hue, sat, value).toColor();

/// 自定义主色取色弹层:自绘 HSV 色轮(12 段色相 sweep 渐变 + 中心向外的
/// 白色径向渐变叠加 = 饱和度,外圈满饱和)+ 亮度滑杆(0.25-1,避免全黑)+
/// 当前色预览圆与 hex;「确定」返回所选颜色,取消/点遮罩返回 null。
class ColorWheelSheet extends StatefulWidget {
  const ColorWheelSheet({super.key, this.initial});

  /// 打开时的初始色(当前自定义主色),null 用默认蓝位。
  final Color? initial;

  static Future<Color?> show(BuildContext context, {Color? initial}) {
    return showModalBottomSheet<Color>(
      context: context,
      builder: (_) => ColorWheelSheet(initial: initial),
    );
  }

  @override
  State<ColorWheelSheet> createState() => _ColorWheelSheetState();
}

class _ColorWheelSheetState extends State<ColorWheelSheet> {
  static const double _wheelSize = 260;

  late double _hue;
  late double _sat;
  late double _value;

  // 色轮框的 key:手势换算必须基于轮盘自己的 RenderBox,
  // 用 State.context 会取到整个弹层根框,坐标系统性偏移。
  final GlobalKey _wheelKey = GlobalKey();

  @override
  void initState() {
    super.initState();
    final hsv =
        widget.initial == null ? null : HSVColor.fromColor(widget.initial!);
    _hue = hsv?.hue ?? 215; // 默认落在蓝色区(与默认主色 #3D7FFF 同区)
    _sat = hsv?.saturation ?? 1;
    _value = hsv?.value ?? 1;
  }

  Color get _current => wheelColor(_hue, _sat, _value);

  String get _hex {
    final v = _current.toARGB32() & 0xFFFFFF;
    return '#${v.toRadixString(16).padLeft(6, '0').toUpperCase()}';
  }

  /// 拖动/点按选色:全局坐标 → 色轮局部坐标 → hue/sat。
  void _updateFromPosition(Offset global) {
    final box = _wheelKey.currentContext?.findRenderObject();
    if (box is! RenderBox) return;
    final hs = wheelPosToHueSat(box.globalToLocal(global), _wheelSize);
    setState(() {
      _hue = hs.hue;
      _sat = hs.sat;
    });
  }

  @override
  Widget build(BuildContext context) {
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
                '自定义主色',
                textAlign: TextAlign.center,
                style:
                    const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
              ),
            ),
            const SizedBox(height: 8),
            Center(
              child: GestureDetector(
                onPanDown: (d) => _updateFromPosition(d.globalPosition),
                onPanUpdate: (d) => _updateFromPosition(d.globalPosition),
                child: SizedBox(
                  key: _wheelKey,
                  width: _wheelSize,
                  height: _wheelSize,
                  child: CustomPaint(
                    painter:
                        _WheelPainter(hue: _hue, sat: _sat, value: _value),
                  ),
                ),
              ),
            ),
            const SizedBox(height: 16),
            Row(
              children: [
                Container(
                  width: 48,
                  height: 48,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: _current,
                    border: Border.all(color: context.panel.cardBorder),
                  ),
                ),
                const SizedBox(width: 14),
                Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(_hex,
                        style: TextStyle(
                            fontSize: 15,
                            fontWeight: FontWeight.w600,
                            color: context.panel.textPrimary)),
                    const SizedBox(height: 2),
                    Text(
                      'H ${_hue.round()}°  S ${(_sat * 100).round()}%  V ${(_value * 100).round()}%',
                      style: TextStyle(
                          fontSize: 12, color: context.panel.textMuted),
                    ),
                  ],
                ),
              ],
            ),
            const SizedBox(height: 8),
            Row(
              children: [
                Text('亮度',
                    style:
                        TextStyle(fontSize: 13, color: context.panel.textMuted)),
                Expanded(
                  child: Slider(
                    min: 0.25,
                    max: 1.0,
                    value: _value,
                    onChanged: (v) => setState(() => _value = v),
                  ),
                ),
                SizedBox(
                  width: 44,
                  child: Text('${(_value * 100).round()}%',
                      textAlign: TextAlign.end,
                      style: TextStyle(
                          fontSize: 13, color: context.panel.textMuted)),
                ),
              ],
            ),
            const SizedBox(height: 4),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () => Navigator.of(context).pop(),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: context.panel.textMuted,
                      side: BorderSide(color: context.panel.cardBorder),
                      minimumSize: const Size.fromHeight(44),
                      shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(12)),
                    ),
                    child: const Text('取消'),
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: FilledButton(
                    onPressed: () => Navigator.of(context).pop(_current),
                    style: FilledButton.styleFrom(
                      minimumSize: const Size.fromHeight(44),
                      shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(12)),
                    ),
                    child: const Text('确定'),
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

/// HSV 色轮:底层 SweepGradient 12 色相段(正右起顺时针,与 wheelPosToHueSat
/// 约定一致),上层白色径向渐变(中心不透明 → 边缘透明)叠加出饱和度;
/// 当前 hue/sat 位置画白圈 thumb,内填当前色(含亮度)。
class _WheelPainter extends CustomPainter {
  _WheelPainter({required this.hue, required this.sat, required this.value});

  final double hue;
  final double sat;
  final double value;

  @override
  void paint(Canvas canvas, Size size) {
    final center = Offset(size.width / 2, size.height / 2);
    final radius = size.shortestSide / 2;
    final rect = Rect.fromCircle(center: center, radius: radius);

    canvas.save();
    canvas.clipPath(Path()..addOval(rect));
    canvas.drawRect(
      rect,
      Paint()
        ..shader = SweepGradient(
          colors: [
            for (var h = 0; h <= 360; h += 30) wheelColor(h.toDouble(), 1, 1),
          ],
        ).createShader(rect),
    );
    canvas.drawRect(
      rect,
      Paint()
        ..shader = const RadialGradient(
          colors: [Color(0xFFFFFFFF), Color(0x00FFFFFF)],
        ).createShader(rect),
    );
    canvas.restore();

    final r = radius * sat;
    final pos = center +
        Offset(math.cos(hue * math.pi / 180), math.sin(hue * math.pi / 180)) *
            r;
    canvas.drawCircle(pos, 13, Paint()..color = Colors.white);
    canvas.drawCircle(
      pos,
      13,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1
        ..color = Colors.black26,
    );
    canvas.drawCircle(pos, 9, Paint()..color = wheelColor(hue, sat, value));
  }

  @override
  bool shouldRepaint(_WheelPainter old) =>
      old.hue != hue || old.sat != sat || old.value != value;
}
