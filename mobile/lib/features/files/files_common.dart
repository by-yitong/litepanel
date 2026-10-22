// 文件管理器公共模型与工具:条目模型、路径工具、图标/颜色映射、上传与下载。

import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path_provider/path_provider.dart';
import 'package:share_plus/share_plus.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/theme.dart';

/// 目录条目(files.md `entry` 结构:name/size/isDir/mode/modTime)。
class FsEntry {
  const FsEntry({
    required this.name,
    required this.size,
    required this.isDir,
    required this.mode,
    required this.modTime,
  });

  factory FsEntry.fromMap(Map<String, dynamic> m) => FsEntry(
        name: m['name'] as String? ?? '',
        size: (m['size'] as num?)?.toInt() ?? 0,
        isDir: m['isDir'] == true,
        mode: m['mode'] as String? ?? '',
        modTime: m['modTime'] as String? ?? '',
      );

  final String name;
  final int size;
  final bool isDir;
  final String mode;
  final String modTime;
}

/// 搜索结果条目(files.md search 返回:path/size/isDir)。
class SearchHit {
  const SearchHit({required this.path, required this.size, required this.isDir});

  factory SearchHit.fromMap(Map<String, dynamic> m) => SearchHit(
        path: m['path'] as String? ?? '',
        size: (m['size'] as num?)?.toInt() ?? 0,
        isDir: m['isDir'] == true,
      );

  final String path;
  final int size;
  final bool isDir;
}

// --------------------------------------------------------------- 排序

/// 文件列表排序键(会话内记忆,不持久化;默认 name + 升序)。
enum FsSortKey { name, size, time }

/// 时间串比较:能解析按时间先后,解析失败回退原始字符串比较。
int _compareModTime(String a, String b) {
  final ta = DateTime.tryParse(a);
  final tb = DateTime.tryParse(b);
  if (ta != null && tb != null) return ta.compareTo(tb);
  return a.compareTo(b);
}

/// 供 List.sort 使用的条目比较器:目录恒排在文件前(不受升降向影响);
/// 同类型内按 [key] 比较(name 忽略大小写 / size 按数值 / time 按修改时间),
/// 结果按 [asc] 定升降向;键值相同时按文件名兜底保证次序稳定。
int compareFsEntries(FsEntry a, FsEntry b, FsSortKey key, bool asc) {
  if (a.isDir != b.isDir) return a.isDir ? -1 : 1;
  var r = switch (key) {
    FsSortKey.name => a.name.toLowerCase().compareTo(b.name.toLowerCase()),
    FsSortKey.size => a.size.compareTo(b.size),
    FsSortKey.time => _compareModTime(a.modTime, b.modTime),
  };
  if (r == 0) r = a.name.toLowerCase().compareTo(b.name.toLowerCase());
  return asc ? r : -r;
}

// --------------------------------------------------------------- 路径工具

/// 目录 + 名称 → 完整路径(dir 必为以 / 开头的绝对路径)。
String joinPath(String dir, String name) =>
    dir == '/' ? '/$name' : '$dir/$name';

/// 父目录;根目录返回自身。
String parentOf(String path) {
  if (path == '/') return '/';
  final i = path.lastIndexOf('/');
  return i <= 0 ? '/' : path.substring(0, i);
}

/// 取路径最后一段(basename)。
String baseNameOf(String path) {
  if (path == '/') return '/';
  return path.substring(path.lastIndexOf('/') + 1);
}

// --------------------------------------------------------------- 类型判定

const _textExts = <String>{
  'txt', 'md', 'json', 'yaml', 'yml', 'xml', 'html', 'htm', 'css', 'scss',
  'js', 'ts', 'jsx', 'tsx', 'sh', 'bash', 'conf', 'cfg', 'ini', 'log', 'env',
  'go', 'py', 'java', 'dart', 'toml', 'sql', 'c', 'h', 'cpp', 'hpp', 'rs',
  'rb', 'php', 'pl', 'lua', 'service', 'properties', 'lock', 'mod', 'sum',
};

/// 是否可编辑文本(按扩展名判定;.env/.gitignore 等点文件视为文本)。
bool isTextFileName(String name) {
  final n = baseNameOf(name).toLowerCase();
  if (n.startsWith('.') && !n.contains('.', 1)) return true;
  final dot = n.lastIndexOf('.');
  if (dot <= 0) return false;
  return _textExts.contains(n.substring(dot + 1));
}

/// 是否服务端支持的压缩格式(.tar.gz / .tgz / .zip)。
bool isArchiveName(String name) {
  final n = name.toLowerCase();
  return n.endsWith('.tar.gz') || n.endsWith('.tgz') || n.endsWith('.zip');
}

bool isImageName(String name) {
  const exts = {'png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp'};
  final n = baseNameOf(name).toLowerCase();
  final dot = n.lastIndexOf('.');
  return dot > 0 && exts.contains(n.substring(dot + 1));
}

bool isMediaName(String name) {
  const exts = {'mp4', 'mkv', 'avi', 'mov', 'mp3', 'flac', 'wav', 'ogg'};
  final n = baseNameOf(name).toLowerCase();
  final dot = n.lastIndexOf('.');
  return dot > 0 && exts.contains(n.substring(dot + 1));
}

// --------------------------------------------------------------- 图标 / 颜色

IconData entryIcon(FsEntry e) {
  if (e.isDir) return Icons.folder_rounded;
  if (isArchiveName(e.name)) return Icons.folder_zip_outlined;
  if (isImageName(e.name)) return Icons.image_outlined;
  if (isMediaName(e.name)) return Icons.movie_outlined;
  if (isTextFileName(e.name)) return Icons.description_outlined;
  return Icons.insert_drive_file_outlined;
}

