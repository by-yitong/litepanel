import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:image_picker/image_picker.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import '../../core/api/api_client.dart';
import '../../core/device/device_info.dart';
import '../../core/providers.dart';
import '../../core/storage/panel_server.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/panel_qr.dart';
import 'bind_wait.dart';

/// 扫码页:识别面板二维码并按类型分发。
/// - litepanel://bind  → 直接 POST {u}/api/v1/auth/app-bind 发起绑定(挂起),
///   每 2s 轮询 GET /auth/app-bind/:bindId 等面板端批准;approved 携一次性凭据
///   → 落库进首页;denied/expired 提示后可重扫;
/// - litepanel://login → 找 url 匹配的已登录服务器,携其 token 确认网页端登录。
/// 同一内容只处理一次(处理即停流);取消/失败后可重新扫描。
class ScanPage extends ConsumerStatefulWidget {
  const ScanPage({super.key});

  @override
  ConsumerState<ScanPage> createState() => _ScanPageState();
}

class _ScanPageState extends ConsumerState<ScanPage> {
  static const _settingsChannel = MethodChannel('litepanel/app_settings');

  final _controller = MobileScannerController(autoStart: true);
  bool _handled = false; // 防重复触发:识别出一帧即停流
  bool _busy = false;

  // ---- bind 等待授权态 ----
  Timer? _waitTimer; // 1s 节拍:倒计时 + 每 2 拍轮询一次
  int _waitTicks = 0;
  bool _waitCancelled = true; // 轮询取消标志(初始 true = 不在等待中)
  bool _waitSheetOpen = false;
  bool _bindApproved = false; // 已批准即将离页,sheet 关闭时无需恢复扫描
  String? _bindUrl;
  String? _bindId;
  String? _bindPanelName;
  DateTime? _waitDeadline;
  final ValueNotifier<Duration?> _waitRemaining = ValueNotifier(null);
  Future<void>? _waitSheetFuture;

  @override
  void dispose() {
    _waitCancelled = true;
    _waitTimer?.cancel();
    _waitRemaining.dispose();
    // controller.dispose 返回 Future,State.dispose 中无法 await;吞掉异常即可。
    unawaited(_controller.dispose().catchError((_) {}));
    super.dispose();
  }

  void _onDetect(BarcodeCapture capture) {
    if (_handled || _busy) return;
    final raw = capture.barcodes
        .map((b) => b.rawValue)
        .firstWhere((v) => v != null && v.isNotEmpty, orElse: () => null);
    if (raw == null) return;
    _handled = true;
    _controller.stop().catchError((_) {});
    final qr = parsePanelQr(raw);
    if (qr == null) {
      _showMessageSheet(
        icon: Icons.qr_code_scanner,
        title: '不是有效的面板二维码',
        subtitle: '请在面板网页端生成接入或登录二维码后重试',
      );
      return;
    }
    switch (qr) {
      case PanelBindQr(:final url, :final ticket, :final name):
        _doBind(url: url, ticket: ticket, name: name);
      case PanelLoginQr(:final url, :final qrId):
        _handleLoginQr(url: url, qrId: qrId);
    }
  }

  /// 从相册选图识别二维码:命中走 [_onDetect] 同一条解析/分发链。
  /// 取消选图静默返回;未识别到给出提示(相机全程未停,无需恢复)。
  Future<void> _pickFromGallery() async {
    if (_handled || _busy) return;
    final XFile? img;
    try {
      img = await ImagePicker().pickImage(source: ImageSource.gallery);
    } catch (_) {
      if (!mounted) return;
      _showMessageSheet(
        icon: Icons.error_outline,
        title: '打开相册失败',
        subtitle: '请检查相册权限后重试',
      );
      return;
    }
    if (img == null || !mounted) return; // 用户取消
    final BarcodeCapture? capture;
    try {
      capture = await _controller.analyzeImage(img.path);
    } catch (_) {
      if (!mounted) return;
      _showMessageSheet(
        icon: Icons.error_outline,
        title: '图片识别失败',
        subtitle: '请换一张清晰的二维码截图重试',
      );
      return;
    }
    if (!mounted) return;
    if (capture == null || capture.barcodes.isEmpty) {
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(const SnackBar(content: Text('未识别到二维码')));
      return;
    }
    _onDetect(capture);
  }

