import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:image_picker/image_picker.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'devices_page.dart';

/// 个人设置页:头像更换 + 账号安全(修改密码 / 登录设备)。
/// 原抽屉里的 _changePassword / _pickAvatar / _AvatarPickerSheet 原样迁入;
/// 退出登录与服务器切换仍在抽屉,不在此页。
class ProfileSettingsPage extends ConsumerStatefulWidget {
  const ProfileSettingsPage({super.key});

  @override
  ConsumerState<ProfileSettingsPage> createState() =>
      _ProfileSettingsPageState();
}

class _ProfileSettingsPageState extends ConsumerState<ProfileSettingsPage> {
  Future<void> _changePassword() async {
    var ok = false;
    final oldCtrl = TextEditingController();
    final newCtrl = TextEditingController();
    final confirmCtrl = TextEditingController();
    final api = ref.read(apiClientProvider);
    await FormSheet.show(
      context,
      title: '修改密码',
      submitLabel: '修改',
      children: [
        TextFormField(
          controller: oldCtrl,
          obscureText: true,
          decoration: const InputDecoration(hintText: '旧密码'),
          validator: (v) => (v == null || v.isEmpty) ? '请输入旧密码' : null,
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: newCtrl,
          obscureText: true,
          decoration: const InputDecoration(hintText: '新密码(至少 8 位)'),
          validator: (v) =>
              (v == null || v.length < 8) ? '新密码长度至少 8 位' : null,
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: confirmCtrl,
          obscureText: true,
          decoration: const InputDecoration(hintText: '确认新密码'),
          validator: (v) => (v != newCtrl.text) ? '两次输入的新密码不一致' : null,
        ),
      ],
      onSubmit: () async {
        await api.post('/settings/password', body: {
          'oldPassword': oldCtrl.text,
          'newPassword': newCtrl.text,
        });
        ok = true;
      },
    );
    if (!ok || !mounted) return;
    ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(const SnackBar(content: Text('密码已修改')));
  }

  /// 头像选择:底部弹层(上传自定义 + 默认 + 12 预设),预设点选 PUT /me/profile,
  /// 上传走 POST /me/avatar。
  Future<void> _pickAvatar() async {
    await showModalBottomSheet<void>(
      context: context,
      builder: (sheetContext) => const _AvatarPickerSheet(),
    );
    if (mounted) setState(() {}); // 弹层内可能已改 avatar,重读 store
  }

  @override
  Widget build(BuildContext context) {
    final store = ref.watch(appStoreProvider);
    final isAdmin = store.role == 'admin';

    return Scaffold(
      appBar: AppBar(title: const Text('个人设置')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [
          // ---- 头像与账号信息 ----
          PanelCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    InkWell(
                      onTap: _pickAvatar,
                      borderRadius: BorderRadius.circular(999),
                      child: PanelAvatar(store.avatar, store.username ?? '', 72),
                    ),
                    const SizedBox(width: 16),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(store.username ?? '--',
                              style: Theme.of(context).textTheme.titleLarge),
                          const SizedBox(height: 4),
                          Text(isAdmin ? '管理员' : '普通用户',
                              style: TextStyle(
                                  fontSize: 12, color: context.panel.textMuted)),
                        ],
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Text('点击头像可更换',
                    style: TextStyle(
                        fontSize: 11, color: context.panel.textMuted)),
              ],
            ),
          ),
          const SizedBox(height: 12),
          // ---- 账号安全 ----
          PanelSection(
            icon: Icons.password_outlined,
            title: '账号安全',
            child: Column(
              children: [
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  dense: true,
                  leading: Icon(Icons.lock_outline,
                      size: 20, color: context.panel.textMuted),
                  title: const Text('修改密码', style: TextStyle(fontSize: 14)),
                  trailing: Icon(Icons.chevron_right,
                      size: 20, color: context.panel.textMuted),
                  onTap: _changePassword,
                ),
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  dense: true,
                  leading: Icon(Icons.devices_outlined,
                      size: 20, color: context.panel.textMuted),
                  title: const Text('登录设备', style: TextStyle(fontSize: 14)),
                  trailing: Icon(Icons.chevron_right,
                      size: 20, color: context.panel.textMuted),
                  onTap: () => pushRoot(context, (_) => const DevicesPage()),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// 头像选择弹层:顶部「上传自定义头像」入口 + 4 列网格(首项「默认」首字母,
/// 其余 12 预设);当前项打勾。上传走相册选图 → POST /me/avatar(base64)。
class _AvatarPickerSheet extends ConsumerStatefulWidget {
  const _AvatarPickerSheet();

  @override
  ConsumerState<_AvatarPickerSheet> createState() => _AvatarPickerSheetState();
}

class _AvatarPickerSheetState extends ConsumerState<_AvatarPickerSheet> {
  bool _uploading = false; // 上传中防重复点击

  /// 预设/默认选择:PUT /me/profile 存键。
  Future<void> _select(String key) async {
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ref.read(apiClientProvider).put('/me/profile', body: {'avatar': key});
      await ref.read(appStoreProvider).setAvatar(key);
      ref.invalidate(meProvider); // 首页头像即时刷新
      if (mounted) Navigator.of(context).pop();
    } catch (e) {
      messenger.showSnackBar(SnackBar(
        content: Text(e is ApiError ? e.message : '保存失败'),
      ));
    }
  }

  /// 自定义上传:相册选图(256px/q85)→ 嗅探 mime → POST /me/avatar(base64)。
  Future<void> _upload() async {
    if (_uploading) return;
    final messenger = ScaffoldMessenger.of(context);
    setState(() => _uploading = true);
    try {
      final picked = await ImagePicker().pickImage(
        source: ImageSource.gallery,
        maxWidth: 256,
        maxHeight: 256,
        imageQuality: 85,
      );
      if (picked == null) return; // 用户取消,不算失败
      final bytes = await picked.readAsBytes();
      final mime = sniffImageMime(bytes);
      if (mime == null) {
        messenger.showSnackBar(
            const SnackBar(content: Text('不支持的图片格式')));
        return;
      }
      final res = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
        '/me/avatar',
        body: {'data': base64Encode(bytes), 'mime': mime},
      );
      await ref
          .read(appStoreProvider)
          .setAvatar((res['avatar'] as String?) ?? '');
      ref.invalidate(meProvider); // 首页/抽屉头像即时刷新
      if (mounted) Navigator.of(context).pop();
      messenger.showSnackBar(const SnackBar(content: Text('头像已更新')));
    } catch (e) {
      messenger.showSnackBar(SnackBar(
        content: Text(e is ApiError ? e.message : '上传失败'),
      ));
    } finally {
      if (mounted) setState(() => _uploading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = ref.watch(appStoreProvider);
    final active = store.avatar;
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Text('选择头像',
                  textAlign: TextAlign.center,
                  style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600)),
            ),
            const SizedBox(height: 8),
            _UploadEntry(
              uploading: _uploading,
              active: active,
              username: store.username ?? '',
              onTap: _upload,
            ),
            const SizedBox(height: 10),
            _ResetEntry(
              selected: active.isEmpty,
              username: store.username ?? '',
              onTap: () => _select(''),
            ),
          ],
        ),
      ),
    );
  }
}

