import 'package:flutter/material.dart';

import '../../core/theme/theme.dart';

/// 引擎版本探测状态:loading=检测中(灰点)、failed=连接失败(红点)、ok=运行中(绿点)。
enum DbProbeStatus { loading, failed, ok }

/// 版本探测结果(chip 状态 + 版本号,版本缺失展示「—」)。
class DbProbeResult {
  const DbProbeResult(this.status, {this.version = ''});

  final DbProbeStatus status;
  final String version;
}

/// 状态点颜色:检测中灰 / 失败红 / 正常绿(沿用语义状态色)。
Color dbProbeStatusColor(BuildContext context, DbProbeStatus status) => switch (status) {
      DbProbeStatus.loading => context.panel.stopped,
      DbProbeStatus.failed => context.panel.error,
      DbProbeStatus.ok => context.panel.success,
    };

/// 状态文案(弹层「运行状态」行用)。
String dbProbeStatusLabel(DbProbeStatus status) => switch (status) {
      DbProbeStatus.loading => '检测中',
      DbProbeStatus.failed => '连接失败',
      DbProbeStatus.ok => '运行中',
    };

/// AppBar 版本 chip:状态点 + 引擎名 + mono 版本号,点击弹服务信息层。
class DbVersionChip extends StatelessWidget {
  const DbVersionChip({
    super.key,
    required this.engineLabel,
    required this.status,
    required this.version,
    this.onTap,
  });

  final String engineLabel;
  final DbProbeStatus status;
  final String version;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
        decoration: BoxDecoration(
          color: Colors.white.withValues(alpha: 0.05),
          borderRadius: BorderRadius.circular(999),
          border: Border.all(color: context.panel.cardBorder),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 6,
              height: 6,
              decoration: BoxDecoration(
                color: dbProbeStatusColor(context, status),
                shape: BoxShape.circle,
              ),
            ),
            const SizedBox(width: 6),
            Text(
              engineLabel,
              style: TextStyle(fontSize: 12, color: context.panel.textMuted),
            ),
            const SizedBox(width: 5),
            Text(version.isEmpty ? '—' : version, style: monoStyle(color: context.panel.textPrimary, fontSize: 12)),
          ],
        ),
      ),
    );
  }
}

/// MySQL/PG 通用服务信息弹层(chip 点击进入):
/// 运行状态 / 版本 / 地址 / 用户名 + 「测试连接」(点击重测并原地刷新状态与版本)。
Future<void> showDbServerInfoSheet({
  required BuildContext context,
  required String engineLabel,
  required String serverName,
  required String address,
  required String username,
  required DbProbeResult initial,
  required Future<DbProbeResult> Function() onTest,
}) {
  return showModalBottomSheet<void>(
    context: context,
    builder: (sheetContext) {
      var result = initial;
      var testing = false;
      return SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          child: StatefulBuilder(
            builder: (context, setSheetState) => Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: Text(
                    '$engineLabel 服务 · $serverName',
                    textAlign: TextAlign.center,
                    style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                  ),
                ),
                const SizedBox(height: 8),
                _sheetRow(
                  context,
                  '运行状态',
                  Row(
                    children: [
                      Container(
                        width: 7,
                        height: 7,
                        decoration: BoxDecoration(
                          color: dbProbeStatusColor(context, result.status),
                          shape: BoxShape.circle,
                        ),
                      ),
                      const SizedBox(width: 6),
                      Text(dbProbeStatusLabel(result.status),
                          style: const TextStyle(fontSize: 13)),
                    ],
                  ),
                ),
                _sheetRow(context, '版本', Text(
                  result.version.isEmpty ? '—' : result.version,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                )),
                _sheetRow(context, '地址', Text(
                  address,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                )),
                _sheetRow(context, '用户名', Text(
                  username.isEmpty ? '—' : username,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                )),
                const SizedBox(height: 16),
                FilledButton.icon(
                  onPressed: testing
                      ? null
                      : () async {
                          setSheetState(() => testing = true);
                          final r = await onTest();
                          if (!context.mounted) return;
                          setSheetState(() {
                            testing = false;
                            result = r;
                          });
                        },
                  style: FilledButton.styleFrom(minimumSize: const Size(0, 44)),
                  icon: testing
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                        )
                      : const Icon(Icons.network_check, size: 18),
                  label: const Text('测试连接'),
                ),
              ],
            ),
          ),
        ),
      );
    },
  );
}

Widget _sheetRow(BuildContext context, String label, Widget value) {
  return Padding(
    padding: const EdgeInsets.symmetric(vertical: 6),
    child: Row(
      children: [
        SizedBox(
          width: 88,
          child: Text(label, style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
        ),
        Expanded(child: value),
      ],
    ),
  );
}
