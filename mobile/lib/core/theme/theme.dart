import 'package:flutter/cupertino.dart' show CupertinoPageTransitionsBuilder;
import 'package:flutter/material.dart';

/// fnOS 风格深色主题 token(全 App 唯一取色处)。
class AppColors {
  AppColors._();

  // 背景
  static const Color bg = Color(0xFF0B1220);
  static const Color bgGradientBottom = Color(0xFF0E1626);

  // 卡片
  static const Color card = Color(0xFF151F2E);
  // 卡片描边(v0.16 全局去边框:token 保留但恒透明,兼容存量引用;
  // 选中态等功能性描边一律用 primary/error,不走本 token)
  static const Color cardBorder = Colors.transparent;
  static const double cardRadius = 18;

  // 主色 / 强调
  static const Color primary = Color(0xFF3D7FFF);

  // 语义状态色(仅小面积 chip / 圆点)
  static const Color success = Color(0xFF34C77B);
  static const Color error = Color(0xFFE5484D);
  static const Color pending = Color(0xFF3D7FFF);
  static const Color stopped = Color(0xFF8A94A6);

  // 文字
  static const Color textPrimary = Color(0xFFE8EEF7);
  static const Color textMuted = Color(0xFF8A94A6);

  // 圆环底环 / 输入框底
  static const Color ringTrack = Color(0xFF243045);
  static const Color inputFill = Color(0xFF101A29);
}

/// 主题调色板(ThemeExtension):亮/暗两套 + 主色参数化。
/// widget 统一经 `context.panel` 取色;`AppColors` 保持深色调色板事实源与默认值。
@immutable
class PanelColors extends ThemeExtension<PanelColors> {
  const PanelColors({
    required this.bg,
    required this.bgGradientBottom,
    required this.card,
    required this.cardBorder,
    required this.primary,
    required this.success,
    required this.error,
    required this.pending,
    required this.stopped,
    required this.textPrimary,
    required this.textMuted,
    required this.ringTrack,
    required this.inputFill,
  });

  /// 深色(默认):全部取自 AppColors,pending 跟随主色(深色板中二者同值)。
  factory PanelColors.dark({Color? primary}) => PanelColors(
        bg: AppColors.bg,
        bgGradientBottom: AppColors.bgGradientBottom,
        card: AppColors.card,
        cardBorder: AppColors.cardBorder,
        primary: primary ?? AppColors.primary,
        success: AppColors.success,
        error: AppColors.error,
        pending: primary ?? AppColors.pending,
        stopped: AppColors.stopped,
        textPrimary: AppColors.textPrimary,
        textMuted: AppColors.textMuted,
        ringTrack: AppColors.ringTrack,
        inputFill: AppColors.inputFill,
      );

  /// 浅色:语义状态色沿用深色版,主色参数化。
  factory PanelColors.light({Color? primary}) => PanelColors(
        bg: const Color(0xFFF3F5F9),
        bgGradientBottom: const Color(0xFFECF0F6),
        card: const Color(0xFFFFFFFF),
        cardBorder: Colors.transparent, // v0.16 全局去边框(见 AppColors.cardBorder 注)
        primary: primary ?? AppColors.primary,
        success: AppColors.success,
        error: AppColors.error,
        pending: primary ?? AppColors.pending,
        stopped: AppColors.stopped,
        textPrimary: const Color(0xFF1C2534),
        textMuted: const Color(0xFF64748B),
        ringTrack: const Color(0xFFE3E9F2),
        inputFill: const Color(0xFFF5F7FB),
      );

  final Color bg;
  final Color bgGradientBottom;
  final Color card;
  final Color cardBorder;
  final Color primary;
  final Color success;
  final Color error;
  final Color pending;
  final Color stopped;
  final Color textPrimary;
  final Color textMuted;
  final Color ringTrack;
  final Color inputFill;

  @override
  PanelColors copyWith({
    Color? bg,
    Color? bgGradientBottom,
    Color? card,
    Color? cardBorder,
    Color? primary,
    Color? success,
    Color? error,
    Color? pending,
    Color? stopped,
    Color? textPrimary,
    Color? textMuted,
    Color? ringTrack,
    Color? inputFill,
  }) {
    return PanelColors(
      bg: bg ?? this.bg,
      bgGradientBottom: bgGradientBottom ?? this.bgGradientBottom,
      card: card ?? this.card,
      cardBorder: cardBorder ?? this.cardBorder,
      primary: primary ?? this.primary,
      success: success ?? this.success,
      error: error ?? this.error,
      pending: pending ?? this.pending,
      stopped: stopped ?? this.stopped,
      textPrimary: textPrimary ?? this.textPrimary,
      textMuted: textMuted ?? this.textMuted,
      ringTrack: ringTrack ?? this.ringTrack,
      inputFill: inputFill ?? this.inputFill,
    );
  }

