// 格式化工具(签名冻结,后续卡直接引用)。

/// 字节数 → 「512 B / 1.5 MB / 2.3 GB」。
String formatBytes(int bytes) {
  if (bytes < 0) return '--';
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  double v = bytes.toDouble();
  int i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  if (i == 0) return '${v.toStringAsFixed(0)} B';
  return '${v.toStringAsFixed(1)} ${units[i]}';
}

/// 秒 → 「x 天 x 小时」;不足 1 天 → 「x 小时」;不足 1 小时 → 「x 分钟」。
String formatDuration(int seconds) {
  if (seconds < 0) return '--';
  final d = seconds ~/ 86400;
  final h = (seconds % 86400) ~/ 3600;
  final m = (seconds % 3600) ~/ 60;
  if (d > 0) return '$d 天 $h 小时';
  if (h > 0) return '$h 小时';
  return '$m 分钟';
}

/// RFC3339 时间 → 本地「MM-dd HH:mm」;解析失败原样返回。
String formatTime(String rfc3339) {
  final t = DateTime.tryParse(rfc3339);
  if (t == null) return rfc3339;
  final local = t.toLocal();
  String p(int n) => n.toString().padLeft(2, '0');
  return '${p(local.month)}-${p(local.day)} ${p(local.hour)}:${p(local.minute)}';
}

/// 字节速率 → 「1.5 KB/s」「2.3 MB/s」。
String byteRate(int bytesPerSecond) {
  if (bytesPerSecond < 0) return '--';
  return '${formatBytes(bytesPerSecond)}/s';
}