  // ---- bind:接入新服务器(扫码直接发起,网页端授权后才生效) ----

  Future<void> _doBind({required String url, required String ticket, String? name}) async {
    setState(() => _busy = true);
    final device = await deviceName();
    try {
      // 两段式授权第一段:发起绑定(挂起),面板返回 bindId 供轮询
      final res = await ApiClient.requestServer(url, 'POST', '/auth/app-bind',
          body: {'ticket': ticket, 'deviceName': device});
      if (!mounted) return;
      final bindId = res['bindId'];
      if (bindId is! String || bindId.isEmpty) {
        setState(() => _busy = false);
        _showMessageSheet(
          icon: Icons.error_outline,
          title: '接入失败',
          subtitle: '面板响应缺少 bindId',
        );
        return;
      }
      final deadline = parseBindExpiresAt(res['expiresAt']);
      if (isBindWaitDeadlinePassed(deadline, DateTime.now())) {
        // 扫到的是早已过期的二维码:不发轮询,直接按过期提示
        setState(() => _busy = false);
        _showMessageSheet(
          icon: Icons.timer_off_outlined,
          title: '二维码已失效',
          subtitle: '请在面板网页端重新生成',
        );
        return;
      }
      _startBindWait(
        url: url,
        bindId: bindId,
        panelName: name ?? hostOfUrl(url),
        device: device,
        deadline: deadline,
      );
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() => _busy = false);
      _showMessageSheet(
        icon: Icons.error_outline,
        title: e.code == 400 ? '二维码已失效' : '接入失败',
        subtitle: e.message,
      );
    } catch (e) {
      if (!mounted) return;
      setState(() => _busy = false);
      _showMessageSheet(icon: Icons.error_outline, title: '接入失败', subtitle: e.toString());
    }
  }

  // ---- bind:等待面板端授权(轮询状态机) ----

  void _startBindWait({
    required String url,
    required String bindId,
    required String panelName,
    required String device,
    required DateTime? deadline,
  }) {
    _bindApproved = false;
    _waitCancelled = false;
    _waitTicks = 0;
    _bindUrl = url;
    _bindId = bindId;
    _bindPanelName = panelName;
    _waitDeadline = deadline;
    _updateRemaining();
    _waitTimer?.cancel();
    _waitTimer = Timer.periodic(const Duration(seconds: 1), (_) => _onWaitTick());
    final sheetCtx = context;
    _waitSheetOpen = true;
    _waitSheetFuture = showModalBottomSheet<void>(
      context: sheetCtx,
      isDismissible: false,
      enableDrag: false,
      builder: (sheetInnerCtx) => _ScanWaitSheet(
        panelName: panelName,
        url: url,
        device: device,
        remaining: _waitRemaining,
        onCancel: () => Navigator.of(sheetInnerCtx).pop(),
      ),
    );
    // 任何方式关闭(取消/系统返回/程序关闭)都确保轮询停止
    unawaited(_waitSheetFuture!.whenComplete(_onWaitSheetClosed));
  }

  void _onWaitTick() {
    if (_waitCancelled || !mounted) return;
    _waitTicks++;
    _updateRemaining();
    if (isBindWaitDeadlinePassed(_waitDeadline, DateTime.now())) {
      _stopPolling();
      unawaited(_showWaitResult(
        icon: Icons.timer_off_outlined,
        title: '二维码已失效',
        subtitle: '请在面板网页端重新生成',
      ));
      return;
    }
    if (_waitTicks % 2 == 0) unawaited(_pollBindStatus()); // 2s 轮询
  }

  void _updateRemaining() {
    final d = _waitDeadline;
    if (d == null) {
      _waitRemaining.value = null;
      return;
    }
    final r = d.difference(DateTime.now());
    _waitRemaining.value = r.isNegative ? Duration.zero : r;
  }

  /// 停轮询;等待授权 sheet 的关闭统一走 [_onWaitSheetClosed](幂等)。
  void _stopPolling() {
    _waitCancelled = true;
    _waitTimer?.cancel();
    _waitTimer = null;
  }

  Future<void> _pollBindStatus() async {
    final url = _bindUrl;
    final id = _bindId;
    if (url == null || id == null) return;
    Map<String, dynamic> data;
    try {
      data = await ApiClient.requestServer(url, 'GET', '/auth/app-bind/$id');
    } catch (_) {
      return; // 瞬态网络失败:继续等待,expiresAt 截止兜底
    }
    if (_waitCancelled || !mounted) return;
    _handleBindDecision(decideBindPoll(data));
  }

  void _handleBindDecision(BindWaitDecision decision) {
    switch (decision) {
      case BindWaitContinue():
        break; // 继续等待下一拍
      case BindWaitApproved(:final payload):
        _bindApproved = true;
        _stopPolling();
        unawaited(_consumeApproval(payload));
      case BindWaitDenied():
        _stopPolling();
        unawaited(_showWaitResult(
          icon: Icons.do_disturb_alt,
          title: '面板端拒绝了该设备',
          subtitle: '可重新扫码发起绑定',
        ));
      case BindWaitExpired():
        _stopPolling();
        unawaited(_showWaitResult(
          icon: Icons.timer_off_outlined,
          title: '二维码已失效',
          subtitle: '请在面板网页端重新生成',
        ));
      case BindWaitInvalid(:final message):
        _stopPolling();
        unawaited(_showWaitResult(icon: Icons.error_outline, title: '接入失败', subtitle: message));
    }
  }

  /// 先关闭「等待授权」sheet,待其完全关闭后再展示结果提示(避免两层弹层叠放)。
  Future<void> _showWaitResult({
    required IconData icon,
    required String title,
    String? subtitle,
  }) async {
    final sheetFuture = _waitSheetFuture;
    if (mounted && _waitSheetOpen && sheetFuture != null) {
      Navigator.of(context).pop();
      await sheetFuture;
    }
    if (!mounted) return;
    _showMessageSheet(icon: icon, title: title, subtitle: subtitle);
  }

  /// approved 消费一次性凭据载荷:关 sheet → 落库(与原直接绑定同一 saveActiveServer 路径)→ 进首页。
  Future<void> _consumeApproval(Map<String, dynamic> payload) async {
    final url = _bindUrl;
    final panelName = _bindPanelName;
    try {
      final sheetFuture = _waitSheetFuture;
      if (mounted && _waitSheetOpen && sheetFuture != null) {
        Navigator.of(context).pop();
        await sheetFuture;
      }
      if (url == null) throw ApiError(-1, '缺少服务器地址');
      final store = ref.read(appStoreProvider);
      await store.setServerUrl(url);
      await store.setToken(payload['token'] as String?);
      await store.setUsername(payload['username'] as String?);
      await store.setRole(payload['role'] as String?);
      final saved = await store.saveActiveServer(name: panelName);
      if (!mounted) return;
      final messenger = ScaffoldMessenger.of(context);
      _leaveToHome();
      messenger.showSnackBar(
        SnackBar(content: Text('已接入 ${saved?.name ?? hostOfUrl(url)}')),
      );
    } catch (e) {
      if (!mounted) return;
      // 凭据落库失败:sheet 已关且 _bindApproved=true 不会自动复位,这里显式退出等待态
      setState(() => _busy = false);
      _showMessageSheet(icon: Icons.error_outline, title: '接入失败', subtitle: e.toString());
    }
  }

  /// 等待授权 sheet 关闭(取消/系统返回/程序关闭)的统一收尾:停轮询、退出等待态。
  /// approved 离页场景不恢复扫描(_bindApproved),其余恢复相机可重扫。
  void _onWaitSheetClosed() {
    _waitSheetOpen = false;
    _waitSheetFuture = null;
    _stopPolling();
    _bindId = null;
    _bindUrl = null;
    _bindPanelName = null;
    _waitDeadline = null;
    if (mounted && !_bindApproved) {
      setState(() => _busy = false);
      _resume();
    }
  }

  // ---- login:确认网页端登录 ----

  Future<void> _handleLoginQr({required String url, required String qrId}) async {
    final store = ref.read(appStoreProvider);
    final target =
        store.servers.where((s) => normalizeServerUrl(s.url) == normalizeServerUrl(url)).firstOrNull;
    final token = target == null ? null : await store.readServerToken(target.id);
    if (!mounted) return;
    if (target == null || token == null || token.isEmpty) {
      _showMessageSheet(
        icon: Icons.login,
        title: '请先在 App 登录该面板',
        subtitle: url,
      );
      return;
    }
    _showConfirmCard(
      icon: Icons.verified_user_outlined,
      title: '允许 ${target.name} 在网页端登录?',
      rows: [
        ('地址', url),
        ('账号', target.username ?? '--'),
      ],
      confirmLabel: '允许登录',
      onConfirm: () => _doConfirmLogin(url: url, qrId: qrId, token: token),
    );
  }

  Future<void> _doConfirmLogin({required String url, required String qrId, required String token}) async {
    setState(() => _busy = true);
    try {
      await ApiClient.requestServer(url, 'POST', '/auth/qr-login/$qrId/confirm', bearer: token);
      if (!mounted) return;
      final messenger = ScaffoldMessenger.of(context);
      messenger
        ..hideCurrentSnackBar()
        ..showSnackBar(const SnackBar(content: Text('已允许登录')));
      Navigator.of(context, rootNavigator: true).pop();
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() => _busy = false);
      _showMessageSheet(
        icon: Icons.error_outline,
        title: e.code == 400 ? '二维码已失效或已确认' : '确认失败',
        subtitle: e.message,
      );
    } catch (e) {
      if (!mounted) return;
      setState(() => _busy = false);
      _showMessageSheet(icon: Icons.error_outline, title: '确认失败', subtitle: e.toString());
    }
  }

  // ---- 提示/确认弹层 ----

  /// 错误/提示弹层:无确认动作,关闭后恢复扫描。
  void _showMessageSheet({
    required IconData icon,
    required String title,
    String? subtitle,
  }) {
    unawaited(showModalBottomSheet<void>(
      context: context,
      builder: (_) => _ScanMessageSheet(icon: icon, title: title, subtitle: subtitle),
    ).then((_) => _resume()));
  }

  /// 确认卡:信息行 + 取消/主操作;取消或遮罩关闭后恢复扫描。
  void _showConfirmCard({
    required IconData icon,
    required String title,
    required List<(String, String)> rows,
    required String confirmLabel,
    required Future<void> Function() onConfirm,
  }) {
    unawaited(showModalBottomSheet<void>(
      context: context,
      isDismissible: !_busy,
      enableDrag: !_busy,
      builder: (_) => _ScanConfirmSheet(
        icon: icon,
        title: title,
        rows: rows,
        confirmLabel: confirmLabel,
        onConfirm: onConfirm,
      ),
    ).then((_) {
      if (!_busy) _resume();
    }));
  }

  /// 恢复扫描(处理失败/用户取消后)。
  void _resume() {
    if (!mounted || _busy) return;
    _handled = false;
    _controller.start().catchError((_) {});
  }

  /// bind 成功后离开:关闭本页(压在根导航器上的路由)并进入主页。
  void _leaveToHome() {
    final nav = Navigator.of(context, rootNavigator: true);
    context.go('/home');
    if (nav.canPop()) nav.pop();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('扫码接入'),
        actions: [
          IconButton(
            tooltip: '从相册识别',
            icon: const Icon(Icons.photo_outlined, size: 22),
            onPressed: _pickFromGallery,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: LayoutBuilder(builder: (context, constraints) {
        final w = constraints.maxWidth;
        final h = constraints.maxHeight;
        final side = math.min(w, h) * 0.66;
        final rect = Rect.fromLTWH((w - side) / 2, (h - side) / 2, side, side);
        return Stack(
          children: [
            Positioned.fill(
              child: MobileScanner(
                controller: _controller,
                scanWindow: rect,
                onDetect: _onDetect,
                errorBuilder: (context, error) => _ErrorView(
                  error: error,
                  onRetry: () => _controller.start().catchError((_) {}),
                  onOpenSettings: _openAppSettings,
                ),
              ),
            ),
            Positioned.fill(
              child: CustomPaint(
                painter: _ScanOverlayPainter(rect, accent: context.panel.primary),
              ),
            ),
            Positioned(
              left: 0,
              right: 0,
              bottom: 32,
              child: Text(
                '对准面板网页端生成的二维码',
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 13, color: context.panel.textMuted),
              ),
            ),
          ],
        );
      }),
    );
  }

  Future<void> _openAppSettings() async {
    try {
      await _settingsChannel.invokeMethod<bool>('openSettings');
    } on PlatformException {
      // 非 Android 或通道不可用:忽略,引导文案已足够
    } on MissingPluginException {
      // 未注册原生处理:忽略
    }
  }
}

