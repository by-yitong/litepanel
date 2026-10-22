import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:image_picker/image_picker.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:path_provider/path_provider.dart';

import '../../core/providers.dart';
import '../../core/settings/app_settings.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'color_wheel_sheet.dart';

/// 预设主色板(禁紫/琥珀/绿系):默认蓝与 B1 默认主色同值。
const List<({String label, Color color})> kPrimaryPresets = [
  (label: '默认蓝', color: Color(0xFF3D7FFF)),
  (label: '青色', color: Color(0xFF06B6D4)),
  (label: '天蓝', color: Color(0xFF0EA5E9)),
  (label: '红色', color: Color(0xFFE5484D)),
  (label: '玫红', color: Color(0xFFD6336C)),
];

/// 背景图落地文件扩展名(拷贝前清旧文件也按此列表扫)。
const List<String> kBgExts = ['png', 'jpg', 'jpeg', 'webp'];

/// App 设置页:外观(亮暗模式 / 主题色)/ 背景图(选择 / 透明度 / 移除)/ 关于。
/// 写侧统一:先改 appSettingsProvider 即时生效,再 store.setSettings 持久化;
/// 全部经 AppSettings.copyWith(哨兵参数,可显式置 null 回默认)。
class AppSettingsPage extends ConsumerStatefulWidget {
  const AppSettingsPage({super.key});

  @override
  ConsumerState<AppSettingsPage> createState() => _AppSettingsPageState();
}

class _AppSettingsPageState extends ConsumerState<AppSettingsPage> {
  String _version = '';

  @override
  void initState() {
    super.initState();
    _loadVersion();
  }

  Future<void> _loadVersion() async {
    try {
      final info = await PackageInfo.fromPlatform();
      if (!mounted) return;
      setState(() => _version = '${info.version} (${info.buildNumber})');
    } catch (_) {
      // 取不到版本号保持空,界面显示占位
    }
  }

  /// 写侧统一模式:即时生效 + 持久化。
  Future<void> _update(AppSettings s2) async {
    ref.read(appSettingsProvider.notifier).state = s2;
    await ref.read(appStoreProvider).setSettings(s2);
  }

  // ---- 外观:主题色 ----

  /// 预设点选:默认蓝 = 清空自定义主色(回 B1 默认),其余写入对应色值。
  Future<void> _applyPreset(Color color, {required bool isDefault}) async {
    final cur = ref.read(appSettingsProvider);
    await _update(
        cur.copyWith(primaryColor: isDefault ? null : color));
  }

  Future<void> _resetPrimary() async {
    final cur = ref.read(appSettingsProvider);
    if (cur.primaryColor == null) return; // 已是默认
    await _update(cur.copyWith(primaryColor: null));
  }

  Future<void> _pickCustomColor() async {
    final initial = ref.read(appSettingsProvider).primaryColor;
    final color =
        await ColorWheelSheet.show(context, initial: initial);
    if (color == null || !mounted) return; // 取消
    final cur = ref.read(appSettingsProvider);
    await _update(cur.copyWith(primaryColor: color));
  }

  // ---- 背景图 ----

  /// 相册选图(1440/q85)→ 拷贝为文档目录 app_bg.<按原扩展名>;拷前删旧 app_bg.*。
  Future<void> _pickBackground() async {
    final messenger = ScaffoldMessenger.of(context);
    XFile? picked;
    try {
      picked = await ImagePicker().pickImage(
        source: ImageSource.gallery,
        maxWidth: 1440,
        imageQuality: 85,
      );
    } catch (_) {
      picked = null;
    }
    if (picked == null) return; // 用户取消
    try {
      final dir = await getApplicationDocumentsDirectory();
      final dot = picked.path.lastIndexOf('.');
      final rawExt =
          dot >= 0 ? picked.path.substring(dot + 1).toLowerCase() : '';
      final ext = kBgExts.contains(rawExt) ? rawExt : 'jpg';
      final dest = File('${dir.path}/app_bg.$ext');
      await _deleteBgFiles(dir.path);
      await File(picked.path).copy(dest.path);
      final cur = ref.read(appSettingsProvider);
      await _update(cur.copyWith(bgPath: dest.path));
    } catch (_) {
      if (!mounted) return;
      messenger.showSnackBar(
          const SnackBar(content: Text('背景图保存失败')));
    }
  }

