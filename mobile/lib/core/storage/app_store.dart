import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:path_provider/path_provider.dart';

import '../apps/app_entries.dart';
import '../settings/app_settings.dart';
import 'panel_server.dart';

/// 本地持久化:token 存 secure_storage,其余存 <文档目录>/litepanel_prefs.json。
/// 不用 shared_preferences(该插件 pigeon 通道在本机 release 包抛 NoSuchMethodError,
/// 见 2026-10 排查);JSON 文件 + dart:io 经典路径,无平台通道协议兼容问题。
/// 任一存储异常都降级为内存态(会话内可用,重启后需重登),原因打印到 logcat。
class AppStore {
  static const _kToken = 'panel_token';
  static const _kServerUrl = 'server_url';
  static const _kUsername = 'username';
  static const _kRole = 'role';
  static const _kAvatar = 'avatar';
  static const _kHomeApps = 'home_apps';
  static const _kBottomTabs = 'bottom_tabs';
  static const _kServers = 'servers';
  static const _kActiveServerId = 'activeServerId';
  static const _kFilesGrid = 'files_grid';
  static const _kSettings = 'settings';

  final FlutterSecureStorage _secure = const FlutterSecureStorage();
  final Map<String, Object?> _kv = {}; // 文件加载/写入仓;文件不可用即内存态
  File? _file;

  // 活跃会话字段(ApiClient 每次请求动态读取,语义与单服务器版一致)
  String? serverUrl;
  String? token;
  String? username;
  String? role;
  String avatar = ''; // 头像预设键(a01..a12),空串 = 首字母默认
  // 多服务器注册表
  List<PanelServer> servers = [];
  String? activeServerId;
  List<String> homeApps = kDefaultHomeApps;
  List<String> bottomTabs = kDefaultBottomTabs;
  bool filesGrid = false; // 文件页宫格视图偏好
  AppSettings settings = const AppSettings(); // 主题/外观设置(默认深色 + 默认主色)

  Future<void> init() async {
    try {
      final dir = await getApplicationDocumentsDirectory();
      final f = File('${dir.path}/litepanel_prefs.json');
      if (await f.exists()) {
        final raw = await f.readAsString();
        if (raw.isNotEmpty) {
          _kv.addAll((jsonDecode(raw) as Map).cast<String, Object?>());
        }
      }
      _file = f;
    } catch (e) {
      _file = null;
      _log('偏好文件初始化失败,本次运行为内存态', e);
    }
    token = await _secureRead(_kToken);
    serverUrl = _getString(_kServerUrl);
    username = _getString(_kUsername);
    role = _getString(_kRole);
    avatar = _getString(_kAvatar) ?? '';
    servers = parseServers(_kv[_kServers]);
    activeServerId = _getString(_kActiveServerId);
    filesGrid = _kv[_kFilesGrid] == true;
    final rawSettings = _kv[_kSettings];
    settings = AppSettings.fromJson(
        rawSettings is Map ? rawSettings.cast<String, Object?>() : null);
    // 归一含迁移:旧持久化里的 profile 项/首页与底栏重复项在此自动清洗
    final nav = normalizeHomeTabs(
      homeApps: (_kv[_kHomeApps] as List?)?.cast<String>(),
      bottomTabs: (_kv[_kBottomTabs] as List?)?.cast<String>(),
    );
    homeApps = nav.homeApps;
    bottomTabs = nav.bottomTabs;
    await _migrateLegacyServer();
  }

  /// 兼容迁移:servers 为空但旧版 serverUrl 有值 → 合成一条服务器条目并置为活跃,
  /// legacy token 同步写入该服务器的 `token_<id>`(老用户无感升级)。
  Future<void> _migrateLegacyServer() async {
    if (servers.isNotEmpty) {
      // 活跃 id 指向的条目已被删/损坏时仅纠正指针,不动会话字段
      if (activeServerId != null && !servers.any((s) => s.id == activeServerId)) {
        activeServerId = null;
        await _setString(_kActiveServerId, null);
      }
      return;
    }
    final legacy = synthesizeLegacyServer(
      serverUrl: serverUrl,
      username: username,
      role: role,
    );
    if (legacy == null) return;
    servers = [legacy];
    activeServerId = legacy.id;
    if (token != null && token!.isNotEmpty) {
      await _secureWrite(_serverTokenKey(legacy.id), token);
    }
    await _set(_kServers, [legacy.toJson()]);
    await _setString(_kActiveServerId, legacy.id);
  }

  static String _serverTokenKey(String serverId) => 'token_$serverId';

  // ---- JSON 仓读写 ----

  String? _getString(String key) => _kv[key] as String?;

  Future<void> _setString(String key, String? v) => _set(key, v);

  Future<void> _setStringList(String key, List<String> v) => _set(key, v);

  Future<void> _set(String key, Object? v) async {
    if (v == null) {
      _kv.remove(key);
    } else {
      _kv[key] = v;
    }
    final f = _file;
    if (f == null) return;
    try {
      await f.writeAsString(jsonEncode(_kv), flush: true);
    } catch (e) {
      _log('偏好文件写入失败($key),本次运行为内存态', e);
      _file = null; // 写失败后不再反复触发,余下变更留在内存
    }
  }

  /// 部分 ROM 的 Android Keystore 可能让 secure_storage 抛异常;
  /// 失败时回退到 JSON 仓(带 fb_ 前缀)。
  Future<String?> _secureRead(String key) async {
    try {
      return await _secure.read(key: key);
    } catch (e) {
      _log('secure_storage 读取失败($key),回退文件仓', e);
      return _getString('fb_$key');
    }
  }