/// 顶部上传入口:整行深色卡(图标 + 标题/副标题),与抽屉菜单卡同款样式;
/// 当前已是自定义头像时右侧显示 48 缩略图并打勾;上传中转圈防重复点击。
class _UploadEntry extends StatelessWidget {
  const _UploadEntry({
    required this.uploading,
    required this.active,
    required this.username,
    required this.onTap,
  });

  final bool uploading;
  final String active;
  final String username;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: uploading ? null : onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        decoration: BoxDecoration(
          color: context.panel.inputFill,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: context.panel.cardBorder),
        ),
        child: Row(
          children: [
            Container(
              width: 48,
              height: 48,
              decoration: BoxDecoration(
                color: context.panel.ringTrack,
                shape: BoxShape.circle,
                border: Border.all(color: context.panel.cardBorder),
              ),
              child: uploading
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: Padding(
                        padding: EdgeInsets.all(4),
                        child: CircularProgressIndicator(strokeWidth: 2),
                      ),
                    )
                  : Icon(Icons.add_a_photo_outlined,
                      size: 22, color: context.panel.textPrimary),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('上传自定义头像',
                      style: TextStyle(fontSize: 15)),
                  const SizedBox(height: 2),
                  Text('从相册选择图片',
                      style: TextStyle(
                          fontSize: 11, color: context.panel.textMuted)),
                ],
              ),
            ),
            if (!uploading && isCustomAvatar(active))
              Stack(
                clipBehavior: Clip.none,
                children: [
                  PanelAvatar(active, username, 48),
                  const _CheckBadge(),
                ],
              ),
          ],
        ),
      ),
    );
  }
}

/// 「恢复默认」行:与上传入口同款深色行卡;选中(当前为默认首字母)时打勾。
class _ResetEntry extends StatelessWidget {
  const _ResetEntry({
    required this.selected,
    required this.username,
    required this.onTap,
  });

  final bool selected;
  final String username;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        decoration: BoxDecoration(
          color: context.panel.inputFill,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: context.panel.cardBorder),
        ),
        child: Row(
          children: [
            Stack(
              clipBehavior: Clip.none,
              children: [
                PanelAvatar('', username, 48),
                if (selected) const _CheckBadge(),
              ],
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('恢复默认', style: TextStyle(fontSize: 15)),
                  const SizedBox(height: 2),
                  Text('使用首字母头像',
                      style: TextStyle(
                          fontSize: 11, color: context.panel.textMuted)),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// 当前项右上角勾选角标(弹层网格项与上传入口共用)。
class _CheckBadge extends StatelessWidget {
  const _CheckBadge();

  @override
  Widget build(BuildContext context) {
    return Positioned(
      top: -2,
      right: -2,
      child: Container(
        width: 18,
        height: 18,
        decoration: BoxDecoration(
          color: context.panel.primary,
          shape: BoxShape.circle,
        ),
        child: const Icon(Icons.check, size: 12, color: Colors.white),
      ),
    );
  }
}

/// 弹层网格项:头像预览 + (首项)小标签,当前项右上角勾选。
