import 'package:flutter/material.dart';

import '../theme/theme.dart';

/// 底部弹层表单骨架:标题 + children(表单字段)+ 提交按钮 + loading 态。
/// onSubmit 抛异常时不关闭,页内展示错误信息(ApiError.toString() 即 message);成功自动关闭。
class FormSheet extends StatefulWidget {
  const FormSheet({
    super.key,
    required this.title,
    required this.children,
    required this.onSubmit,
    this.submitLabel = '提交',
  });

  final String title;
  final List<Widget> children;
  final Future<void> Function() onSubmit;
  final String submitLabel;

  static Future<void> show(
    BuildContext context, {
    required String title,
    required List<Widget> children,
    required Future<void> Function() onSubmit,
    String submitLabel = '提交',
  }) {
    return showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => FormSheet(
        title: title,
        onSubmit: onSubmit,
        submitLabel: submitLabel,
        children: children,
      ),
    );
  }

  @override
  State<FormSheet> createState() => _FormSheetState();
}

class _FormSheetState extends State<FormSheet> {
  final _formKey = GlobalKey<FormState>();
  bool _loading = false;
  String? _error;

  Future<void> _submit() async {
    if (!(_formKey.currentState?.validate() ?? false)) return;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      await widget.onSubmit();
      if (mounted) Navigator.of(context).pop();
    } catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = e.toString();
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(
          left: 20,
          right: 20,
          top: 4,
          bottom: 16 + MediaQuery.of(context).viewInsets.bottom,
        ),
        child: Form(
          key: _formKey,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(widget.title,
                    textAlign: TextAlign.center,
                    style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600)),
              ),
              const SizedBox(height: 8),
              ...widget.children,
              if (_error != null) ...[
                const SizedBox(height: 8),
                Text(_error!,
                    style: TextStyle(fontSize: 13, color: context.panel.error)),
              ],
              const SizedBox(height: 16),
              FilledButton(
                onPressed: _loading ? null : _submit,
                child: _loading
                    ? const SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                      )
                    : Text(widget.submitLabel),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
