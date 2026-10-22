import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/storage/panel_server.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import '../scan/scan_page.dart';
import '../servers/servers_page.dart';

/// 绑定页(/login):App 不提供账号密码登录,唯一接入方式是扫码绑定
/// (POST /auth/app-bind,首次接入与 token 失效重绑共用同一机制)。
/// 展示已绑定服务器列表(行点击校验并切换),token 失效的行标「需重新登录」
/// 并引导扫码重绑;底部保留服务器管理次级入口。
class LoginPage extends ConsumerStatefulWidget {
  const LoginPage({super.key});

  @override
  ConsumerState<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends ConsumerState<LoginPage> {
  /// id → 是否存有 token(需要重登 = false;刷新完成前按 true 处理)
  Map<String, bool> _tokenPresence = {};

  /// 校验失败被标记需要重新绑定的服务器 id(会话级)
  final Set<String> _needsRelogin = {};

  /// 正在校验登录态的服务器 id(行内转圈,期间禁点其他行)
  String? _checkingId;
  String? _error;

  @override
  void initState() {
    super.initState();
    _refreshTokens();
  }

  Future<void> _refreshTokens() async {
    final store = ref.read(appStoreProvider);
    final presence = <String, bool>{};
    for (final s in store.servers) {
      presence[s.id] = await store.hasServerToken(s.id);
    }
    if (!mounted) return;
    setState(() => _tokenPresence = presence);
  }

  bool _needsReloginMark(PanelServer s, bool hasToken) =>
      !hasToken || _needsRelogin.contains(s.id);

  /// 行点击:先用该服务器自己的 token 调 /auth/me 校验,通过才装入活跃会话进 /home;
  /// 失败标「需重新登录」并提示扫码重绑(不改活跃会话)。
  Future<void> _useServer(PanelServer s) async {
    if (_checkingId != null) return;
    final store = ref.read(appStoreProvider);
    final token = await store.readServerToken(s.id);
    if (!mounted) return;
    setState(() {
      _checkingId = s.id;
      _error = null;
    });
    try {
      final me = await ApiClient.requestServer(
        s.url,
        'GET',
        '/auth/me',
        bearer: (token != null && token.isNotEmpty) ? token : null,
      );
      await store.upsertServer(s.copyWith(
        username: me['username'] as String?,
        role: me['role'] as String?,
      ));
      await store.switchServer(s.id);
      // 校验响应带最新头像:切换后立即就位(switchServer 已兜底清空,防串显)
      await store.setAvatar((me['avatar'] as String?) ?? '');
      _needsRelogin.remove(s.id);
      if (!mounted) return;
      context.go('/home');
    } catch (e) {
      _needsRelogin.add(s.id);
      if (!mounted) return;
      setState(() {
        _checkingId = null;
        _error =
            '「${s.name}」登录态校验失败(${e is ApiError ? e.message : e.toString()}),请扫码重新绑定';
      });
      await _refreshTokens();
    }
  }

  /// 唯一接入入口:扫码绑定(新服务器接入 / 失效服务器重绑同一入口)。
  Future<void> _openScan() async {
    await pushRoot(context, (_) => const ScanPage());
    if (!mounted) return;
    await _refreshTokens();
    if (mounted) setState(() {});
  }

  Future<void> _openServers() async {
    await pushRoot(context, (_) => const ServersPage());
    if (!mounted) return;
    await _refreshTokens();
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final servers = ref.read(appStoreProvider).servers;
    return Scaffold(
      resizeToAvoidBottomInset: true,
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 32),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  _brand(),
                  const SizedBox(height: 28),
                  if (servers.isEmpty)
                    _emptyBind(context)
                  else ...[
                    const SectionTitle(
                        icon: Icons.dns_outlined, title: '已绑定服务器'),
                    const SizedBox(height: 12),
                    for (final s in servers)
                      Padding(
                        padding: const EdgeInsets.only(bottom: 12),
                        child: _serverCard(s),
                      ),
                    if (_error != null) ...[
                      _errorBanner(),
                      const SizedBox(height: 12),
                    ],
                    FilledButton.icon(
                      onPressed: _checkingId == null ? _openScan : null,
                      icon: const Icon(Icons.qr_code_scanner, size: 20),
                      label: const Text('扫码接入'),
                    ),
                  ],
                  const SizedBox(height: 10),
                  OutlinedButton(
                    onPressed: _checkingId == null ? _openServers : null,
                    style: OutlinedButton.styleFrom(
                      foregroundColor: context.panel.textMuted,
                      side: BorderSide(color: context.panel.cardBorder),
                      minimumSize: const Size.fromHeight(44),
                    ),
                    child: const Text('管理服务器'),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  /// 空态:无已绑定服务器时,扫码主按钮放大居中 + 接入说明。
  Widget _emptyBind(BuildContext context) {
    return Column(
      children: [
        const SizedBox(height: 16),
        Container(
          width: 96,
          height: 96,
          decoration: BoxDecoration(
            color: context.panel.inputFill,
            borderRadius: BorderRadius.circular(24),
            border: Border.all(color: context.panel.cardBorder),
          ),
          child:
              Icon(Icons.qr_code_scanner, size: 44, color: context.panel.primary),
        ),
        const SizedBox(height: 20),
        Text(
          '绑定你的面板服务器',
          style: TextStyle(
              fontSize: 18, fontWeight: FontWeight.w600, color: context.panel.textPrimary),
        ),
        const SizedBox(height: 8),
        Text(
          '在面板网页端『设置 → App 接入』生成二维码,用本 App 扫码绑定',
          textAlign: TextAlign.center,
          style: TextStyle(fontSize: 13, height: 1.5, color: context.panel.textMuted),
        ),
        const SizedBox(height: 28),
        FilledButton.icon(
          onPressed: _openScan,
          icon: const Icon(Icons.qr_code_scanner, size: 22),
          label: const Text('扫码接入', style: TextStyle(fontSize: 16)),
          style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(52)),
        ),
      ],
    );
  }

  Widget _serverCard(PanelServer s) {
    final hasToken = _tokenPresence[s.id] ?? true;
    final relogin = _needsReloginMark(s, hasToken);
    final active = ref.read(appStoreProvider).activeServerId == s.id;
    final checking = _checkingId == s.id;
    return PanelCard(
      onTap: _checkingId == null ? () => _useServer(s) : null,
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  s.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: Theme.of(context).textTheme.titleMedium,
                ),
              ),
              if (active) ...[
                _badge('当前', context.panel.primary),
                const SizedBox(width: 6),
              ],
              _badge(
                  relogin ? '需重新登录' : '正常',
                  relogin ? context.panel.error : context.panel.success),
              const SizedBox(width: 8),
              if (checking)
                const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              else
                Icon(Icons.chevron_right,
                    size: 20, color: context.panel.textMuted),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            s.url,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: monoStyle(fontSize: 12, color: context.panel.textMuted),
          ),
          if (relogin) ...[
            const SizedBox(height: 12),
            Align(
              alignment: Alignment.centerRight,
              child: OutlinedButton.icon(
                onPressed: _checkingId == null ? _openScan : null,
                icon: const Icon(Icons.qr_code_scanner, size: 16),
                label: const Text('重新绑定'),
                style: OutlinedButton.styleFrom(
                  foregroundColor: context.panel.error,
                  side: BorderSide(color: context.panel.error.withValues(alpha: 0.4)),
                  minimumSize: const Size(0, 36),
                  padding: const EdgeInsets.symmetric(horizontal: 14),
                  textStyle:
                      const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _badge(String text, Color color) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(text, style: TextStyle(fontSize: 11, height: 1.3, color: color)),
    );
  }

  Widget _errorBanner() {
    return Container(
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: context.panel.error.withValues(alpha: 0.1),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: context.panel.error.withValues(alpha: 0.35)),
      ),
      child: Text(
        _error!,
        style: TextStyle(fontSize: 13, color: context.panel.error),
      ),
    );
  }

  Widget _brand() {
    return Column(
      children: [
        Container(
          width: 64,
          height: 64,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(18),
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [context.panel.primary, Color(0xFF6FA1FF)],
            ),
          ),
          child: const Icon(Icons.dns_outlined, color: Colors.white, size: 32),
        ),
        const SizedBox(height: 14),
        Text('LitePanel',
            style: Theme.of(context)
                .textTheme
                .displaySmall
                ?.copyWith(fontWeight: FontWeight.w700)),
        const SizedBox(height: 4),
        Text('轻量服务器管理面板',
            style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
      ],
    );
  }
}