  @override
  PanelColors lerp(ThemeExtension<PanelColors>? other, double t) {
    if (other is! PanelColors) return this;
    return PanelColors(
      bg: Color.lerp(bg, other.bg, t)!,
      bgGradientBottom: Color.lerp(bgGradientBottom, other.bgGradientBottom, t)!,
      card: Color.lerp(card, other.card, t)!,
      cardBorder: Color.lerp(cardBorder, other.cardBorder, t)!,
      primary: Color.lerp(primary, other.primary, t)!,
      success: Color.lerp(success, other.success, t)!,
      error: Color.lerp(error, other.error, t)!,
      pending: Color.lerp(pending, other.pending, t)!,
      stopped: Color.lerp(stopped, other.stopped, t)!,
      textPrimary: Color.lerp(textPrimary, other.textPrimary, t)!,
      textMuted: Color.lerp(textMuted, other.textMuted, t)!,
      ringTrack: Color.lerp(ringTrack, other.ringTrack, t)!,
      inputFill: Color.lerp(inputFill, other.inputFill, t)!,
    );
  }
}

/// 取色便捷扩展:context.panel.card / context.panel.primary ...
/// 未挂载(纯 widget 测试未包 MaterialApp 等)时回退深色调色板,与历史视觉一致。
extension PanelColorsX on BuildContext {
  PanelColors get panel => Theme.of(this).extension<PanelColors>() ?? PanelColors.dark();
}

/// 语义状态 → 颜色映射(StatusChip 用)。
Color statusColor(String status) {
  switch (status) {
    case 'running':
    case 'success':
    case 'ready':
    case 'enabled':
      return AppColors.success;
    case 'error':
    case 'failed':
    case 'disabled':
      return AppColors.error;
    case 'installing':
    case 'pending':
      return AppColors.pending;
    case 'stopped':
    case 'canceled':
    case 'uninstalling':
    case 'unknown':
      return AppColors.stopped;
    default:
      return AppColors.stopped;
  }
}

/// 等宽 + tabular 数字样式(日志 / 终端 / 指标数字)。
TextStyle monoStyle({double? fontSize, Color? color, FontWeight? weight}) {
  return TextStyle(
    fontFamily: 'monospace',
    fontSize: fontSize ?? 13,
    color: color ?? AppColors.textPrimary,
    fontWeight: weight,
    fontFeatures: const [FontFeature.tabularFigures()],
  );
}

