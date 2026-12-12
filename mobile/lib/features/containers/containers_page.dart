import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/widgets/widgets.dart';
import 'container_card.dart';
import 'create_container_page.dart';

/// 容器列表:下拉刷新;每容器一张 [ContainerCard](点卡弹操作 sheet:
/// 启动/停止/重启/日志/共享管理/删除);AppBar 右上「+」进创建容器页,
/// 返回后静默刷新列表。
class ContainersPage extends ConsumerStatefulWidget {
  const ContainersPage({super.key});

  @override
  ConsumerState<ContainersPage> createState() => _ContainersPageState();
}

class _ContainersPageState extends ConsumerState<ContainersPage> {
  List<Map<String, dynamic>> _containers = const [];
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  Future<void> _fetch({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final list =
          await ref.read(apiClientProvider).get<List<dynamic>>('/containers');
      if (!mounted) return;
      setState(() {
        _containers = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _containers.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _containers.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _openCreate() async {
    await pushRoot<void>(context, (_) => const CreateContainerPage());
    if (mounted) _fetch(silent: true);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('容器'),
        actions: [
          IconButton(
            tooltip: '创建容器',
            icon: const Icon(Icons.add),
            onPressed: _openCreate,
          ),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _containers.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final ListView list = ListView.separated(
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      itemCount: _containers.length,
      separatorBuilder: (_, _) => const SizedBox(height: 10),
      itemBuilder: (_, i) => ContainerCard(
        container: _containers[i],
        onChanged: _refresh,
      ),
    );

    Widget child = list;
    if (_containers.isEmpty) {
      final Widget placeholder = _error != null
          ? ErrorRetry(message: _error!, onRetry: _refresh)
          : const EmptyState(text: '未检测到 Docker 或暂无容器');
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
}