  /// 移除背景图:确认后删文件 + bgPath 置 null。
  Future<void> _removeBackground() async {
    final ok = await ConfirmSheet.show(context,
        title: '移除背景图?', danger: true, confirmLabel: '移除');
    if (!ok || !mounted) return;
    final old = ref.read(appSettingsProvider).bgPath;
    final cur = ref.read(appSettingsProvider);
    await _update(cur.copyWith(bgPath: null));
    try {
      final dir = await getApplicationDocumentsDirectory();
      await _deleteBgFiles(dir.path);
      if (old != null && !kBgExts.any((e) => old == '${dir.path}/app_bg.$e')) {
        final f = File(old);
        if (await f.exists()) await f.delete();
      }
    } catch (_) {
      // 文件删不掉不影响设置生效
    }
  }

  /// 清掉文档目录下所有旧 app_bg.*,避免残留。
  Future<void> _deleteBgFiles(String dirPath) async {
    for (final e in kBgExts) {
      final f = File('$dirPath/app_bg.$e');
      if (await f.exists()) await f.delete();
    }
  }

  // ---- 界面 ----

  @override
  Widget build(BuildContext context) {
    final s = ref.watch(appSettingsProvider);
    final cur = s.primaryColor;
    final curInPresets = kPrimaryPresets.any((p) => p.color == cur);
    final customSelected = cur != null && !curInPresets;
    final hasBg = s.bgPath != null && s.bgPath!.isNotEmpty;

    return Scaffold(
      appBar: AppBar(title: const Text('设置')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [
          // ---- 外观 ----
          PanelSection(
            icon: Icons.palette_outlined,
            title: '外观',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('亮暗模式',
                    style:
                        TextStyle(fontSize: 13, color: context.panel.textMuted)),
                const SizedBox(height: 8),
                SegmentedButton<ThemeMode>(
                  showSelectedIcon: false,
                  style: ButtonStyle(
                    side: WidgetStatePropertyAll(
                        BorderSide(color: context.panel.cardBorder)),
                    backgroundColor: WidgetStateProperty.resolveWith((states) =>
                        states.contains(WidgetState.selected)
                            ? context.panel.primary
                            : context.panel.inputFill),
                    foregroundColor: WidgetStateProperty.resolveWith((states) =>
                        states.contains(WidgetState.selected)
                            ? Colors.white
                            : context.panel.textPrimary),
                  ),
                  segments: const [
                    ButtonSegment(
                        value: ThemeMode.system, label: Text('跟随系统')),
                    ButtonSegment(value: ThemeMode.light, label: Text('浅色')),
                    ButtonSegment(value: ThemeMode.dark, label: Text('深色')),
                  ],
                  selected: {s.themeMode},
                  onSelectionChanged: (v) => _update(s.copyWith(themeMode: v.first)),
                ),
                const SizedBox(height: 16),
                Text('主题色',
                    style:
                        TextStyle(fontSize: 13, color: context.panel.textMuted)),
                const SizedBox(height: 12),
                Wrap(
                  spacing: 14,
                  runSpacing: 14,
                  children: [
                    for (final (i, p) in kPrimaryPresets.indexed)
                      _PresetSwatch(
                        color: p.color,
                        selected: i == 0
                            ? (cur == null || cur == p.color)
                            : cur == p.color,
                        onTap: () => _applyPreset(p.color, isDefault: i == 0),
                      ),
                    _CustomSwatch(
                      selected: customSelected,
                      onTap: _pickCustomColor,
                    ),
                  ],
                ),
                const SizedBox(height: 4),
                Align(
                  alignment: Alignment.centerLeft,
                  child: TextButton(
                    onPressed:
                        cur == null ? null : () => _resetPrimary(),
                    child: const Text('恢复默认主色'),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          // ---- 背景图 ----
          PanelSection(
            icon: Icons.image_outlined,
            title: '背景图',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    _BgThumbnail(path: hasBg ? s.bgPath : null),
                    const SizedBox(width: 14),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          OutlinedButton.icon(
                            onPressed: _pickBackground,
                            icon: const Icon(Icons.photo_library_outlined,
                                size: 18),
                            label: const Text('选择图片'),
                            style: OutlinedButton.styleFrom(
                              foregroundColor: context.panel.textPrimary,
                              side: BorderSide(color: context.panel.cardBorder),
                              minimumSize: const Size.fromHeight(42),
                              shape: RoundedRectangleBorder(
                                  borderRadius: BorderRadius.circular(12)),
                            ),
                          ),
                          if (hasBg) ...[
                            const SizedBox(height: 8),
                            Align(
                              alignment: Alignment.centerLeft,
                              child: TextButton(
                                onPressed: _removeBackground,
                                style: TextButton.styleFrom(
                                  foregroundColor: context.panel.error,
                                  padding: const EdgeInsets.symmetric(
                                      horizontal: 12),
                                  minimumSize: const Size.fromHeight(36),
                                ),
                                child: const Text('移除背景图'),
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Row(
                  children: [
                    Text('透明度',
                        style: TextStyle(
                            fontSize: 13, color: context.panel.textMuted)),
                    Expanded(
                      child: Slider(
                        min: 0.05,
                        max: 0.90,
                        value: s.bgOpacity.clamp(0.05, 0.90),
                        // 拖动帧只改内存即时预览;松手才落盘,避免每帧写偏好 JSON
                        onChanged: hasBg
                            ? (v) => ref.read(appSettingsProvider.notifier).state =
                                s.copyWith(bgOpacity: v)
                            : null,
                        onChangeEnd: hasBg
                            ? (_) => _update(ref.read(appSettingsProvider))
                            : null,
                      ),
                    ),
                    SizedBox(
                      width: 44,
                      child: Text('${(s.bgOpacity * 100).round()}%',
                          textAlign: TextAlign.end,
                          style: TextStyle(
                              fontSize: 13, color: context.panel.textMuted)),
                    ),
                  ],
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          // ---- 关于 ----
          PanelSection(
            icon: Icons.info_outline,
            title: '关于',
            child: Column(
              children: [
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  dense: true,
                  leading: Icon(Icons.apps_outlined,
                      size: 20, color: context.panel.textMuted),
                  title:
                      const Text('应用名', style: TextStyle(fontSize: 14)),
                  trailing: Text('LitePanel',
                      style: TextStyle(
                          fontSize: 13, color: context.panel.textMuted)),
                ),
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  dense: true,
                  leading: Icon(Icons.tag_outlined,
                      size: 20, color: context.panel.textMuted),
                  title: const Text('版本', style: TextStyle(fontSize: 14)),
                  trailing: Text(
                      _version.isEmpty ? '—' : _version,
                      style: TextStyle(
                          fontSize: 13, color: context.panel.textMuted)),
                ),
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  dense: true,
                  leading: Icon(Icons.description_outlined,
                      size: 20, color: context.panel.textMuted),
                  title:
                      const Text('开源许可', style: TextStyle(fontSize: 14)),
                  trailing: Icon(Icons.chevron_right,
                      size: 20, color: context.panel.textMuted),
                  onTap: () => showLicensePage(
                    context: context,
                    applicationName: 'LitePanel',
                    applicationVersion: _version,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// 预设主色圆钮:选中时加描边 + 勾。
class _PresetSwatch extends StatelessWidget {
  const _PresetSwatch({
    required this.color,
    required this.selected,
    required this.onTap,
  });

  final Color color;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        width: 40,
        height: 40,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: color,
          border: Border.all(
            color: selected ? context.panel.textPrimary : context.panel.cardBorder,
            width: selected ? 2.5 : 1,
          ),
        ),
        child: selected
            ? const Icon(Icons.check, size: 18, color: Colors.white)
            : null,
      ),
    );
  }
}

/// 「+ 自定义」圆钮:打开色轮弹层;当前主色为非预设自定义色时选中。
class _CustomSwatch extends StatelessWidget {
  const _CustomSwatch({required this.selected, required this.onTap});

  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        width: 40,
        height: 40,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: context.panel.inputFill,
          border: Border.all(
            color:
                selected ? context.panel.textPrimary : context.panel.cardBorder,
            width: selected ? 2.5 : 1,
          ),
        ),
        child: Icon(Icons.add,
            size: 18, color: context.panel.textPrimary),
      ),
    );
  }
}

/// 当前背景图缩略:64 高圆角 12;无图/读不到时回退灰块。
class _BgThumbnail extends StatelessWidget {
  const _BgThumbnail({required this.path});

  final String? path;

  @override
  Widget build(BuildContext context) {
    return ClipRRect(
      borderRadius: BorderRadius.circular(12),
      child: SizedBox(
        width: 96,
        height: 64,
        child: path == null
            ? _fallback(context, Icons.image_outlined)
            : Image.file(
                File(path!),
                fit: BoxFit.cover,
                errorBuilder: (_, _, _) =>
                    _fallback(context, Icons.broken_image_outlined),
              ),
      ),
    );
  }

  Widget _fallback(BuildContext context, IconData icon) => Container(
        color: context.panel.ringTrack,
        alignment: Alignment.center,
        child: Icon(icon, size: 22, color: context.panel.textMuted),
      );
}