/// 相机异常视图:权限被拒给引导文案 + 打开设置;其余给重试。
class _ErrorView extends StatelessWidget {
  const _ErrorView({required this.error, required this.onRetry, required this.onOpenSettings});

  final MobileScannerException error;
  final VoidCallback onRetry;
  final Future<void> Function() onOpenSettings;

  @override
  Widget build(BuildContext context) {
    final denied = error.errorCode == MobileScannerErrorCode.permissionDenied;
    return Container(
      color: context.panel.bg,
      padding: const EdgeInsets.all(32),
      child: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.photo_camera_outlined, size: 48, color: context.panel.textMuted),
            const SizedBox(height: 16),
            Text(
              denied ? '相机权限未开启' : '相机启动失败',
              style: Theme.of(context).textTheme.titleLarge,
            ),
            const SizedBox(height: 8),
            Text(
              denied ? '请在系统设置中允许 LitePanel 使用相机,然后返回重试' : '请重试,或检查设备是否支持相机',
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 13, color: context.panel.textMuted),
            ),
            const SizedBox(height: 20),
            if (denied) ...[
              FilledButton.icon(
                onPressed: () => onOpenSettings(),
                icon: const Icon(Icons.settings_outlined, size: 18),
                label: const Text('打开设置'),
              ),
              const SizedBox(height: 10),
              OutlinedButton(onPressed: onRetry, child: const Text('重试')),
            ] else
              OutlinedButton(onPressed: onRetry, child: const Text('重试')),
          ],
        ),
      ),
    );
  }
}