Color entryColor(BuildContext context, FsEntry e) {
  if (e.isDir) return context.panel.primary;
  if (isArchiveName(e.name)) return context.panel.stopped;
  if (isImageName(e.name) || isMediaName(e.name)) return const Color(0xFF38BDF8);
  if (isTextFileName(e.name)) return const Color(0xFF7DA2FF);
  return context.panel.textMuted;
}

IconData hitIcon(SearchHit h) => h.isDir
    ? Icons.folder_rounded
    : entryIcon(FsEntry(name: baseNameOf(h.path), size: h.size, isDir: false, mode: '', modTime: ''));

Color hitColor(BuildContext context, SearchHit h) => h.isDir ? context.panel.primary : context.panel.textMuted;

/// `drwxr-xr-x` → `755`(去掉首字符类型位,按 9 位权限换算八进制)。
String modeToOctal(String mode) {
  if (mode.length < 10) return '';
  var value = 0;
  for (var i = 1; i < 10; i++) {
    if (mode[i] != '-') value += 1 << (9 - i);
  }
  return value.toRadixString(8).padLeft(3, '0');
}

// --------------------------------------------------------------- 网络/传输

/// dio 直接调用(不走 envelope 拆包)时的错误转 ApiError。
ApiError apiErrorFromDio(DioException e) {
  final data = e.response?.data;
  if (data is Map) {
    final code = (data['code'] as num?)?.toInt() ?? e.response?.statusCode ?? -1;
    final message = (data['message'] as String?) ?? '请求失败';
    return ApiError(code, message);
  }
  return ApiError(e.response?.statusCode ?? -1, e.message ?? '网络请求失败');
}

/// 选文件并上传到 [dir](契约:POST /files/upload,dir + file + files[])。
/// 返回 null = 成功或用户取消;否则为错误信息(由调用方 SnackBar 展示)。
Future<String?> pickAndUpload(
  BuildContext context,
  ApiClient api,
  String dir,
) async {
  final picked = await FilePicker.pickFiles(type: FileType.any);
  final files = picked.where((f) => f.path != null).toList();
  if (files.isEmpty) return null;
  if (!context.mounted) return null;

  var dialogOpen = false;
  try {
    showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (_) => const Dialog(
        backgroundColor: Colors.transparent,
        child: Center(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            CircularProgressIndicator(strokeWidth: 2),
            SizedBox(height: 12),
            Text('上传中…', style: TextStyle(fontSize: 13, color: Colors.white)),
          ]),
        ),
      ),
    );
    dialogOpen = true;

    final form = FormData();
    form.fields.add(MapEntry('dir', dir));
    for (var i = 0; i < files.length; i++) {
      form.files.add(MapEntry(
        i == 0 ? 'file' : 'files[]',
        await MultipartFile.fromFile(files[i].path!, filename: files[i].name),
      ));
    }
    final res = await api.dio.post<dynamic>('/files/upload', data: form);
    final body = res.data;
    if (body is Map && ((body['code'] as num?)?.toInt() ?? 0) != 0) {
      return (body['message'] as String?) ?? '上传失败';
    }
    return null;
  } on DioException catch (e) {
    return apiErrorFromDio(e).message;
  } catch (e) {
    return '上传失败:$e';
  } finally {
    if (dialogOpen && context.mounted) {
      Navigator.of(context).pop();
    }
  }
}

/// 下载文件到临时目录并拉起系统分享(GET /files/download,文件流非 envelope)。
/// 返回 null = 成功;否则为错误信息。
Future<String?> downloadAndShare(
  BuildContext context,
  ApiClient api,
  String path,
  String name,
) async {
  if (!context.mounted) return null;

  var dialogOpen = false;
  try {
    showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (_) => const Dialog(
        backgroundColor: Colors.transparent,
        child: Center(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            CircularProgressIndicator(strokeWidth: 2),
            SizedBox(height: 12),
            Text('下载中…', style: TextStyle(fontSize: 13, color: Colors.white)),
          ]),
        ),
      ),
    );
    dialogOpen = true;

    final res = await api.dio.get<ResponseBody>(
      '/files/download',
      queryParameters: {'path': path},
      options: Options(
        responseType: ResponseType.stream,
        validateStatus: (s) => s != null && s < 500,
        headers: {'Accept': '*/*'},
      ),
    );

    // 400(是目录)/404(不存在)等:响应体是 JSON envelope
    if ((res.statusCode ?? 0) >= 400) {
      var msg = '下载失败(${res.statusCode})';
      final bytes = <int>[];
      try {
        await for (final chunk in res.data!.stream) {
          bytes.addAll(chunk);
        }
        final decoded = jsonDecode(utf8.decode(bytes));
        if (decoded is Map && decoded['message'] is String) {
          msg = decoded['message'] as String;
        }
      } catch (_) {}
      return msg;
    }

    final tmp = await getTemporaryDirectory();
    final file = File(joinPath(tmp.path, name));
    final sink = file.openWrite();
    try {
      await res.data!.stream.cast<List<int>>().pipe(sink);
    } catch (_) {
      await sink.close();
      rethrow;
    }

    // 先收起 loading 弹窗,再拉起系统分享面板
    if (dialogOpen && context.mounted) {
      Navigator.of(context).pop();
      dialogOpen = false;
    }
    if (!context.mounted) return null;
    await SharePlus.instance.share(ShareParams(
      files: [XFile(file.path)],
      fileNameOverrides: [name],
    ));
    return null;
  } on DioException catch (e) {
    return apiErrorFromDio(e).message;
  } catch (e) {
    return '下载失败:$e';
  } finally {
    if (dialogOpen && context.mounted) {
      Navigator.of(context).pop();
    }
  }
}
