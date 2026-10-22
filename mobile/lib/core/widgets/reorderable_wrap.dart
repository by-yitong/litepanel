import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// 自研长按拖拽排序 Wrap(零第三方依赖)。
///
/// 每个格子 = LongPressDraggable + DragTarget:长按拖起(带触感反馈),
/// 拖到目标格上松手触发 [onReorder]。
class ReorderableWrap extends StatefulWidget {
  const ReorderableWrap({
    super.key,
    required this.itemCount,
    required this.itemBuilder,
    required this.onReorder,
    this.spacing = 8,
    this.runSpacing = 16,
  });

  final int itemCount;
  final Widget Function(BuildContext, int index) itemBuilder;

  /// from=拖起的下标,to=落点格子下标(未做移除校正),由调用方校正。
  final void Function(int from, int to) onReorder;

  final double spacing;
  final double runSpacing;

  @override
  State<ReorderableWrap> createState() => _ReorderableWrapState();
}

class _ReorderableWrapState extends State<ReorderableWrap> {
  @override
  Widget build(BuildContext context) {
    return Wrap(
      spacing: widget.spacing,
      runSpacing: widget.runSpacing,
      children: [
        for (int i = 0; i < widget.itemCount; i++) _cell(i),
      ],
    );
  }

  Widget _cell(int index) {
    return LongPressDraggable<int>(
      data: index,
      onDragStarted: () => HapticFeedback.selectionClick(),
      // feedback 必须包 Material,否则 Icon 依赖的 Material 缺失会渲染报错。
      feedback: Material(
        color: Colors.transparent,
        child: Transform.scale(scale: 1.05, child: widget.itemBuilder(context, index)),
      ),
      childWhenDragging: Opacity(opacity: 0.35, child: widget.itemBuilder(context, index)),
      child: DragTarget<int>(
        onWillAcceptWithDetails: (details) => details.data != index,
        onAcceptWithDetails: (details) => widget.onReorder(details.data, index),
        builder: (context, _, _) => widget.itemBuilder(context, index),
      ),
    );
  }
}
