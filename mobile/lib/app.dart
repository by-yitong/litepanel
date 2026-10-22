import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import 'core/providers.dart';
import 'core/theme/theme.dart';

class LitePanelApp extends ConsumerWidget {
  const LitePanelApp({super.key, required this.router});

  final GoRouter router;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final s = ref.watch(appSettingsProvider);
    // MaterialApp 之上没有 InheritedTheme,勿用 context.panel;默认主色取深色板。
    final primary = s.primaryColor ?? PanelColors.dark().primary;
    // 背景图开启时:页面 Scaffold 底半透,透出 Stack 底层壁纸;
    // 深浅色各自用对应底色调 alpha(越不透明的壁纸 → 页面底越透)。
    final hasBg = s.bgPath != null && s.bgPath!.isNotEmpty;
    final bgAlpha = (1 - s.bgOpacity * 0.9).clamp(0.10, 1.0);
    return MaterialApp.router(
      title: 'LitePanel',
      debugShowCheckedModeBanner: false,
      theme: buildTheme(
        brightness: Brightness.light,
        primary: primary,
        scaffoldBackground:
            hasBg ? PanelColors.light().bg.withValues(alpha: bgAlpha) : null,
      ),
      darkTheme: buildTheme(
        primary: primary,
        scaffoldBackground:
            hasBg ? PanelColors.dark().bg.withValues(alpha: bgAlpha) : null,
      ),
      themeMode: s.themeMode,
      routerConfig: router,
      // 全局背景图:壁纸垫底(fit cover),页面内容盖其上;读取失败静默隐藏。
      // bgPath 为空时不包 builder,原样返回 child(无额外层级)。
      builder: hasBg
              ? (context, child) => Stack(
              fit: StackFit.expand,
              children: [
                Opacity(
                  opacity: s.bgOpacity,
                  child: Image.file(
                    File(s.bgPath!),
                    fit: BoxFit.cover,
                    errorBuilder: (_, _, _) => const SizedBox.shrink(),
                  ),
                ),
                ?child,
              ],
            )
          : null,
    );
  }
}