  Future<void> _secureWrite(String key, String? value) async {
    try {
      if (value == null) {
        await _secure.delete(key: key);
      } else {
        await _secure.write(key: key, value: value);
      }
    } catch (e) {
      _log('secure_storage 写入失败($key),回退文件仓', e);
      await _setString('fb_$key', value);
    }
  }

  Future<void> setServerUrl(String? v) async {
    serverUrl = v;
    await _setString(_kServerUrl, v);
  }

  Future<void> setToken(String? v) async {
    token = v;
    await _secureWrite(_kToken, v);
  }

  Future<void> setUsername(String? v) async {
    username = v;
    await _setString(_kUsername, v);
  }

  Future<void> setRole(String? v) async {
    role = v;
    await _setString(_kRole, v);
  }

  Future<void> setAvatar(String v) async {
    avatar = v;
    await _setString(_kAvatar, v);
  }

  Future<void> setHomeApps(List<String> v) async {
    homeApps = v;
    await _setStringList(_kHomeApps, v);
  }

  Future<void> setBottomTabs(List<String> v) async {
    bottomTabs = v;
    await _setStringList(_kBottomTabs, v);
  }

  Future<void> setFilesGrid(bool v) async {
    filesGrid = v;
    await _set(_kFilesGrid, v);
  }

  Future<void> setSettings(AppSettings v) async {
    settings = v;
    await _set(_kSettings, v.toJson());
  }

  /// 登出:清凭据与会话信息,保留 serverUrl 与服务器条目;活跃服务器的 `token_<id>` 一并清除
  /// (否则服务器管理页会误判为已登录)。avatar 同属会话身份,一并清空。
  Future<void> clear() async {
    final id = activeServerId;
    await setToken(null);
    await setUsername(null);
    await setRole(null);
    await setAvatar('');
    if (id != null) await _secureWrite(_serverTokenKey(id), null);
  }

  // ---- 多服务器管理 ----

  /// 读取某服务器的 token(secure_storage,含 fb_ 回退)。
  Future<String?> readServerToken(String serverId) =>
      _secureRead(_serverTokenKey(serverId));

  /// 某服务器是否存有 token(用于「需重新登录」标记)。
  Future<bool> hasServerToken(String serverId) async {
    final t = await readServerToken(serverId);
    return t != null && t.isNotEmpty;
  }

  /// 把当前活跃会话(serverUrl/token/username/role)固化为一条服务器条目,
  /// url 相同视为同一台;同时写入该服务器的 `token_<id>` 并置为活跃。
  /// 返回落库后的条目(serverUrl 为空返回 null)。
  Future<PanelServer?> saveActiveServer({String? name}) async {
    final url = normalizeServerUrl(serverUrl ?? '');
    if (url.isEmpty) return null;
    final old = servers.where((s) => s.url == url).firstOrNull;
    final entry = PanelServer(
      id: old?.id ?? serverIdFromUrl(url),
      name: (name != null && name.isNotEmpty)
          ? name
          : (old?.name.isNotEmpty ?? false ? old!.name : hostOfUrl(url)),
      url: url,
      username: username,
      role: role,
      addedAt: (old?.addedAt.isNotEmpty ?? false)
          ? old!.addedAt
          : DateTime.now().toIso8601String(),
    );
    await upsertServer(entry);
    await _secureWrite(_serverTokenKey(entry.id), token);
    activeServerId = entry.id;
    await _setString(_kActiveServerId, entry.id);
    return entry;
  }

  /// 新增/更新服务器条目(url 相同视为同一台,更新不重复)。
  Future<void> upsertServer(PanelServer entry) async {
    servers = upsertServerList(servers, entry);
    await _set(_kServers, [for (final s in servers) s.toJson()]);
  }

  /// 切换活跃服务器:把该服务器凭据装入活跃会话字段并持久化 activeServerId。
  /// 条目不存在返回 false(调用方决定提示)。token 缺失时字段留空,由调用方校验登录态。
  Future<bool> switchServer(String serverId) async {
    final s = servers.where((e) => e.id == serverId).firstOrNull;
    if (s == null) return false;
    final t = await readServerToken(s.id);
    await setServerUrl(s.url);
    await setToken((t != null && t.isNotEmpty) ? t : null);
    await setUsername(s.username);
    await setRole(s.role);
    // avatar 属面板账号(服务端权威),条目不存:切换即清空,防串显上一账号头像
    await setAvatar('');
    activeServerId = s.id;
    await _setString(_kActiveServerId, s.id);
    return true;
  }

  /// 删除服务器条目及其 token;若删的是活跃服务器 → 自动切到剩余第一台,
  /// 删空则清空整个活跃会话。
  Future<void> removeServer(String serverId) async {
    final result = removeServerResult(servers, serverId, activeServerId);
    servers = result.servers;
    await _secureWrite(_serverTokenKey(serverId), null);
    await _set(_kServers, [for (final s in servers) s.toJson()]);
    if (result.activeId == activeServerId) return;
    if (result.activeId == null) {
      activeServerId = null;
      await _setString(_kActiveServerId, null);
      await setServerUrl(null);
      await setToken(null);
      await setUsername(null);
      await setRole(null);
      await setAvatar('');
    } else {
      await switchServer(result.activeId!);
    }
  }

  /// 401 时调用:仅清活跃 token(会话字段与服务器条目保留,登录页可预填该服务器)。
  Future<void> invalidateActiveToken() async {
    final id = activeServerId;
    await setToken(null);
    if (id != null) await _secureWrite(_serverTokenKey(id), null);
  }

  void _log(String msg, Object e) {
    // print 在 release Android 下同样写入 logcat,便于无 IDE 定位。
    // ignore: avoid_print
    print('[LitePanel] $msg: $e');
  }
}
