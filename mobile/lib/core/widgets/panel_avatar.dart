import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../providers.dart';
import '../theme/theme.dart';

/// 头像预设:后端仅存键('a01'..'a12'),底色与图标样式由客户端定义。
/// 色板取自 AppEntries 既有用色系(蓝/青/绿/天蓝),避开紫色系。
class AvatarPreset {
  const AvatarPreset(this.key, this.color, this.icon);

  final String key;
  final Color color;
  final IconData icon;
}

/// 12 个头像预设,键与后端契约严格一致(a01..a12)。
const kAvatarPresets = <AvatarPreset>[
  AvatarPreset('a01', Color(0xFF3D7FFF), Icons.face_rounded),
  AvatarPreset('a02', Color(0xFF14B8A6), Icons.pets_rounded),
  AvatarPreset('a03', Color(0xFF0EA5E9), Icons.rocket_launch_rounded),
  AvatarPreset('a04', Color(0xFF34C77B), Icons.star_rounded),
  AvatarPreset('a05', Color(0xFF2DD4BF), Icons.favorite_rounded),
  AvatarPreset('a06', Color(0xFF5B8DEF), Icons.eco_rounded),
  AvatarPreset('a07', Color(0xFF38BDF8), Icons.sports_esports_rounded),
  AvatarPreset('a08', Color(0xFF4ADE80), Icons.music_note_rounded),
  AvatarPreset('a09', Color(0xFF2563EB), Icons.bolt_rounded),
  AvatarPreset('a10', Color(0xFF7DA2FF), Icons.flight_rounded),
  AvatarPreset('a11', Color(0xFF0D9488), Icons.coffee_rounded),
  AvatarPreset('a12', Color(0xFF64748B), Icons.terminal_rounded),
];

AvatarPreset? avatarPresetByKey(String key) {
  for (final p in kAvatarPresets) {
    if (p.key == key) return p;
  }
  return null;
}

/// 自定义头像契约路径前缀(POST /me/avatar 成功后返回
/// `/api/v1/avatars/<uid>.png` 形态的路径)。
const kCustomAvatarPrefix = '/api/v1/avatars/';

/// avatar 三态判别:是否自定义上传头像(其余两态为 '' 默认 / a01..a12 预设)。
bool isCustomAvatar(String avatar) => avatar.startsWith(kCustomAvatarPrefix);

/// 按字节魔数嗅探上传图片 MIME(契约仅收 PNG / JPEG / WebP,WebP 不可控不支持)。
/// PNG: 0x89 0x50 4E 47;JPEG: FF D8 FF。不匹配返回 null(调用方报「不支持的图片格式」)。
String? sniffImageMime(Uint8List bytes) {
  if (bytes.length >= 4 &&
      bytes[0] == 0x89 &&
      bytes[1] == 0x50 &&
      bytes[2] == 0x4E &&
      bytes[3] == 0x47) {
    return 'image/png';
  }
  if (bytes.length >= 3 &&
      bytes[0] == 0xFF &&
      bytes[1] == 0xD8 &&
      bytes[2] == 0xFF) {
    return 'image/jpeg';
  }
  return null;
}

/// 用户头像,三态:
/// 1. 自定义路径('/api/v1/avatars/' 开头)→ 圆形网络图(serverUrl + 路径,
///    Authorization Bearer 头与 ApiClient 同源:AppStore.token);加载失败回退首字母。
/// 2. 预设键命中 → 彩色圆底 + 白色图标(5 号字系数)。
/// 3. 未命中/空 → 首字母样式(primary 圆底 + 首字母,4 号字系数)。
/// serverUrl/token 经 appStoreProvider 读取(与 ApiClient 拦截器同一来源),
/// 故消费方须在 ProviderScope 内使用。
class PanelAvatar extends ConsumerWidget {
  const PanelAvatar(this.avatarKey, this.name, this.size, {super.key});

  final String avatarKey;
  final String name;
  final double size;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (isCustomAvatar(avatarKey)) {
      final store = ref.watch(appStoreProvider);
      final serverUrl = store.serverUrl;
      if (serverUrl != null && serverUrl.isNotEmpty) {
        final token = store.token;
        return ClipOval(
          child: Image.network(
            serverUrl + avatarKey,
            width: size,
            height: size,
            fit: BoxFit.cover,
            headers: (token != null && token.isNotEmpty)
                ? {'Authorization': 'Bearer $token'}
                : null,
            // 离线/404/测试环境加载失败 → 回退首字母,不白块
            errorBuilder: (_, _, _) => _InitialAvatar(name: name, size: size),
          ),
        );
      }
    }
    final preset = avatarPresetByKey(avatarKey);
    if (preset != null) {
      return CircleAvatar(
        radius: size / 2,
        backgroundColor: preset.color,
        child: Icon(preset.icon, color: Colors.white, size: size * 0.5),
      );
    }
    return _InitialAvatar(name: name, size: size);
  }
}

/// 首字母回退态:primary 圆底 + 首字母(无名/无名渲染 '?')。
class _InitialAvatar extends StatelessWidget {
  const _InitialAvatar({required this.name, required this.size});

  final String name;
  final double size;

  @override
  Widget build(BuildContext context) {
    String initial = '?';
    if (name.isNotEmpty) initial = name.characters.first.toUpperCase();
    return CircleAvatar(
      radius: size / 2,
      backgroundColor: context.panel.primary,
      child: Text(
        initial,
        style: TextStyle(
          fontSize: size * 0.4,
          fontWeight: FontWeight.w600,
          color: Colors.white,
        ),
      ),
    );
  }
}
