import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'db_redis_key_detail_page.dart';
import 'db_redis_models.dart';
import 'db_version_chip.dart';

/// Redis 实例详情:Key 浏览器为主体(match 过滤 + SCAN 游标翻页);
/// INFO 指标收进 AppBar 版本 chip(状态点+版本)的弹层,弹层内可刷新。
/// 下拉刷新整体;key 操作返回后自动刷新概览并按当前 match 重扫列表。
class RedisDetailPage extends ConsumerStatefulWidget {
  const RedisDetailPage({super.key, required this.server});

  final RedisServer server;

  @override
  ConsumerState<RedisDetailPage> createState() => _RedisDetailPageState();
}

class _RedisDetailPageState extends ConsumerState<RedisDetailPage> {
  static const _scanCount = 50;

  RedisServer get _server => widget.server;

  RedisStats? _stats;
  List<RedisKeySummary> _keys = [];
  String _cursor = '0'; // 下一页游标,"0" = 没有更多
  String _match = '*'; // 当前生效的 match
  bool _initialLoading = true;
  String? _error;
  bool _keysBusy = false;
  String? _keysError;

  final _matchCtrl = TextEditingController();
  Timer? _debounce;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _matchCtrl.dispose();
    super.dispose();
  }

  /// 拉取 INFO 概览(GET /db/redis/servers/:id/stats;失败抛出由调用方处理)。
  Future<RedisStats> _fetchStats() async {
    final stats = await ref
        .read(apiClientProvider)
        .get<Map<String, dynamic>>('/db/redis/servers/${_server.id}/stats');
    return RedisStats.fromMap(stats);
  }

  /// 首屏 / 下拉刷新:INFO 概览 + 第一页 key(保留当前 match)。
  Future<void> _load() async {
    setState(() {
      _initialLoading = _stats == null;
      _error = null;
    });
    try {
      final stats = await _fetchStats();
      if (!mounted) return;
      setState(() => _stats = stats);
      await _rescan();
    } catch (e) {
      if (!mounted) return;
      setState(() => _error = e is ApiError ? e.message : e.toString());
    } finally {
      if (mounted) setState(() => _initialLoading = false);
    }
  }

  /// match 变化后防抖重扫(重新从 cursor=0 开始)。
  void _scheduleRescan() {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 500), _rescan);
  }

  /// SCAN 请求序号:重扫递增,旧序号的响应(含翻页)直接丢弃,防串页。
  int _scanSeq = 0;

  Future<void> _rescan() async {
    _debounce?.cancel();
    final seq = ++_scanSeq;
    final match = _matchCtrl.text.trim();
    setState(() {
      _keysBusy = true;
      _keysError = null;
      _match = match.isEmpty ? '*' : match;
    });
    try {
      final d = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
        '/db/redis/servers/${_server.id}/keys',
        query: {'cursor': '0', 'match': _match, 'count': _scanCount},
      );
      if (!mounted || seq != _scanSeq) return;
      final page = RedisKeyScanPage.fromMap(d);
      setState(() {
        _keys = page.keys;
        _cursor = page.cursor;
        _keysBusy = false;
      });
    } catch (e) {
      if (!mounted || seq != _scanSeq) return;
      setState(() {
        _keysBusy = false;
        _keysError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  /// 链式翻页:把当前 cursor 作为下一次请求游标,直到返回 "0"。
  Future<void> _loadMore() async {
    final seq = _scanSeq;
    setState(() {
      _keysBusy = true;
      _keysError = null;
    });
    try {
      final d = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
        '/db/redis/servers/${_server.id}/keys',
        query: {'cursor': _cursor, 'match': _match, 'count': _scanCount},
      );
      if (!mounted || seq != _scanSeq) return;
      final page = RedisKeyScanPage.fromMap(d);
      setState(() {
        _keys = [..._keys, ...page.keys];
        _cursor = page.cursor;
        _keysBusy = false;
      });
    } catch (e) {
      if (!mounted || seq != _scanSeq) return;
      setState(() {
        _keysBusy = false;
        _keysError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  /// key 详情操作(TTL/改值/删除)返回后:刷新概览 + 按当前 match 重扫列表。
  Future<void> _refreshAfterKeyChange() async {
    try {
      final stats = await _fetchStats();
      if (!mounted) return;
      setState(() => _stats = stats);
    } catch (_) {
      // 概览刷新失败保持旧值;列表重扫错误单独展示
    }
    await _rescan();
  }

  Future<void> _openKey(String name) async {
    await pushRoot<void>(
      context,
      (_) => RedisKeyDetailPage(server: _server, keyName: name),
    );
    if (mounted) _refreshAfterKeyChange();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(_server.name, maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          if (_stats != null)
            DbVersionChip(
              engineLabel: 'Redis',
              status: DbProbeStatus.ok,
              version: _stats!.version,
              onTap: _showInfoSheet,
            ),
          const SizedBox(width: 12),
        ],
      ),
      body: _body(),
    );
  }

  Widget _body() {
    if (_initialLoading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [_keyBrowser()],
      ),
    );
  }

  /// INFO 弹层(chip 点击进入):全部 INFO 指标 + 「刷新」(重拉 stats 原地更新)。
  Future<void> _showInfoSheet() async {
    await showModalBottomSheet<void>(
      context: context,
      builder: (sheetContext) {
        var stats = _stats;
        var refreshing = false;
        var refreshError = '';
        return SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
            child: StatefulBuilder(
              builder: (context, setSheetState) {
                final s = stats; // 局部 final 便于空安全提升(闭包内不回写)
                return Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 8),
                      child: Text(
                        'INFO 概览 · ${_server.name}',
                        textAlign: TextAlign.center,
                        style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                      ),
                    ),
                    const SizedBox(height: 8),
                    if (s == null)
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: 12),
                        child: Text(
                          refreshError.isEmpty ? '暂无数据,点「刷新」重试' : refreshError,
                          style: TextStyle(fontSize: 13, color: context.panel.textMuted),
                        ),
                      )
                    else ...[
                      _statRow('版本', s.version.isEmpty ? '—' : s.version),
                      _statRow('运行时长', formatDuration(s.uptimeSeconds)),
                      _statRow('连接数', '${s.connectedClients}'),
                      _statRow('已用内存', formatBytes(s.usedMemoryBytes)),
                      _statRow('最大内存',
                          s.maxMemoryBytes > 0 ? formatBytes(s.maxMemoryBytes) : '未限制'),
                      _statRow('淘汰策略', s.maxMemoryPolicy.isEmpty ? '—' : s.maxMemoryPolicy),
                      _statRow('AOF', s.aofEnabled ? '开启' : '关闭'),
                      _statRow('总 Key 数', '${s.totalKeys}'),
                      if (s.keysPerDb.isNotEmpty) ...[
                        const SizedBox(height: 8),
                        Wrap(
                          spacing: 6,
                          runSpacing: 6,
                          children: [for (final k in s.keysPerDb) _dbChip(k.label)],
                        ),
                      ],
                    ],
                    if (s != null && refreshError.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.only(top: 8),
                        child: Text(
                          refreshError,
                          style: TextStyle(fontSize: 12.5, color: context.panel.error),
                        ),
                      ),
                    const SizedBox(height: 16),
                    FilledButton.icon(
                      onPressed: refreshing
                          ? null
                          : () async {
                              setSheetState(() {
                                refreshing = true;
                                refreshError = '';
                              });
                              try {
                                final fresh = await _fetchStats();
                                if (!mounted) return;
                                setState(() => _stats = fresh);
                                setSheetState(() {
                                  refreshing = false;
                                  stats = fresh;
                                });
                              } catch (e) {
                                setSheetState(() {
                                  refreshing = false;
                                  refreshError = e is ApiError ? e.message : e.toString();
                                });
                              }
                            },
                      style: FilledButton.styleFrom(minimumSize: const Size(0, 44)),
                      icon: refreshing
                          ? const SizedBox(
                              width: 16,
                              height: 16,
                              child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                            )
                          : const Icon(Icons.refresh, size: 18),
                      label: const Text('刷新'),
                    ),
                  ],
                );
              },
            ),
          ),
        );
      },
    );
  }

  Widget _statRow(String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        children: [
          SizedBox(
            width: 88,
            child: Text(
              label,
              style: TextStyle(fontSize: 13, color: context.panel.textMuted),
            ),
          ),
          Expanded(
            child: Text(
              value,
              style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
        ],
      ),
    );
  }

  Widget _dbChip(String label) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: context.panel.primary.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label, style: monoStyle(fontSize: 11.5, color: context.panel.primary)),
    );
  }

  Widget _keyBrowser() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const SectionTitle(icon: Icons.key_outlined, title: 'Key 浏览器'),
        const SizedBox(height: 10),
        TextField(
          controller: _matchCtrl,
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
          textInputAction: TextInputAction.search,
          onSubmitted: (_) => _rescan(),
          onChanged: (_) => _scheduleRescan(),
          decoration: const InputDecoration(hintText: 'match 过滤,如 user:*(回车立即扫描)'),
        ),
        const SizedBox(height: 10),
        if (_keysError != null) _keysErrorBar(),
        if (_keys.isEmpty && !_keysBusy && _keysError == null)
          Padding(
            padding: const EdgeInsets.only(top: 24),
            child: EmptyState(text: _match == '*' ? '暂无 Key' : '未匹配到 Key'),
          )
        else
          for (final k in _keys) ...[
            _keyRow(k),
            const SizedBox(height: 8),
          ],
        if (_cursor != '0' && !_keysBusy && _keys.isNotEmpty)
          Center(
            child: TextButton.icon(
              onPressed: _loadMore,
              icon: const Icon(Icons.expand_more, size: 18),
              label: const Text('加载更多'),
            ),
          ),
        if (_keysBusy)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 16),
            child: Center(
              child: SizedBox(
                width: 20,
                height: 20,
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
            ),
          ),
      ],
    );
  }

  Widget _keysErrorBar() {
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Row(
        children: [
          Expanded(
            child: Text(
              _keysError!,
              style: TextStyle(fontSize: 12.5, color: context.panel.error),
            ),
          ),
          TextButton(onPressed: _rescan, child: const Text('重试')),
        ],
      ),
    );
  }

  Widget _keyRow(RedisKeySummary k) {
    return PanelCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      onTap: () => _openKey(k.name),
      child: Row(
        children: [
          Expanded(
            child: Text(
              k.name,
              style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
          const SizedBox(width: 8),
          _typeChip(k.type),
          const SizedBox(width: 8),
          SizedBox(
            width: 64,
            child: Text(
              redisTtlLabel(k.ttlSeconds),
              style: TextStyle(fontSize: 12, color: context.panel.textMuted),
              textAlign: TextAlign.right,
            ),
          ),
        ],
      ),
    );
  }

  Widget _typeChip(String type) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: context.panel.primary.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        type,
        style: TextStyle(fontSize: 11.5, height: 1.3, color: context.panel.primary),
      ),
    );
  }
}
