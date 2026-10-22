import 'dart:io';

import 'package:device_info_plus/device_info_plus.dart';

/// 设备标识名(登录/扫码接入上报 deviceName 用):
/// Android 取机型(如 "X200"),iOS 取机型标识;取不到一律回退 "Android App"。
Future<String> deviceName() async {
  try {
    final plugin = DeviceInfoPlugin();
    if (Platform.isAndroid) {
      final info = await plugin.androidInfo;
      final model = info.model;
      if (model.isNotEmpty) return model;
    } else if (Platform.isIOS) {
      final info = await plugin.iosInfo;
      if (info.model.isNotEmpty) return info.model;
    }
    return 'Android App';
  } catch (_) {
    return 'Android App';
  }
}
