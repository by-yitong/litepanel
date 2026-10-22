import 'package:flutter/material.dart';

import 'empty_state.dart';

/// 全屏 push 占位页统一骨架:返回箭头 + 标题 + 居中「开发中」。
/// 底部 tab 占位页用 showBack: false。
class PlaceholderPage extends StatelessWidget {
  const PlaceholderPage({super.key, required this.title, this.showBack = true});

  final String title;
  final bool showBack;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(title),
        automaticallyImplyLeading: showBack,
      ),
      body: const EmptyState(text: '开发中'),
    );
  }
}