class _ScanOverlayPainter extends CustomPainter {
  const _ScanOverlayPainter(this.scanWindow, {required this.accent});

  final Rect scanWindow;
  final Color accent;

  @override
  void paint(Canvas canvas, Size size) {
    final full = Path()..addRect(Offset.zero & size);
    final hole = Path()
      ..addRRect(RRect.fromRectAndRadius(scanWindow, const Radius.circular(18)));
    canvas.drawPath(
      Path.combine(PathOperation.difference, full, hole),
      Paint()..color = const Color(0x8C0B1220),
    );
    final p = Paint()
      ..color = accent
      ..style = PaintingStyle.stroke
      ..strokeWidth = 3
      ..strokeCap = StrokeCap.round;
    const c = 26.0;
    final r = scanWindow;
    final corners = [
      [r.topLeft, Offset(r.left + c, r.top), Offset(r.left, r.top + c)],
      [r.topRight, Offset(r.right - c, r.top), Offset(r.right, r.top + c)],
      [r.bottomLeft, Offset(r.left, r.bottom - c), Offset(r.left + c, r.bottom)],
      [r.bottomRight, Offset(r.right, r.bottom - c), Offset(r.right - c, r.bottom)],
    ];
    for (final pts in corners) {
      canvas.drawPath(Path()..addPolygon(pts, false), p);
    }
  }

