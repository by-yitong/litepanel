import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'files_common.dart';

/// 文件搜索页:GET /files/search(path=进入时的目录,q=关键字)。
/// 点击结果 pop 返回其所在目录,由文件页跳转。
class FileSearchPage extends ConsumerStatefulWidget {
  const FileSearchPage({super.key, required this.rootPath});

  final String rootPath;

  @override
  ConsumerState<FileSearchPage> createState() => _FileSearchPageState();
}

class _FileSearchPageState extends ConsumerState<FileSearchPage> {
  final _ctrl = TextEditingController();
  bool _searching = false;
  bool _submitted = false;
  String? _error;
  List<SearchHit> _results = const [];

  ApiClient get _api => ref.read(apiClientProvider);

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _run() async {
    final q = _ctrl.text.trim();
    if (q.isEmpty || _searching) return;
    FocusScope.of(context).unfocus();
    setState(() {
      _searching = true;
      _error = null;
    });
    try {
      final d = await _api.get<Map<String, dynamic>>('/files/search',
          query: {'path': widget.rootPath, 'q': q});
      final list = ((d['entries'] as List?) ?? const [])
          .map((e) => SearchHit.fromMap((e as Map).cast<String, dynamic>()))
          .toList();
      if (!mounted) return;
      setState(() {
        _results = list;
        _searching = false;
        _submitted = true;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _searching = false;
        _submitted = true;
        _error = e is ApiError ? e.message : '搜索失败';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('搜索文件')),
      body: Column(
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
            child: TextField(
              controller: _ctrl,
              autofocus: true,
              textInputAction: TextInputAction.search,
              onSubmitted: (_) => _run(),
              decoration: InputDecoration(
                hintText: '在 ${widget.rootPath} 下搜索',
                suffixIcon: IconButton(
                  icon: const Icon(Icons.search, size: 22),
                  onPressed: _run,
                ),
              ),
            ),
          ),
          Expanded(child: _body()),
        ],
      ),
    );
  }

  Widget _body() {
    if (_searching) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _run);
    }
    if (!_submitted) {
      return const EmptyState(text: '输入关键字开始搜索');
    }
    if (_results.isEmpty) {
      return const EmptyState(text: '无匹配结果');
    }
    return ListView.builder(
      itemCount: _results.length,
      itemBuilder: (_, i) {
        final hit = _results[i];
        return InkWell(
          onTap: () => Navigator.of(context).pop(parentOf(hit.path)),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
            child: Row(
              children: [
                Container(
                  width: 38,
                  height: 38,
                  decoration: BoxDecoration(
                    color: context.panel.inputFill,
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: context.panel.cardBorder),
                  ),
                  child: Icon(hitIcon(hit), color: hitColor(context, hit), size: 20),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(baseNameOf(hit.path),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                              fontSize: 15, fontWeight: FontWeight.w500)),
                      const SizedBox(height: 3),
                      Text(
                        '${hit.path} · ${hit.isDir ? '目录' : formatBytes(hit.size)}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                            fontSize: 12, color: context.panel.textMuted),
                      ),
                    ],
                  ),
                ),
                Icon(Icons.chevron_right, size: 20, color: context.panel.textMuted),
              ],
            ),
          ),
        );
      },
    );
  }
}
