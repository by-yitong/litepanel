/// 绑定流程「等待面板端授权」状态机(纯函数,无 IO,可单测)。
///
/// 冻结契约(前缀 <面板地址>/api/v1,envelope {code,message,data}):
/// - POST /auth/app-bind → data {bindId, status:"pending", expiresAt};
/// - GET /auth/app-bind/:bindId(2s 轮询)→ data {status},status ∈ pending|approved|denied|expired;
///   approved 时 data 另附 {token,username,role,sessionId},载荷只能被消费一次;
///   未知 bindId → {status:"expired"}。
/// - expiresAt 为挂起截止时间(≈二维码 5 分钟有效期)。
library;

/// 轮询响应 → 分支处理决策。
sealed class BindWaitDecision {
  const BindWaitDecision();
}

/// status == pending:继续等待,下一轮再询。
class BindWaitContinue extends BindWaitDecision {
  const BindWaitContinue();
}

/// approved:携带一次性凭据载荷(token/username/role/sessionId),消费一次即落库。
class BindWaitApproved extends BindWaitDecision {
  const BindWaitApproved({required this.payload});

  final Map<String, dynamic> payload;
}

/// 面板端拒绝了该设备。
class BindWaitDenied extends BindWaitDecision {
  const BindWaitDenied();
}

/// 已过期(含未知 bindId → 契约返回 expired)。
class BindWaitExpired extends BindWaitDecision {
  const BindWaitExpired();
}

/// 协议违约:面板返回 approved 却未附凭据,无法继续。
class BindWaitInvalid extends BindWaitDecision {
  const BindWaitInvalid(this.message);

  final String message;
}

/// 把轮询响应 data(envelope 拆包后的 Map)映射为分支决策。
/// 缺 status 或取值不在契约内:按瞬态异常处理,视为 pending 继续等待,
/// 由 expiresAt 截止兜底,避免一次坏包中断整个挂起会话。
BindWaitDecision decideBindPoll(Map<String, dynamic> data) {
  switch (data['status']) {
    case 'pending':
      return const BindWaitContinue();
    case 'approved':
      final token = data['token'];
      if (token is String && token.isNotEmpty) {
        return BindWaitApproved(payload: data);
      }
      return const BindWaitInvalid('面板响应缺少登录凭据');
    case 'denied':
      return const BindWaitDenied();
    case 'expired':
      return const BindWaitExpired();
    default:
      return const BindWaitContinue();
  }
}

/// 解析 app-bind 返回的 expiresAt(ISO8601 字符串);
/// 缺失或格式非法返回 null(本地无截止,交给服务端 expired 兜底)。
DateTime? parseBindExpiresAt(Object? expiresAt) {
  if (expiresAt is String && expiresAt.isNotEmpty) {
    return DateTime.tryParse(expiresAt)?.toLocal();
  }
  return null;
}

/// 本地截止判断:now ≥ deadline 视为过期(轮询异常挂死时的兜底)。
/// deadline 为 null 表示无本地截止,永不过期。
bool isBindWaitDeadlinePassed(DateTime? deadline, DateTime now) =>
    deadline != null && !now.isBefore(deadline);

/// 倒计时展示文案:m:ss;负数归一为 0:00。
String formatBindCountdown(Duration remaining) {
  final total = remaining.isNegative ? 0 : remaining.inSeconds;
  final m = total ~/ 60;
  final s = total % 60;
  return '$m:${s.toString().padLeft(2, '0')}';
}
