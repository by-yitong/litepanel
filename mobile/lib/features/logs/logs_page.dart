import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';

/// 操作日志:GET /logs 分页(id 倒序,{items,total}),触底加载更多,下拉刷新;
/// admin 筛选:action 原文传参 + userId 下拉(GET /users 拉用户列表,失败忽略该筛选)。
class LogsPage extends ConsumerStatefulWidget {
  const LogsPage({super.key});

  @override
  ConsumerState<LogsPage> createState() => _LogsPageState();
}

class _LogsPageState extends ConsumerState<LogsPage> {
  static const int _pageSize = 20;

  List<Map<String, dynamic>> _items = const [];
  int _page = 1;
  bool _hasMore = true;
  bool _loading = true;
  bool _loadingMore = false;
  String? _error;

  // admin 筛选:action 原文传参;userId 下拉数据拉取失败保持为空 → 隐藏下拉
  final TextEditingController _actionCtrl = TextEditingController();
  String _action = '';
  List<(int, String)> _users = const []; // (id, username)
  int? _userId;

  final ScrollController _scroll = ScrollController();

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
    _load(page: 1);
    if (ref.read(isAdminProvider)) _loadUsers();
  }

  @override
  void dispose() {
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    _actionCtrl.dispose();
    super.dispose();
  }

  void _onScroll() {
    if (_scroll.position.extentAfter < 400) _loadMore();
  }

  Future<void> _load({required int page, bool append = false}) async {
    if (append) {
      if (_loading || _loadingMore || !_hasMore) return;
      setState(() => _loadingMore = true);
    }
    final query = <String, dynamic>{'page': page, 'pageSize': _pageSize};
    final action = _action.trim();
    if (action.isNotEmpty) query['action'] = action;
    final uid = _userId;
    if (uid != null) query['userId'] = uid;
    try {
      final res = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/logs', query: query);
      if (!mounted) return;
      final items = ((res['items'] as List?) ?? const [])
          .whereType<Map>()
          .map((m) => m.cast<String, dynamic>())
          .toList();
      final total = (res['total'] as num?)?.toInt() ?? 0;
      setState(() {
        if (append) {
          _items = [..._items, ...items];
        } else {
          _items = items;
        }
        _page = page;
        _hasMore = items.isNotEmpty && _items.length < total;
        _loading = false;
        _loadingMore = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (append) {
        setState(() {
          _loadingMore = false;
          _hasMore = false;
        });
        _toast('加载更多失败:$msg');
        return;
      }
      if (_items.isNotEmpty) {
        // 已有列表时刷新失败不丢数据,轻提示
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  void _loadMore() => _load(page: _page + 1, append: true);

  Future<void> _refresh() => _load(page: 1);

  /// userId 下拉候选(GET /users,admin-only);失败忽略,不显示该筛选。
  Future<void> _loadUsers() async {
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/users');
      if (!mounted) return;
      final users = <(int, String)>[];
      for (final e in list) {
        if (e is! Map) continue;
        final username = (e['username'] ?? '').toString();
        if (username.isEmpty) continue;
        users.add(((e['id'] as num?)?.toInt() ?? 0, username));
      }
      setState(() => _users = users);
    } catch (_) {
      // 忽略:userId 筛选不可用
    }
  }

  void _applyFilter() {
    setState(() {
      _items = const [];
      _loading = true;
      _error = null;
      _hasMore = true;
    });
    _load(page: 1);
  }

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(title: const Text('操作日志')),
      body: Column(
        children: [
          if (isAdmin) _filterBar(),
          Expanded(child: _buildBody(isAdmin)),
        ],
      ),
    );
  }

  // ------------------------------------------------------------- admin 筛选栏

  Widget _filterBar() {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
      child: Row(
        children: [
          Expanded(
            child: TextField(
              controller: _actionCtrl,
              style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
              textInputAction: TextInputAction.search,
              onSubmitted: (v) {
                if (v.trim() == _action) return;
                _action = v.trim();
                _applyFilter();
              },
              decoration: InputDecoration(
                hintText: '按 action 筛选,如 site.create',
                isDense: true,
                prefixIcon:
                    Icon(Icons.filter_alt_outlined, size: 18, color: context.panel.textMuted),
                suffixIcon: ValueListenableBuilder<TextEditingValue>(
                  valueListenable: _actionCtrl,
                  builder: (context, v, _) => v.text.isEmpty
                      ? const SizedBox.shrink()
                      : IconButton(
                          visualDensity: VisualDensity.compact,
                          icon: Icon(Icons.close, size: 16, color: context.panel.textMuted),
                          onPressed: () {
                            _actionCtrl.clear();
                            if (_action.isEmpty) return;
                            _action = '';
                            _applyFilter();
                          },
                        ),
                ),
              ),
            ),
          ),
          if (_users.isNotEmpty) ...[
            const SizedBox(width: 8),
            SizedBox(
              width: 128,
              child: DropdownButtonFormField<int>(
                initialValue: _userId ?? -1,
                isDense: true,
                style: TextStyle(fontSize: 13, color: context.panel.textPrimary),
                dropdownColor: context.panel.card,
                borderRadius: BorderRadius.circular(12),
                decoration: const InputDecoration(),
                items: [
                  const DropdownMenuItem<int>(value: -1, child: Text('全部用户')),
                  for (final u in _users)
                    DropdownMenuItem<int>(value: u.$1, child: Text(u.$2)),
                ],
                onChanged: (v) {
                  final next = (v == null || v == -1) ? null : v;
                  if (next == _userId) return;
                  _userId = next;
                  _applyFilter();
                },
              ),
            ),
          ],
        ],
      ),
    );
  }

  // ------------------------------------------------------------- 列表

  Widget _buildBody(bool isAdmin) {
    if (_loading && _items.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    Widget child = ListView.separated(
      controller: _scroll,
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      itemCount: _items.length + (_hasMore ? 1 : 0),
      separatorBuilder: (_, _) => const SizedBox(height: 10),
      itemBuilder: (_, i) {
        if (i >= _items.length) {
          return const Padding(
            padding: EdgeInsets.symmetric(vertical: 16),
            child: Center(
                child: SizedBox(
                    width: 22,
                    height: 22,
                    child: CircularProgressIndicator(strokeWidth: 2))),
          );
        }
        return _logCard(_items[i], isAdmin);
      },
    );

    if (_items.isEmpty) {
      final hasFilter = _action.trim().isNotEmpty || _userId != null;
      final Widget placeholder = _error != null
          ? ErrorRetry(message: _error!, onRetry: _refresh)
          : EmptyState(text: hasFilter ? '无匹配日志' : '暂无日志');
      child = ListView(
        controller: _scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        children: [
          Padding(padding: const EdgeInsets.only(top: 140), child: placeholder),
        ],
      );
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: child,
    );
  }

  Widget _logCard(Map<String, dynamic> log, bool isAdmin) {
    final action = (log['action'] ?? '').toString();
    final username = (log['username'] ?? '').toString();
    final targetType = (log['targetType'] ?? '').toString();
    final targetId = (log['targetId'] as num?)?.toInt();
    final targetName = (log['targetName'] ?? '').toString();
    final detail = (log['detail'] ?? '').toString();
    final createdAt = (log['createdAt'] ?? '').toString();

    // 目标行:「site #3 · example.com」;targetId 可为 null(六模块多无库表 id)
    final targetDesc = [
      if (targetType.isNotEmpty)
        targetType + (targetId != null ? ' #$targetId' : ''),
      if (targetName.isNotEmpty) targetName,
    ].join(' · ');

    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                width: 7,
                height: 7,
                decoration:
                    BoxDecoration(color: context.panel.primary, shape: BoxShape.circle),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(action,
                    style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
            ],
          ),
          if (targetDesc.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(targetDesc,
                style: TextStyle(fontSize: 12.5, color: context.panel.textMuted),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ],
          if (detail.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text(detail,
                style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                maxLines: 2,
                overflow: TextOverflow.ellipsis),
          ],
          const SizedBox(height: 6),
          Row(
            children: [
              Text(formatTime(createdAt),
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
              const Spacer(),
              if (isAdmin && username.isNotEmpty) ...[
                Icon(Icons.person_outline, size: 13, color: context.panel.textMuted),
                const SizedBox(width: 3),
                Text(username,
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
              ],
            ],
          ),
        ],
      ),
    );
  }
}
