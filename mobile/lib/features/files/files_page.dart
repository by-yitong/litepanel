import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'file_editor_page.dart';
import 'file_search_page.dart';
import 'files_common.dart';

/// 文件管理器:页内状态机浏览目录(面包屑 + 条目列表),支持多选批量操作、
/// 新建/重命名/复制/移动/删除/压缩/解压/权限/上传/下载。
class FilesPage extends ConsumerStatefulWidget {
  const FilesPage({super.key});

  @override
  ConsumerState<FilesPage> createState() => _FilesPageState();
}

class _FilesPageState extends ConsumerState<FilesPage> {
  String _path = '/';
  bool _showHidden = false;
  bool _loading = true;
  String? _error;
  List<FsEntry> _entries = const [];

  bool _selectMode = false;
  final Set<String> _selected = {}; // 完整路径

  // 会话内排序偏好(默认按文件名升序)
  FsSortKey _sortKey = FsSortKey.name;
  bool _sortAsc = true;

  // 宫格/列表视图偏好(持久化 files_grid)
  late bool _grid;

  // 目录导航方向:1 = 进入更深(右滑入),-1 = 返回上级(左滑入)
  int _navDirection = 1;

  final ScrollController _crumbCtrl = ScrollController();

  ApiClient get _api => ref.read(apiClientProvider);

  @override
  void initState() {
    super.initState();
    _grid = ref.read(appStoreProvider).filesGrid;
    _load();
  }

  @override
  void dispose() {
    _crumbCtrl.dispose();
    super.dispose();
  }

  String _childPath(String name) => joinPath(_path, name);

