import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/utils/username.dart';
import '../../core/widgets/widgets.dart';

/// 用户管理(admin):GET /users(id 升序)列表;右上 + 创建(POST /users);
/// 操作:重置密码 / 启停 / 改角色 / 删除(PUT|DELETE /users/:id);400 message 原文展示。
class UsersPage extends ConsumerStatefulWidget {
  const UsersPage({super.key});

  @override
  ConsumerState<UsersPage> createState() => _UsersPageState();
}

class _UsersPageState extends ConsumerState<UsersPage> {
  List<Map<String, dynamic>>? _users;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    if (ref.read(isAdminProvider)) _load();
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) setState(() => _loading = _users == null);
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/users');
      if (!mounted) return;
      setState(() {
        _users = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _error = null;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e is ApiError ? e.message : e.toString();
        _loading = false;
      });
    }
  }

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  void _toastError(Object e) =>
      _toast(e is ApiError ? e.message : e.toString());

  String? _passwordValidator(String? v) {
    if (v == null || v.isEmpty) return '请输入密码';
    if (v.length < 8) return '密码至少 8 位';
    return null;
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(
        title: const Text('用户管理'),
        actions: [
          if (isAdmin)
            IconButton(
              tooltip: '创建用户',
              icon: const Icon(Icons.add),
              onPressed: _createUser,
            ),
          const SizedBox(width: 4),
        ],
      ),
      // 页内再保险:非 admin 显示权限提示(入口已按角色隐藏)
      body: isAdmin ? _buildBody() : const EmptyState(text: '需要管理员权限'),
    );
  }

  Widget _buildBody() {
    if (_loading && _users == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final users = _users;
    if (_error != null && users == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (users == null || users.isEmpty) {
      return ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        children: const [
          Padding(
            padding: EdgeInsets.only(top: 140),
            child: EmptyState(text: '暂无用户,点右上角 + 创建'),
          ),
        ],
      );
    }
    final myUsername = ref.read(meProvider).username ?? '';
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView.separated(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        itemCount: users.length,
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (_, i) => _userCard(users[i], myUsername),
      ),
    );
  }

  // ------------------------------------------------------------- 用户卡片

  Widget _userCard(Map<String, dynamic> u, String myUsername) {
    final username = (u['username'] ?? '').toString();
    final role = (u['role'] ?? '').toString();
    final status = (u['status'] ?? '').toString();
    final appCount = (u['appCount'] as num?)?.toInt() ?? 0;
    final siteCount = (u['siteCount'] as num?)?.toInt() ?? 0;
    final createdAt = (u['createdAt'] ?? '').toString();
    final enabled = status == 'enabled';

    return PanelCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                width: 8,
                height: 8,
                decoration: BoxDecoration(
                  color: enabled ? context.panel.success : context.panel.stopped,
                  shape: BoxShape.circle,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(username,
                    style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
              const SizedBox(width: 6),
              _RoleChip(role),
              IconButton(
                tooltip: '用户操作',
                icon: Icon(Icons.more_vert, size: 20, color: context.panel.textMuted),
                onPressed: () => _userActions(u),
              ),
            ],
          ),
          const SizedBox(height: 2),
          Row(
            children: [
              Expanded(
                child: Text('应用 $appCount · 站点 $siteCount',
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
              ),
              Text(formatTime(createdAt),
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
            ],
          ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 操作菜单

  Future<void> _userActions(Map<String, dynamic> u) async {
    final id = (u['id'] as num?)?.toInt() ?? 0;
    final username = (u['username'] ?? '').toString();
    final role = (u['role'] ?? '').toString();
    final status = (u['status'] ?? '').toString();
    final isSelf = username.isNotEmpty && username == ref.read(meProvider).username;

    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheetCtx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(username,
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            ListTile(
              leading: const Icon(Icons.password_outlined, size: 20),
              title: const Text('重置密码', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetCtx, 'password'),
            ),
            // 自己:隐藏禁用/启停、改角色、删除(后端 400 保护,前端不出现)
            if (!isSelf)
              ListTile(
                leading: Icon(
                  status == 'enabled' ? Icons.block_outlined : Icons.check_circle_outline,
                  size: 20,
                ),
                title: Text(status == 'enabled' ? '禁用' : '启用',
                    style: const TextStyle(fontSize: 14)),
                onTap: () => Navigator.pop(sheetCtx, status == 'enabled' ? 'disable' : 'enable'),
              ),
            if (!isSelf)
              ListTile(
                leading: const Icon(Icons.manage_accounts_outlined, size: 20),
                title: Text(role == 'admin' ? '设为普通用户' : '设为管理员',
                    style: const TextStyle(fontSize: 14)),
                onTap: () => Navigator.pop(sheetCtx, 'role'),
              ),
            if (!isSelf)
              ListTile(
                leading: Icon(Icons.delete_outline, size: 20, color: context.panel.error),
                title: Text('删除', style: TextStyle(fontSize: 14, color: context.panel.error)),
                onTap: () => Navigator.pop(sheetCtx, 'delete'),
              ),
            const SizedBox(height: 6),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    switch (action) {
      case 'password':
        await _resetPassword(id, username);
      case 'disable':
        await _setStatus(id, username, 'disabled');
      case 'enable':
        await _setStatus(id, username, 'enabled');
      case 'role':
        await _setRole(id, role == 'admin' ? 'user' : 'admin');
      case 'delete':
        await _deleteUser(id, username);
    }
  }

  // ------------------------------------------------------------- 各操作

  /// 重置密码:PUT /users/:id {password}(密码 ≥ 8)。
  Future<void> _resetPassword(int id, String username) async {
    final passwordCtrl = TextEditingController();
    var ok = false;
    await FormSheet.show(
      context,
      title: '重置密码 · $username',
      submitLabel: '重置',
      children: [
        TextFormField(
          controller: passwordCtrl,
          obscureText: true,
          autofocus: true,
          decoration: const InputDecoration(labelText: '新密码(至少 8 位)'),
          validator: _passwordValidator,
        ),
      ],
      onSubmit: () async {
        await ref
            .read(apiClientProvider)
            .put<dynamic>('/users/$id', body: {'password': passwordCtrl.text});
        ok = true;
      },
    );
    if (!ok || !mounted) return;
    _toast('密码已重置');
  }

  /// 启停:PUT /users/:id {status};禁用需确认并说明令牌立即失效。
  Future<void> _setStatus(int id, String username, String status) async {
    final disabling = status == 'disabled';
    if (disabling) {
      final ok = await ConfirmSheet.show(
        context,
        title: '禁用用户「$username」?禁用后该用户令牌立即失效',
        danger: true,
        confirmLabel: '禁用',
      );
      if (!ok || !mounted) return;
    }
    try {
      await ref.read(apiClientProvider).put<dynamic>('/users/$id', body: {'status': status});
      if (!mounted) return;
      _toast(disabling ? '用户已禁用' : '用户已启用');
      _load(silent: true);
    } catch (e) {
      if (!mounted) return;
      _toastError(e);
    }
  }

  /// 改角色:PUT /users/:id {role}。
  Future<void> _setRole(int id, String role) async {
    try {
      await ref.read(apiClientProvider).put<dynamic>('/users/$id', body: {'role': role});
      if (!mounted) return;
      _toast(role == 'admin' ? '已设为管理员' : '已设为普通用户');
      _load(silent: true);
    } catch (e) {
      if (!mounted) return;
      _toastError(e);
    }
  }

  /// 删除:DELETE /users/:id;400(名下仍有资源)message 原文展示。
  Future<void> _deleteUser(int id, String username) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '删除用户「$username」?该操作不可恢复',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<dynamic>('/users/$id');
      if (!mounted) return;
      _toast('用户已删除');
      _load(silent: true);
    } catch (e) {
      if (!mounted) return;
      _toastError(e);
    }
  }

  /// 创建用户:POST /users {username, password, role};400 重名由 FormSheet 原文展示。
  Future<void> _createUser() async {
    final usernameCtrl = TextEditingController();
    final passwordCtrl = TextEditingController();
    String role = 'user';
    var ok = false;
    await FormSheet.show(
      context,
      title: '创建用户',
      submitLabel: '创建',
      children: [
        TextFormField(
          controller: usernameCtrl,
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
          decoration: const InputDecoration(
            labelText: '用户名',
            hintText: '如 alice',
            helperText: usernameHint,
          ),
          validator: (v) => validateUsername(v?.trim() ?? ''),
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: passwordCtrl,
          obscureText: true,
          decoration: const InputDecoration(labelText: '密码(至少 8 位)'),
          validator: _passwordValidator,
        ),
        const SizedBox(height: 12),
        StatefulBuilder(
          builder: (context, setSheetState) => Row(
            children: [
              Expanded(
                child: ChoiceChip(
                  label: Text('管理员',
                      style: TextStyle(
                          fontSize: 13,
                          color: role == 'admin' ? Colors.white : context.panel.textMuted)),
                  selected: role == 'admin',
                  onSelected: (_) => setSheetState(() => role = 'admin'),
                  selectedColor: context.panel.primary,
                  showCheckmark: false,
                  visualDensity: VisualDensity.compact,
                  backgroundColor: context.panel.inputFill,
                  side: BorderSide(color: context.panel.cardBorder),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: ChoiceChip(
                  label: Text('普通用户',
                      style: TextStyle(
                          fontSize: 13,
                          color: role == 'user' ? Colors.white : context.panel.textMuted)),
                  selected: role == 'user',
                  onSelected: (_) => setSheetState(() => role = 'user'),
                  selectedColor: context.panel.primary,
                  showCheckmark: false,
                  visualDensity: VisualDensity.compact,
                  backgroundColor: context.panel.inputFill,
                  side: BorderSide(color: context.panel.cardBorder),
                ),
              ),
            ],
          ),
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).post<dynamic>('/users', body: {
          'username': usernameCtrl.text.trim(),
          'password': passwordCtrl.text,
          'role': role,
        });
        ok = true;
      },
    );
    if (!ok || !mounted) return;
    _toast('用户已创建');
    _load(silent: true);
  }
}

/// 角色 chip:admin 蓝 / user 灰。
class _RoleChip extends StatelessWidget {
  const _RoleChip(this.role);

  final String role;

  @override
  Widget build(BuildContext context) {
    final isAdmin = role == 'admin';
    final color = isAdmin ? context.panel.primary : context.panel.stopped;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        isAdmin ? '管理员' : '普通用户',
        style: TextStyle(fontSize: 11.5, height: 1.3, color: color),
      ),
    );
  }
}
