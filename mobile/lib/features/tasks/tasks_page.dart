import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'task_detail_page.dart';
import 'task_labels.dart';

/// 任务中心:状态筛选 chip 横滚(全部/等待中/进行中/成功/失败/已取消;
/// pending 与 running 拆成两个 chip,直接映射 status 参数,前端不过滤),
/// 分页 pageSize=20 触底加载更多,下拉刷新,点卡片进详情。
class TasksPage extends ConsumerStatefulWidget {
  const TasksPage({super.key});

  @override
  ConsumerState<TasksPage> createState() => _TasksPageState();
}

class _TasksPageState extends ConsumerState<TasksPage> {
  static const int _pageSize = 20;

  /// (status 参数,标签);null = 全部不传。
  static const List<(String?, String)> _filters = [
    (null, '全部'),
    ('pending', '等待中'),
    ('running', '进行中'),
    ('success', '成功'),
    ('failed', '失败'),
    ('canceled', '已取消'),
  ];

  int _filterIdx = 0;
  List<Map<String, dynamic>> _items = const [];
  int _page = 1;
  bool _hasMore = true;
  bool _loading = true;
  bool _loadingMore = false;
  String? _error;

  final ScrollController _scroll = ScrollController();

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
    _load(page: 1);
  }

  @override
  void dispose() {
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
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
    final status = _filters[_filterIdx].$1;
    if (status != null) query['status'] = status;
    try {
      final res = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/tasks', query: query);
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

  void _selectFilter(int i) {
    if (i == _filterIdx) return;
    setState(() {
      _filterIdx = i;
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

  Future<void> _openDetail(int taskId) async {
    await pushRoot<bool>(context, (_) => TaskDetailPage(taskId: taskId));
    if (mounted) await _refresh();
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(
        title: const Text('任务'),
        automaticallyImplyLeading: false,
      ),
      body: Column(
        children: [
          _filterBar(),
          Expanded(child: _buildBody(isAdmin)),
        ],
      ),
    );
  }

  Widget _filterBar() {
    return SizedBox(
      height: 44,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
        itemCount: _filters.length,
        separatorBuilder: (_, _) => const SizedBox(width: 8),
        itemBuilder: (_, i) {
          final selected = i == _filterIdx;
          return ChoiceChip(
            label: Text(_filters[i].$2),
            selected: selected,
            labelStyle: TextStyle(
              fontSize: 13,
              color: selected ? Colors.white : context.panel.textMuted,
            ),
            selectedColor: context.panel.primary,
            backgroundColor: context.panel.inputFill,
            side: BorderSide(
                color: selected ? context.panel.primary : context.panel.cardBorder),
            showCheckmark: false,
            visualDensity: VisualDensity.compact,
            onSelected: (_) => _selectFilter(i),
          );
        },
      ),
    );
  }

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
        return _taskCard(_items[i], isAdmin);
      },
    );

    if (_items.isEmpty) {
      final Widget placeholder = _error != null
          ? ErrorRetry(message: _error!, onRetry: _refresh)
          : const EmptyState(text: '暂无任务');
      child = ListView(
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

  Widget _taskCard(Map<String, dynamic> t, bool isAdmin) {
    final id = (t['id'] as num?)?.toInt() ?? 0;
    final name = (t['name'] ?? '').toString();
    final status = (t['status'] ?? '').toString();
    final type = (t['type'] ?? '').toString();
    final username = (t['username'] ?? '').toString();
    final createdAt = (t['createdAt'] ?? '').toString();

    return PanelCard(
      onTap: () => _openDetail(id),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(name,
                    style: Theme.of(context).textTheme.titleMedium,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
              const SizedBox(width: 8),
              StatusChip(status: status),
            ],
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              Text(taskTypeLabel(type),
                  style: TextStyle(
                      fontSize: 12, color: context.panel.textMuted)),
              const Spacer(),
              Text('#$id',
                  style: monoStyle(fontSize: 12, color: context.panel.textMuted)),
            ],
          ),
          const SizedBox(height: 4),
          Row(
            children: [
              Text(formatTime(createdAt),
                  style: TextStyle(
                      fontSize: 12, color: context.panel.textMuted)),
              const Spacer(),
              if (isAdmin && username.isNotEmpty)
                Row(
                  children: [
                    Icon(Icons.person_outline,
                        size: 13, color: context.panel.textMuted),
                    const SizedBox(width: 3),
                    Text(username,
                        style: TextStyle(
                            fontSize: 12, color: context.panel.textMuted)),
                  ],
                ),
            ],
          ),
        ],
      ),
    );
  }
}