  @override
  bool shouldRepaint(_ScanOverlayPainter oldDelegate) =>
      oldDelegate.scanWindow != scanWindow || oldDelegate.accent != accent;
}

/// 扫码确认卡(信息行 + 操作)。
class _ScanConfirmSheet extends StatelessWidget {
  const _ScanConfirmSheet({
    required this.icon,
    required this.title,
    required this.rows,
    required this.confirmLabel,
    required this.onConfirm,
  });

  final IconData icon;
  final String title;
  final List<(String, String)> rows;
  final String confirmLabel;
  final Future<void> Function() onConfirm;

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Icon(icon, size: 20, color: context.panel.primary),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    title,
                    style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: context.panel.inputFill,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: context.panel.cardBorder),
              ),
              child: Column(
                children: [
                  for (var i = 0; i < rows.length; i++) ...[
                    if (i > 0) const SizedBox(height: 8),
                    _infoRow(context, rows[i].$1, rows[i].$2),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 16),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () => Navigator.of(context).pop(),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: context.panel.textMuted,
                      side: BorderSide(color: context.panel.cardBorder),
                      minimumSize: const Size.fromHeight(44),
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                    ),
                    child: const Text('取消'),
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: FilledButton(
                    // 先关弹层再执行动作:成功路径由页面自行 pop / 跳转,失败走错误弹层重扫
                    onPressed: () {
                      Navigator.of(context).pop();
                      onConfirm();
                    },
                    child: Text(confirmLabel),
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _infoRow(BuildContext context, String label, String value) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 56,
          child: Text(label, style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
        ),
        Expanded(
          child: Text(value,
              textAlign: TextAlign.right, style: monoStyle(color: context.panel.textPrimary, fontSize: 13)),
        ),
      ],
    );
  }
}

