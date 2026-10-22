import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_sqlite_detail_page.dart';
import 'db_sqlite_models.dart';

/// SQLite 引擎 pane(所有登录用户;admin 见全部,普通用户仅自己的文件库)。
/// 右上角「+」新建文件库;点击行进入详情(表清单 + 表数据浏览,VACUUM 在 AppBar)。
class SqliteServersPane extends ConsumerStatefulWidget {
  const SqliteServersPane({super.key});

  @override
  ConsumerState<SqliteServersPane> createState() => _SqliteServersPaneState();
}

class _SqliteServersPaneState extends ConsumerState<SqliteServersPane> {
  List<SqliteFile>? _files;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/db/sqlite/files');
      if (!mounted) return;
      setState(() {
        _files = [
          for (final e in list) SqliteFile.fromMap((e as Map).cast<String, dynamic>()),
        ];
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  void _snack(String msg, {bool error = false}) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg, style: TextStyle(color: error ? context.panel.error : null)),
      ));
  }

  /// 新建文件库:POST /db/sqlite/files {name}(名称白名单 ^[A-Za-z0-9_]+$,1-64)。
  Future<void> _add() async {
    final nameCtrl = TextEditingController();
    var created = false;
    await FormSheet.show(
      context,
      title: '新建文件库',
      submitLabel: '创建',
      children: [
        TextFormField(
          controller: nameCtrl,
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
          decoration: const InputDecoration(hintText: '文件库名'),
          validator: sqliteNameValidator,
        ),
        const SizedBox(height: 8),
        Text(
          '名称仅允许字母、数字、下划线,长度 1-64;创建后生成同名 .db 空库文件。',
          style: TextStyle(fontSize: 12, color: context.panel.textMuted),
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).post<dynamic>(
          '/db/sqlite/files',
          body: {'name': nameCtrl.text.trim()},
        );
        created = true;
      },
    );
    if (!created || !mounted) return;
    _snack('文件库已创建');
    _load();
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 4, 8, 0),
          child: Align(
            alignment: Alignment.centerRight,
            child: IconButton(
              tooltip: '新建文件库',
              icon: const Icon(Icons.add),
              onPressed: _add,
            ),
          ),
        ),
        Expanded(child: _listArea()),
      ],
    );
  }

  Widget _listArea() {
    if (_loading && _files == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final files = _files;
    if (_error != null && files == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (files == null || files.isEmpty) {
      return const EmptyState(text: '暂无文件库,点右上角 + 新建');
    }
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      itemCount: files.length,
      separatorBuilder: (_, _) => const SizedBox(height: 12),
      itemBuilder: (context, i) => _card(files[i]),
    );
  }

  Widget _card(SqliteFile f) {
    return PanelCard(
      onTap: () async {
        await pushRoot<void>(context, (_) => SqliteDetailPage(file: f));
        if (mounted) _load();
      },
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            f.name,
            style: monoStyle(color: context.panel.textPrimary, fontSize: 14, weight: FontWeight.w600),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
          const SizedBox(height: 4),
          Row(
            children: [
              Text(f.sizeLabel, style: monoStyle(fontSize: 12, color: context.panel.textMuted)),
              const SizedBox(width: 10),
              Text(
                f.tablesLabel,
                style: TextStyle(fontSize: 12, color: context.panel.textMuted),
              ),
              const SizedBox(width: 10),
              Icon(Icons.person_outline, size: 14, color: context.panel.textMuted),
              const SizedBox(width: 4),
              Expanded(
                child: Text(
                  f.ownerName.isEmpty ? '—' : f.ownerName,
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
