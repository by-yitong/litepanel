import '../storage/panel_server.dart';

/// 面板二维码解析(纯函数,可单测)。
/// 冻结格式:
/// - 接入:`litepanel://bind?u=<urlEncode面板地址>&t=<ticket>&n=<面板名>`
/// - 确认网页登录:`litepanel://login?u=<urlEncode面板地址>&k=<qrId>`
sealed class PanelQr {
  const PanelQr();
}

/// 扫码接入新服务器:用 [url] 调 app-bind,[ticket] 为绑定票据,[name] 作显示名。
class PanelBindQr extends PanelQr {
  const PanelBindQr({required this.url, required this.ticket, this.name});

  final String url;
  final String ticket;
  final String? name;
}

/// 确认网页端登录:在已登录服务器中找 url 匹配者,携其 token 调 confirm。
class PanelLoginQr extends PanelQr {
  const PanelLoginQr({required this.url, required this.qrId});

  final String url;
  final String qrId;
}

/// 解析二维码内容;非 litepanel:// 协议或缺必填参数返回 null(「不是有效的面板二维码」)。
PanelQr? parsePanelQr(String content) {
  final uri = Uri.tryParse(content.trim());
  if (uri == null || uri.scheme.toLowerCase() != 'litepanel') return null;
  // 畸形百分号转义(如 %zz)会让 queryParameters 抛 FormatException,统一按无效码处理
  final Map<String, String> params;
  try {
    params = uri.queryParameters;
  } on FormatException {
    return null;
  }
  switch (uri.host.toLowerCase()) {
    case 'bind':
      final u = params['u'];
      final t = params['t'];
      if (_blank(u) || _blank(t)) return null;
      return PanelBindQr(
        url: normalizeServerUrl(u!),
        ticket: t!,
        name: _nonEmpty(params['n']),
      );
    case 'login':
      final u = params['u'];
      final k = params['k'];
      if (_blank(u) || _blank(k)) return null;
      return PanelLoginQr(url: normalizeServerUrl(u!), qrId: k!);
    default:
      return null;
  }
}

bool _blank(String? v) => v == null || v.isEmpty;
String? _nonEmpty(String? v) => (v == null || v.isEmpty) ? null : v;