  void _toast(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final d = await _api.get<Map<String, dynamic>>('/files/list',
          query: {'path': _path, if (_showHidden) 'all': '1'});
      final list = ((d['entries'] as List?) ?? const [])
          .map((e) => FsEntry.fromMap((e as Map).cast<String, dynamic>()))
          .toList();
      list.sort((a, b) => compareFsEntries(a, b, _sortKey, _sortAsc));
      if (!mounted) return;
      setState(() {
        _entries = list;
        final echo = d['path'] as String?;
        if (echo != null && echo.isNotEmpty) _path = echo;
        _loading = false;
        _error = null;
        // 清掉已不存在的选中项
        final alive = list.map((e) => _childPath(e.name)).toSet();
        _selected.retainAll(alive);
        if (_selectMode && _selected.isEmpty) _selectMode = false;
      });
      _scrollCrumbToEnd();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : '加载失败';
      });
    }
  }

  void _scrollCrumbToEnd() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!_crumbCtrl.hasClients) return;
      _crumbCtrl.jumpTo(_crumbCtrl.position.maxScrollExtent);
    });
  }

  // ------------------------------------------------------------- 导航

  void _enter(String dir) {
    setState(() {
      _navDirection = _directionTo(dir);
      _path = dir;
      _selectMode = false;
      _selected.clear();
    });
    _load();
  }

  /// 目录切换方向:进入更深 → 1;返回更浅 → -1;跳分支(面包屑)→ 1。
  /// 注意 '/' 本身没有尾斜杠,按"任意绝对路径都以 / 开头"特判根目录。
  int _directionTo(String newPath) {
    if (newPath.startsWith(_path == '/' ? '/' : '$_path/')) return 1;
    if (_path.startsWith(newPath == '/' ? '/' : '$newPath/')) return -1;
    return 1;
  }

  void _up() => _enter(parentOf(_path));

  void _exitSelect() => setState(() {
        _selectMode = false;
        _selected.clear();
      });

  void _toggleSelect(String path) => setState(() {
        if (_selected.contains(path)) {
          _selected.remove(path);
          if (_selected.isEmpty) _selectMode = false;
        } else {
          _selected.add(path);
        }
      });

  void _toggleSelectAll() {
    final all = _entries.map((e) => _childPath(e.name)).toSet();
    setState(() {
      if (_selected.containsAll(all)) {
        _selected.clear();
        _selectMode = false;
      } else {
        _selected.addAll(all);
      }
    });
  }

  Future<void> _openSearch() async {
    final target = await pushRoot<String>(
      context,
      (_) => FileSearchPage(rootPath: _path),
    );
    if (target != null && target.isNotEmpty && mounted) _enter(target);
  }

  Future<void> _openFile(FsEntry e) async {
    final p = _childPath(e.name);
    if (isTextFileName(e.name)) {
      await pushRoot<void>(
        context,
        (_) => FileEditorPage(path: p, name: e.name),
      );
      if (mounted) _load();
      return;
    }
    final ok = await ConfirmSheet.show(
      context,
      title: '下载 ${e.name}?',
      confirmLabel: '下载',
    );
    if (!ok || !mounted) return;
    final err = await downloadAndShare(context, _api, p, e.name);
    if (err != null) {
      _toast(err);
    } else {
      _toast('已下载,可在分享面板保存');
    }
  }

  // ------------------------------------------------------------- 写操作

  Future<void> _createEntry({required bool isDir}) async {
    final ctrl = TextEditingController();
    try {
      await FormSheet.show(
        context,
        title: isDir ? '新建文件夹' : '新建文件',
        submitLabel: '创建',
        children: [
          TextFormField(
            controller: ctrl,
            autofocus: true,
            decoration: const InputDecoration(hintText: '名称'),
            validator: (v) =>
                (v == null || v.trim().isEmpty) ? '请输入名称' : null,
          ),
        ],
        onSubmit: () async {
          await _api.post(isDir ? '/files/mkdir' : '/files/create',
              body: {'path': joinPath(_path, ctrl.text.trim())});
          if (!mounted) return;
          _toast(isDir ? '文件夹已创建' : '文件已创建');
          _load();
        },
      );
    } finally {
      ctrl.dispose();
    }
  }

  Future<void> _rename(FsEntry e) async {
    final ctrl = TextEditingController(text: _childPath(e.name));
    try {
      await FormSheet.show(
        context,
        title: '重命名',
        submitLabel: '确认',
        children: [
          TextFormField(
            controller: ctrl,
            decoration: const InputDecoration(hintText: '目标完整路径'),
            validator: (v) =>
                (v == null || !v.trim().startsWith('/')) ? '必须是以 / 开头的绝对路径' : null,
          ),
        ],
        onSubmit: () async {
          await _api.post('/files/rename', body: {
            'path': _childPath(e.name),
            'newPath': ctrl.text.trim(),
          });
          if (!mounted) return;
          _toast('已重命名');
          _load();
        },
      );
    } finally {
      ctrl.dispose();
    }
  }

  /// 复制/移动:多选逐项 POST /files/copy 或 /files/move {src,dst}。
  Future<void> _transfer({required bool move}) async {
    final paths = _selected.toList();
    final ctrl = TextEditingController(text: _path);
    try {
      await FormSheet.show(
        context,
        title: move ? '移动到' : '复制到',
        submitLabel: '确认',
        children: [
          TextFormField(
            controller: ctrl,
            decoration: const InputDecoration(hintText: '目标目录绝对路径'),
            validator: (v) =>
                (v == null || !v.trim().startsWith('/')) ? '必须是以 / 开头的绝对路径' : null,
          ),
        ],
        onSubmit: () async {
          final dir = ctrl.text.trim();
          for (final src in paths) {
            await _api.post(move ? '/files/move' : '/files/copy',
                body: {'src': src, 'dst': joinPath(dir, baseNameOf(src))});
          }
          if (!mounted) return;
          _toast('${move ? '已移动' : '已复制'} ${paths.length} 项');
          _exitSelect();
          _load();
        },
      );
    } finally {
      ctrl.dispose();
    }
  }

  /// 删除:默认移入回收站(permanent=false),可选永久删除(不可恢复);
  /// POST /files/delete {paths, permanent}。
  Future<void> _delete(List<String> paths) async {
    if (paths.isEmpty) return;
    final choice = await RecycleDeleteSheet.show(
      context,
      title: paths.length == 1
          ? '删除 ${baseNameOf(paths.first)}?'
          : '删除选中的 ${paths.length} 项?',
      message: '移入回收站后可在回收站恢复;永久删除不可恢复。',
      // 文件永久删除一键即发请求(无输名等更强确认),追加二次危险确认
      confirmPermanent: true,
    );
    if (choice == null || !mounted) return;
    final permanent = choice == RecycleDeleteChoice.permanent;
    try {
      await _api.post('/files/delete', body: {
        'paths': paths,
        'permanent': permanent,
      });
      if (!mounted) return;
      _toast(permanent ? '已永久删除' : '已移入回收站');
      if (_selectMode) _exitSelect();
      _load();
    } catch (e) {
      _toast(e is ApiError ? e.message : '操作失败,请检查网络后重试');
    }
  }

  Future<void> _compress(List<String> paths) async {
    if (paths.isEmpty) return;
    final first = baseNameOf(paths.first);
    final ctrl = TextEditingController(
        text: joinPath(_path, paths.length == 1 ? '$first.tar.gz' : 'archive.tar.gz'));
    try {
      await FormSheet.show(
        context,
        title: '压缩为 tar.gz',
        submitLabel: '压缩',
        children: [
          TextFormField(
            controller: ctrl,
            decoration: const InputDecoration(hintText: '压缩包完整路径(以 .tar.gz / .tgz 结尾)'),
            validator: (v) {
              final t = (v ?? '').trim().toLowerCase();
              if (!t.startsWith('/')) return '必须是以 / 开头的绝对路径';
              if (!t.endsWith('.tar.gz') && !t.endsWith('.tgz')) {
                return '必须以 .tar.gz 或 .tgz 结尾';
              }
              return null;
            },
          ),
        ],
        onSubmit: () async {
          await _api.post('/files/compress',
              body: {'paths': paths, 'dest': ctrl.text.trim()});
          if (!mounted) return;
          _toast('已压缩');
          if (_selectMode) _exitSelect();
          _load();
        },
      );
    } finally {
      ctrl.dispose();
    }
  }

  Future<void> _extract(FsEntry e) async {
    final ctrl = TextEditingController(text: _path);
    try {
      await FormSheet.show(
        context,
        title: '解压 ${e.name}',
        submitLabel: '解压',
        children: [
          TextFormField(
            controller: ctrl,
            decoration: const InputDecoration(hintText: '目标目录绝对路径'),
            validator: (v) =>
                (v == null || !v.trim().startsWith('/')) ? '必须是以 / 开头的绝对路径' : null,
          ),
        ],
        onSubmit: () async {
          await _api.post('/files/extract',
              body: {'src': _childPath(e.name), 'dest': ctrl.text.trim()});
          if (!mounted) return;
          _toast('已解压');
          _load();
        },
      );
    } finally {
      ctrl.dispose();
    }
  }

  Future<void> _chmod(List<String> paths, String prefillMode) async {
    if (paths.isEmpty) return;
    final ctrl = TextEditingController(text: modeToOctal(prefillMode));
    try {
      await FormSheet.show(
        context,
        title: '修改权限',
        submitLabel: '确认',
        children: [
          TextFormField(
            controller: ctrl,
            decoration: const InputDecoration(hintText: '八进制权限,如 0644'),
            validator: (v) {
              final t = (v ?? '').trim();
              if (t.length < 3 || t.length > 4 || !RegExp(r'^[0-7]+$').hasMatch(t)) {
                return '需为八进制字符串,如 0644';
              }
              return null;
            },
          ),
        ],
        onSubmit: () async {
          await _api.post('/files/chmod',
              body: {'paths': paths, 'mode': ctrl.text.trim()});
          if (!mounted) return;
          _toast('权限已修改');
          if (_selectMode) _exitSelect();
          _load();
        },
      );
    } finally {
      ctrl.dispose();
    }
  }

  Future<void> _upload() async {
    final err = await pickAndUpload(context, _api, _path);
    if (err != null) {
      _toast(err);
    } else {
      _toast('上传完成');
      _load();
    }
  }

  // ------------------------------------------------------------- 行菜单 / 顶栏菜单

  List<PopupMenuEntry<String>> _rowMenuItems(FsEntry e) => [
        const PopupMenuItem(value: 'rename', child: Text('重命名')),
        const PopupMenuItem(value: 'compress', child: Text('压缩')),
        if (isArchiveName(e.name))
          const PopupMenuItem(value: 'extract', child: Text('解压')),
        const PopupMenuItem(value: 'delete', child: Text('删除')),
      ];

  void _onRowMenu(String action, FsEntry e) {
    switch (action) {
      case 'rename':
        _rename(e);
      case 'compress':
        _compress([_childPath(e.name)]);
      case 'extract':
        _extract(e);
      case 'delete':
        _delete([_childPath(e.name)]);
    }
  }

  void _onTopMenu(String action) {
    switch (action) {
      case 'refresh':
        _load();
      case 'mkdir':
        _createEntry(isDir: true);
      case 'create':
        _createEntry(isDir: false);
      case 'upload':
        _upload();
      case 'trash':
        context.push('/trash');
    }
  }

  // ------------------------------------------------------------- UI

  @override
  Widget build(BuildContext context) {
    return PopScope(
      canPop: _path == '/' && !_selectMode,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        if (_selectMode) {
          _exitSelect();
          return;
        }
        if (_path != '/') _up();
      },
      child: Scaffold(
        appBar: _appBar(),
        body: Column(
          children: [
            if (!_selectMode) _breadcrumb(),
            _toolbar(),
            Expanded(child: _body()),
            if (_selectMode) _actionBar(),
          ],
        ),
      ),
    );
  }

  PreferredSizeWidget _appBar() {
    return AppBar(
      leading: _selectMode
          ? IconButton(
              icon: const Icon(Icons.close),
              onPressed: _exitSelect,
            )
          : null,
      title: Text(_selectMode ? '已选 ${_selected.length} 项' : (_path == '/' ? '文件' : baseNameOf(_path))),
      actions: [
        if (!_selectMode) ...[
          IconButton(
            tooltip: _showHidden ? '隐藏隐藏文件' : '显示隐藏文件',
            icon: Icon(_showHidden ? Icons.visibility_outlined : Icons.visibility_off_outlined),
            onPressed: () {
              setState(() => _showHidden = !_showHidden);
              _load();
            },
          ),
          IconButton(
            tooltip: '搜索',
            icon: const Icon(Icons.search_outlined),
            onPressed: _openSearch,
          ),
          PopupMenuButton<String>(
            tooltip: '更多操作',
            onSelected: _onTopMenu,
            itemBuilder: (_) => const [
              PopupMenuItem(value: 'refresh', child: Text('刷新')),
              PopupMenuItem(value: 'mkdir', child: Text('新建文件夹')),
              PopupMenuItem(value: 'create', child: Text('新建文件')),
              PopupMenuItem(value: 'upload', child: Text('上传文件')),
              PopupMenuItem(value: 'trash', child: Text('回收站')),
            ],
          ),
        ],
      ],
    );
  }

  Widget _breadcrumb() {
    final parts = _path.split('/')..removeWhere((s) => s.isEmpty);
    final crumbs = <(String, String)>[('根目录', '/')];
    var acc = '';
    for (final p in parts) {
      acc = '$acc/$p';
      crumbs.add((p, acc));
    }
    return Container(
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: context.panel.cardBorder)),
      ),
      height: 40,
      child: SingleChildScrollView(
        controller: _crumbCtrl,
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: Row(
          children: [
            for (var i = 0; i < crumbs.length; i++) ...[
              if (i > 0)
                Padding(
                  padding: EdgeInsets.symmetric(horizontal: 4),
                  child: Text('›', style: TextStyle(color: context.panel.textMuted)),
                ),
              InkWell(
                borderRadius: BorderRadius.circular(8),
                onTap: () => _enter(crumbs[i].$2),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 8),
                  child: Text(
                    crumbs[i].$1,
                    style: i == crumbs.length - 1
                        ? TextStyle(
                            fontSize: 13, fontWeight: FontWeight.w600, color: context.panel.primary)
                        : TextStyle(fontSize: 13, color: context.panel.textMuted),
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  /// 面包屑下方的工具栏行(选择模式下也显示):排序 | 视图切换 + 多选。
  Widget _toolbar() {
    return Container(
      height: 44,
      padding: const EdgeInsets.only(left: 16, right: 8),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: context.panel.cardBorder)),
      ),
      child: Row(
        children: [
          _sortButton(),
          const Spacer(),
          IconButton(
            tooltip: _grid ? '列表显示' : '宫格显示',
            visualDensity: VisualDensity.compact,
            icon: Icon(_grid ? Icons.view_list_rounded : Icons.grid_view_rounded,
                size: 22, color: context.panel.textPrimary),
            onPressed: _toggleView,
          ),
          IconButton(
            tooltip: _selectMode ? '退出多选' : '多选',
            visualDensity: VisualDensity.compact,
            icon: Icon(Icons.library_add_check_rounded,
                size: 22,
                color: _selectMode ? context.panel.primary : context.panel.textPrimary),
            onPressed: () {
              if (_selectMode) {
                _exitSelect();
              } else {
                setState(() => _selectMode = true);
              }
            },
          ),
        ],
      ),
    );
  }

  static String _sortLabel(FsSortKey key) => switch (key) {
        FsSortKey.name => '按文件名',
        FsSortKey.size => '按大小',
        FsSortKey.time => '按时间',
      };

  static String _sortMenuLabel(FsSortKey key) => switch (key) {
        FsSortKey.name => '文件名',
        FsSortKey.size => '大小',
        FsSortKey.time => '修改时间',
      };

  PopupMenuButton<String> _sortButton() {
    return PopupMenuButton<String>(
      tooltip: '排序',
      onSelected: _onSortSelected,
      itemBuilder: (_) => [
        for (final key in FsSortKey.values)
          PopupMenuItem(
            value: key.name,
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    _sortMenuLabel(key),
                    style: key == _sortKey
                        ? TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                            color: context.panel.primary)
                        : null,
                  ),
                ),
                if (key == _sortKey)
                  Icon(Icons.check, size: 16, color: context.panel.primary),
              ],
            ),
          ),
        const PopupMenuDivider(),
        PopupMenuItem(
          value: 'asc',
          child: Row(
            children: [
              const Expanded(child: Text('升序')),
              if (_sortAsc)
                Icon(Icons.check, size: 16, color: context.panel.primary),
            ],
          ),
        ),
        PopupMenuItem(
          value: 'desc',
          child: Row(
            children: [
              const Expanded(child: Text('降序')),
              if (!_sortAsc)
                Icon(Icons.check, size: 16, color: context.panel.primary),
            ],
          ),
        ),
      ],
      child: InkWell(
        borderRadius: BorderRadius.circular(8),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 10),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(_sortLabel(_sortKey),
                  style: TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w600,
                      color: context.panel.textPrimary)),
              const SizedBox(width: 2),
              Icon(_sortAsc ? Icons.arrow_upward : Icons.arrow_downward,
                  size: 14, color: context.panel.textMuted),
            ],
          ),
        ),
      ),
    );
  }

  /// 选中相同 key → 切升降向;不同 key → 该 key + 默认升序;组 2 直接设方向。
  void _onSortSelected(String action) {
    setState(() {
      switch (action) {
        case 'asc':
          _sortAsc = true;
        case 'desc':
          _sortAsc = false;
        default:
          final key = FsSortKey.values.byName(action);
          if (key == _sortKey) {
            _sortAsc = !_sortAsc;
          } else {
            _sortKey = key;
            _sortAsc = true;
          }
      }
      _entries = [..._entries]
        ..sort((a, b) => compareFsEntries(a, b, _sortKey, _sortAsc));
    });
  }

  /// 切宫格/列表并写回持久化偏好(失败不影响会话内状态)。
  void _toggleView() {
    setState(() => _grid = !_grid);
    unawaited(ref.read(appStoreProvider).setFilesGrid(_grid));
  }

  Widget _body() {
    return RefreshIndicator(
      onRefresh: _load,
      child: AnimatedSwitcher(
        duration: const Duration(milliseconds: 250),
        switchInCurve: Curves.easeOutCubic,
        switchOutCurve: Curves.easeInCubic,
        transitionBuilder: _navTransition,
        layoutBuilder: (currentChild, previousChildren) => Stack(
          alignment: Alignment.center,
          children: [...previousChildren, ?currentChild],
        ),
        child: KeyedSubtree(
          key: ValueKey(_path),
          child: CustomScrollView(
            physics: const AlwaysScrollableScrollPhysics(),
            slivers: [
              if (_loading)
                const SliverFillRemaining(
                  hasScrollBody: false,
                  child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
                )
              else if (_error != null)
                SliverFillRemaining(
                  hasScrollBody: false,
                  child: ErrorRetry(message: _error!, onRetry: _load),
                )
              else if (_entries.isEmpty)
                const SliverFillRemaining(
                  hasScrollBody: false,
                  child: EmptyState(text: '空目录'),
                )
              else if (_grid)
                SliverPadding(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                  sliver: SliverGrid.builder(
                    itemCount: _entries.length,
                    gridDelegate:
                        const SliverGridDelegateWithMaxCrossAxisExtent(
                      maxCrossAxisExtent: 120,
                      mainAxisSpacing: 8,
                      crossAxisSpacing: 8,
                      mainAxisExtent: 144,
                    ),
                    itemBuilder: (_, i) => _gridCell(_entries[i]),
                  ),
                )
              else
                SliverList.builder(
                  itemCount: _entries.length,
                  itemBuilder: (_, i) => _tile(_entries[i]),
                ),
            ],
          ),
        ),
      ),
    );
  }

  /// 目录切换的方向感知过渡:进入更深从右滑入、返回从左滑入(幅度 1/12 屏宽,克制);
  /// 系统"减弱动画"开启时只做淡入淡出。只动 transform/opacity,无过冲曲线。
  Widget _navTransition(Widget child, Animation<double> animation) {
    if (MediaQuery.of(context).disableAnimations) {
      return FadeTransition(opacity: animation, child: child);
    }
    // 入场 child 的 key 即当前路径;旧 child(反放动画)取相反方向
    final isIncoming = child.key == ValueKey(_path);
    final dx = 0.08 * (isIncoming ? _navDirection : -_navDirection);
    return FadeTransition(
      opacity: animation,
      child: SlideTransition(
        position: Tween<Offset>(begin: Offset(dx, 0), end: Offset.zero)
            .animate(animation),
        child: child,
      ),
    );
  }

  Widget _tile(FsEntry e) {
    final p = _childPath(e.name);
    final checked = _selected.contains(p);
    final subtitle =
        '${e.isDir ? '目录' : formatBytes(e.size)} · ${formatTime(e.modTime)} · ${e.mode}';
    return InkWell(
      onTap: () {
        if (_selectMode) {
          _toggleSelect(p);
        } else if (e.isDir) {
          _enter(p);
        } else {
          _openFile(e);
        }
      },
      onLongPress: () {
        if (!_selectMode) {
          setState(() {
            _selectMode = true;
            _selected.add(p);
          });
        }
      },
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
        child: Row(
          children: [
            if (_selectMode)
              Padding(
                padding: const EdgeInsets.only(right: 4),
                child: Checkbox(
                  value: checked,
                  visualDensity: VisualDensity.compact,
                  onChanged: (_) => _toggleSelect(p),
                ),
              ),
            Container(
              width: 38,
              height: 38,
              decoration: BoxDecoration(
                color: context.panel.inputFill,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: context.panel.cardBorder),
              ),
              child: Icon(entryIcon(e), color: entryColor(context, e), size: 20),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(e.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w500)),
                  const SizedBox(height: 3),
                  Text(subtitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
                ],
              ),
            ),
            if (!_selectMode)
              PopupMenuButton<String>(
                icon: Icon(Icons.more_vert, size: 20, color: context.panel.textMuted),
                onSelected: (action) => _onRowMenu(action, e),
                itemBuilder: (_) => _rowMenuItems(e),
              ),
          ],
        ),
      ),
    );
  }

  /// 宫格单元格:垂直居中列(图标容器 + 名称 2 行 + 副标题),右上角叠层——
  /// 非选择态为行菜单入口,选择态为圆形勾选指示。点击/长按语义与列表 [_tile] 一致。
  Widget _gridCell(FsEntry e) {
    final p = _childPath(e.name);
    final checked = _selected.contains(p);
    return InkWell(
      borderRadius: BorderRadius.circular(12),
      onTap: () {
        if (_selectMode) {
          _toggleSelect(p);
        } else if (e.isDir) {
          _enter(p);
        } else {
          _openFile(e);
        }
      },
      onLongPress: () {
        if (!_selectMode) {
          setState(() {
            _selectMode = true;
            _selected.add(p);
          });
        }
      },
      child: Stack(
        children: [
          Padding(
            padding: const EdgeInsets.only(top: 14, left: 4, right: 4, bottom: 6),
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Container(
                  width: 56,
                  height: 56,
                  decoration: BoxDecoration(
                    color: context.panel.inputFill,
                    borderRadius: BorderRadius.circular(14),
                    border: Border.all(color: context.panel.cardBorder),
                  ),
                  child: Icon(entryIcon(e), color: entryColor(context, e), size: 28),
                ),
                const SizedBox(height: 8),
                Text(e.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w500,
                        height: 1.25,
                        color: context.panel.textPrimary)),
                const SizedBox(height: 3),
                Text(e.isDir ? '目录' : formatBytes(e.size),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                        fontSize: 11, height: 1.3, color: context.panel.textMuted)),
              ],
            ),
          ),
          Positioned(
            top: 2,
            right: 2,
            child: _selectMode
                ? (checked
                    ? Container(
                        width: 20,
                        height: 20,
                        decoration: BoxDecoration(
                          color: context.panel.primary,
                          shape: BoxShape.circle,
                        ),
                        child: const Icon(Icons.check, size: 14, color: Colors.white),
                      )
                    : Container(
                        width: 20,
                        height: 20,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          border: Border.all(color: context.panel.cardBorder, width: 1.5),
                        ),
                      ))
                : PopupMenuButton<String>(
                    tooltip: '更多操作',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                    icon: Icon(Icons.more_vert,
                        size: 16, color: context.panel.textMuted),
                    onSelected: (action) => _onRowMenu(action, e),
                    itemBuilder: (_) => _rowMenuItems(e),
                  ),
          ),
        ],
      ),
    );
  }

  Widget _actionBar() {
    final selectedEntries =
        _entries.where((e) => _selected.contains(_childPath(e.name))).toList();
    final paths = selectedEntries.map((e) => _childPath(e.name)).toList();
    final hasSel = paths.isNotEmpty;
    final singleFile = selectedEntries.length == 1 && !selectedEntries.first.isDir;
    return Container(
      decoration: BoxDecoration(
        color: context.panel.card,
        border: Border(top: BorderSide(color: context.panel.cardBorder)),
      ),
      child: SafeArea(
        top: false,
        child: SizedBox(
          height: 56,
          child: ListView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.symmetric(horizontal: 8),
            children: [
              _barBtn('全选', Icons.select_all_outlined, _toggleSelectAll),
              _barBtn('复制', Icons.copy_all_outlined,
                  hasSel ? () => _transfer(move: false) : null),
              _barBtn('移动', Icons.drive_file_move_outlined,
                  hasSel ? () => _transfer(move: true) : null),
              _barBtn('删除', Icons.delete_outline, hasSel ? () => _delete(paths) : null),
              _barBtn('压缩', Icons.folder_zip_outlined, hasSel ? () => _compress(paths) : null),
              _barBtn('权限', Icons.key_outlined,
                  hasSel ? () => _chmod(paths, selectedEntries.first.mode) : null),
              if (singleFile)
                _barBtn('下载', Icons.download_outlined,
                    () => _downloadSingle(selectedEntries.first)),
              _barBtn('取消', Icons.close, _exitSelect),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> _downloadSingle(FsEntry e) async {
    final err = await downloadAndShare(context, _api, _childPath(e.name), e.name);
    if (err != null) {
      _toast(err);
    } else {
      _toast('已下载,可在分享面板保存');
    }
  }

  Widget _barBtn(String label, IconData icon, VoidCallback? onTap) {
    final enabled = onTap != null;
    return InkWell(
      borderRadius: BorderRadius.circular(10),
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            Icon(icon, size: 18, color: enabled ? context.panel.primary : context.panel.textMuted),
            const SizedBox(height: 2),
            Text(label,
                style: TextStyle(
                    fontSize: 11,
                    color: enabled ? context.panel.textPrimary : context.panel.textMuted)),
          ],
        ),
      ),
    );
  }
}
