import 'package:flutter/material.dart';

/// 从任意 context(包括底部 tab 的分支导航器内)把详情/子页面压到根导航器,
/// 保证全屏呈现、不被底部导航栏遮挡;结果经 pop 返回。
///
/// 导航架构约定(见 router.dart 顶部注释):
/// - tab 切换 / 功能目的地(无参页面)→ go_router 路由表,context.push;
/// - 带参详情/表单页 → 本辅助压根导航器。禁止在 tab 分支内裸用
///   Navigator.of(context).push(会压进分支导航器,底部栏残留)。
Future<T?> pushRoot<T>(
  BuildContext context,
  WidgetBuilder builder, {
  bool fullscreenDialog = false,
}) {
  return Navigator.of(context, rootNavigator: true).push<T>(
    MaterialPageRoute<T>(builder: builder, fullscreenDialog: fullscreenDialog),
  );
}