/// 应用主题:亮/暗双主题,主色可参数化(默认 = 现深色默认主色,视觉不变)。
/// 调色板经 PanelColors 挂进 ThemeData.extensions,widget 用 context.panel 取色。
/// [scaffoldBackground]:背景图开启时传入半透底色,让页面底透出全局壁纸。
ThemeData buildTheme({
  Brightness brightness = Brightness.dark,
  Color primary = AppColors.primary,
  Color? scaffoldBackground,
}) {
  final light = brightness == Brightness.light;
  final c = light ? PanelColors.light(primary: primary) : PanelColors.dark(primary: primary);

  final base = ThemeData(
    brightness: brightness,
    useMaterial3: true,
    colorScheme: light
        ? ColorScheme.light(
            primary: c.primary,
            onPrimary: Colors.white,
            secondary: c.primary,
            onSecondary: Colors.white,
            surface: c.card,
            onSurface: c.textPrimary,
            error: c.error,
            onError: Colors.white,
            // outline 供 Checkbox/Radio 等控件未选中态描边,不能随卡片边框透明,
            // 用中性灰保证控件可见
            outline: c.stopped,
          )
        : ColorScheme.dark(
            primary: c.primary,
            onPrimary: Colors.white,
            secondary: c.primary,
            onSecondary: Colors.white,
            surface: c.card,
            onSurface: c.textPrimary,
            error: c.error,
            onError: Colors.white,
            // outline 供 Checkbox/Radio 等控件未选中态描边,不能随卡片边框透明,
            // 用中性灰保证控件可见
            outline: c.stopped,
          ),
    scaffoldBackgroundColor: scaffoldBackground ?? c.bg,
    extensions: {c},
  );

  return base.copyWith(
    textTheme: TextTheme(
      displaySmall: TextStyle(
          fontSize: 28, height: 1.2, fontWeight: FontWeight.w600, color: c.textPrimary),
      headlineSmall: TextStyle(
          fontSize: 22, height: 1.25, fontWeight: FontWeight.w600, color: c.textPrimary),
      titleLarge: TextStyle(
          fontSize: 16, height: 1.3, fontWeight: FontWeight.w600, color: c.textPrimary),
      titleMedium: TextStyle(
          fontSize: 14, height: 1.35, fontWeight: FontWeight.w600, color: c.textPrimary),
      bodyLarge: TextStyle(fontSize: 16, height: 1.4, color: c.textPrimary),
      bodyMedium: TextStyle(fontSize: 14, height: 1.4, color: c.textPrimary),
      bodySmall: TextStyle(fontSize: 12, height: 1.4, color: c.textMuted),
      labelLarge: TextStyle(
          fontSize: 14, height: 1.2, fontWeight: FontWeight.w600, color: c.textPrimary),
      labelSmall: TextStyle(fontSize: 12, height: 1.3, color: c.textMuted),
    ),
    appBarTheme: AppBarTheme(
      // 不用纯透明:AppBar 按背景亮度推断状态栏文字颜色,transparent 会被
      // 判为深色 → 浅色模式下状态栏白字不可读。取主题底色(与页面一致,
      // 背景图模式下与 Scaffold 同为半透,壁纸透出口径统一)。
      backgroundColor: scaffoldBackground ?? c.bg,
      foregroundColor: c.textPrimary,
      elevation: 0,
      scrolledUnderElevation: 0,
      centerTitle: false,
      titleTextStyle: TextStyle(
          fontSize: 16, fontWeight: FontWeight.w600, color: c.textPrimary),
    ),
    cardTheme: CardThemeData(
      color: c.card,
      elevation: 0,
      margin: EdgeInsets.zero,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(AppColors.cardRadius),
      ),
    ),
    dividerTheme: const DividerThemeData(color: Colors.transparent, thickness: 1, space: 1),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: c.inputFill,
      hintStyle: TextStyle(color: c.textMuted),
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 13),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide.none,
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide.none,
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide(color: c.primary),
      ),
      errorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide(color: c.error),
      ),
      focusedErrorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide(color: c.error),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: c.primary,
        foregroundColor: Colors.white,
        minimumSize: const Size.fromHeight(46),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
        textStyle: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(foregroundColor: c.primary),
    ),
    // 默认无描边(v0.16 全局去边框);显式指定 side 的按钮(选中主色/危险红)不受影响
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        side: BorderSide.none,
        foregroundColor: c.textPrimary,
      ),
    ),
    navigationBarTheme: NavigationBarThemeData(
      backgroundColor: c.bgGradientBottom,
      indicatorColor: c.primary.withValues(alpha: 0.18),
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      height: 64,
      labelTextStyle: WidgetStatePropertyAll(
        TextStyle(fontSize: 12, color: c.textMuted),
      ),
      iconTheme: WidgetStatePropertyAll(IconThemeData(color: c.textMuted)),
    ),
    bottomSheetTheme: BottomSheetThemeData(
      backgroundColor: c.card,
      surfaceTintColor: Colors.transparent,
      modalBackgroundColor: c.card,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      showDragHandle: true,
    ),
    snackBarTheme: SnackBarThemeData(
      backgroundColor: light ? const Color(0xFFE7ECF4) : const Color(0xFF1C2940),
      contentTextStyle: TextStyle(color: c.textPrimary, fontSize: 14),
      behavior: SnackBarBehavior.floating,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
    ),
    // 页面转场设计(克制):子页 = Cupertino 滑入(边缘右滑返回可用);
    // 弹层/抽屉 = 框架默认滑入;底部 tab 切换 = MainShell 内轻淡入(180ms,保状态)。
    pageTransitionsTheme: const PageTransitionsTheme(builders: {
      TargetPlatform.android: CupertinoPageTransitionsBuilder(),
      TargetPlatform.iOS: CupertinoPageTransitionsBuilder(),
    }),
  );
}