/// 「等待面板端授权」sheet:纯展示,倒计时由页面经 [remaining] 推送;
/// 取消仅 pop,sheet 关闭后由页面统一停轮询并恢复扫描。
class _ScanWaitSheet extends StatelessWidget {
  const _ScanWaitSheet({
    required this.panelName,
    required this.url,
    required this.device,
    required this.remaining,
    required this.onCancel,
  });

  final String panelName;
  final String url;
  final String device;
  final ValueListenable<Duration?> remaining;
  final VoidCallback onCancel;

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 24, 20, 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Icon(Icons.hourglass_top, size: 20, color: context.panel.primary),
                SizedBox(width: 8),
                Flexible(
                  child: Text(
                    '等待面板端授权',
                    style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: context.panel.inputFill,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: context.panel.cardBorder),
              ),
              child: Column(
                children: [
                  _infoRow(context, '面板', panelName),
                  const SizedBox(height: 8),
                  _infoRow(context, '地址', url),
                  const SizedBox(height: 8),
                  _infoRow(context, '本机设备', device),
                ],
              ),
            ),
            const SizedBox(height: 16),
            const Center(
              child: SizedBox(
                width: 28,
                height: 28,
                child: CircularProgressIndicator(strokeWidth: 3),
              ),
            ),
            const SizedBox(height: 12),
            Text(
              '请在面板网页端确认授权',
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 13, color: context.panel.textMuted),
            ),
            const SizedBox(height: 4),
            ValueListenableBuilder<Duration?>(
              valueListenable: remaining,
              builder: (context, value, _) => Text(
                value == null ? '等待授权中' : '剩余 ${formatBindCountdown(value)}',
                textAlign: TextAlign.center,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
              ),
            ),
            const SizedBox(height: 16),
            OutlinedButton(
              onPressed: onCancel,
              style: OutlinedButton.styleFrom(
                foregroundColor: context.panel.textMuted,
                side: BorderSide(color: context.panel.cardBorder),
                minimumSize: const Size.fromHeight(44),
                shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
              ),
              child: const Text('取消'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _infoRow(BuildContext context, String label, String value) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 68,
          child: Text(label, style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
        ),
        Expanded(
          child: Text(value,
              textAlign: TextAlign.right, style: monoStyle(color: context.panel.textPrimary, fontSize: 13)),
        ),
      ],
    );
  }
}

/// 提示弹层(错误 / 未匹配服务器)。
class _ScanMessageSheet extends StatelessWidget {
  const _ScanMessageSheet({required this.icon, required this.title, this.subtitle});

  final IconData icon;
  final String title;
  final String? subtitle;

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Icon(icon, size: 40, color: context.panel.error),
            const SizedBox(height: 12),
            Text(title,
                textAlign: TextAlign.center,
                style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600)),
            if (subtitle != null) ...[
              const SizedBox(height: 8),
              Text(subtitle!,
                  textAlign: TextAlign.center,
                  style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
            ],
            const SizedBox(height: 16),
            FilledButton(
              onPressed: () => Navigator.of(context).pop(),
              child: const Text('知道了'),
            ),
          ],
        ),
      ),
    );
  }
}
