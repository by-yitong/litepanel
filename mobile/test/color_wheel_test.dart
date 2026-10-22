import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/settings/color_wheel_sheet.dart';

/// 相对亮度(Rec.609),用于「变暗」断言;r/g/b 为 0-1 double。
double _lum(Color c) => 0.299 * c.r + 0.587 * c.g + 0.114 * c.b;

void main() {
  group('wheelPosToHueSat', () {
    test('中心 → sat 0', () {
      final r = wheelPosToHueSat(const Offset(50, 50), 100);
      expect(r.sat, 0);
    });

    test('正右边缘 → hue 0 / sat 1', () {
      final r = wheelPosToHueSat(const Offset(100, 50), 100);
      expect(r.hue, closeTo(0, 0.001));
      expect(r.sat, closeTo(1, 0.001));
    });

    test('正上方 → hue 270(负角归一化到 0-360)', () {
      final r = wheelPosToHueSat(const Offset(50, 0), 100);
      expect(r.hue, closeTo(270, 0.001));
    });

    test('正下方 → hue 90', () {
      final r = wheelPosToHueSat(const Offset(50, 100), 100);
      expect(r.hue, closeTo(90, 0.001));
    });

    test('圆外点 clamp 到 sat 1', () {
      final r = wheelPosToHueSat(const Offset(200, 50), 100);
      expect(r.sat, 1);
      expect(r.hue, closeTo(0, 0.001));
      final r2 = wheelPosToHueSat(const Offset(-40, 50), 100);
      expect(r2.sat, 1);
      expect(r2.hue, closeTo(180, 0.001));
    });

    test('半半径 → sat 0.5', () {
      final r = wheelPosToHueSat(const Offset(75, 50), 100);
      expect(r.sat, closeTo(0.5, 0.001));
    });
  });

  group('wheelColor', () {
    test('红 (0,1,1) = 0xFFFF0000', () {
      expect(wheelColor(0, 1, 1), const Color(0xFFFF0000));
    });

    test('绿 (120,1,1) / 蓝 (240,1,1) 基本色', () {
      expect(wheelColor(120, 1, 1), const Color(0xFF00FF00));
      expect(wheelColor(240, 1, 1), const Color(0xFF0000FF));
    });

    test('value 拉低变暗', () {
      final bright = wheelColor(120, 0.8, 1.0);
      final dark = wheelColor(120, 0.8, 0.5);
      expect(_lum(dark), lessThan(_lum(bright)));
      expect(dark.g, lessThan(bright.g));
    });

    test('sat 0 与色相无关(灰)', () {
      expect(wheelColor(0, 0, 1), wheelColor(240, 0, 1));
    });
  });
}
