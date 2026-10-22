import 'package:flutter/material.dart';

/// 应用设置(主题模式 / 自定义主色 / 背景图,背景图渲染由后续版本接入)。
/// 持久化经 AppStore.setSettings 落 JSON;字段均带容错回退(默认深色、无主色)。
class AppSettings {
  const AppSettings({
    this.themeMode = ThemeMode.dark,
    this.primaryColor,
    this.bgPath,
    this.bgOpacity = 0.35,
  });

  final ThemeMode themeMode;
  final Color? primaryColor;
  final String? bgPath;

  /// 背景图不透明度叠加系数(0-1),bgPath 为空时无意义。
  final double bgOpacity;

  static const _unset = Object();

  /// copyWith:可空字段(primaryColor/bgPath)传 null 即清空回默认,用哨兵区分「未传」。
  AppSettings copyWith({
    ThemeMode? themeMode,
    Object? primaryColor = _unset,
    Object? bgPath = _unset,
    double? bgOpacity,
  }) {
    return AppSettings(
      themeMode: themeMode ?? this.themeMode,
      primaryColor: primaryColor == _unset ? this.primaryColor : primaryColor as Color?,
      bgPath: bgPath == _unset ? this.bgPath : bgPath as String?,
      bgOpacity: bgOpacity ?? this.bgOpacity,
    );
  }

  Map<String, Object?> toJson() => {
        'theme_mode': themeMode.index, // 0 system / 1 light / 2 dark
        if (primaryColor != null) 'primary_color': primaryColor!.toARGB32(),
        if (bgPath != null) 'bg_path': bgPath,
        'bg_opacity': bgOpacity,
      };

  /// 容错解析:字段缺失/类型不符/越界一律回退默认(dark / null / 0.35)。
  factory AppSettings.fromJson(Map<String, Object?>? json) {
    if (json == null) return const AppSettings();
    final mode = json['theme_mode'];
    final ThemeMode themeMode = mode is int && mode >= 0 && mode < ThemeMode.values.length
        ? ThemeMode.values[mode]
        : ThemeMode.dark;
    final pc = json['primary_color'];
    final bp = json['bg_path'];
    final op = json['bg_opacity'];
    return AppSettings(
      themeMode: themeMode,
      primaryColor: pc is int ? Color(pc) : null,
      bgPath: bp is String && bp.isNotEmpty ? bp : null,
      bgOpacity: op is num && op >= 0 && op <= 1 ? op.toDouble() : 0.35,
    );
  }
}
