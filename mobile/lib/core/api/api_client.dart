import 'package:dio/dio.dart';

import '../storage/app_store.dart';

/// 统一业务异常:code 取 envelope 的 code(同 HTTP 状态码),message 取 envelope 的 message。
class ApiError implements Exception {
  ApiError(this.code, this.message);

  final int code;
  final String message;

  @override
  String toString() => message;
}

/// dio 单例封装:baseUrl = serverUrl + /api/v1(每次请求动态取,登录前也可用),
/// 自动附 Bearer token;响应统一拆 envelope,code!=0 抛 ApiError;401 发登出通知。
class ApiClient {
  ApiClient(AppStore appStore) : _appStore = appStore {
    _dio = Dio(BaseOptions(
      connectTimeout: const Duration(seconds: 8),
      receiveTimeout: const Duration(seconds: 30),
      headers: {'Accept': 'application/json'},
    ));
    _dio.interceptors.add(InterceptorsWrapper(
      onRequest: (options, handler) {
        options.baseUrl = '${_appStore.serverUrl ?? ''}/api/v1';
        final token = _appStore.token;
        if (token != null && token.isNotEmpty) {
          options.headers['Authorization'] = 'Bearer $token';
        }
        handler.next(options);
      },
    ));
  }

  final AppStore _appStore;
  late final Dio _dio;

  /// 401 全局回调(main 启动时赋值:清凭据并跳 /login)。
  static void Function()? onUnauthorized;

  /// 供 SSE / WebSocket 拼接用。
  String get baseUrl => '${_appStore.serverUrl ?? ''}/api/v1';
  String? get token => _appStore.token;
  Dio get dio => _dio;

  Future<T> get<T>(String path, {Map<String, dynamic>? query}) =>
      _request<T>('GET', path, query: query);

  Future<T> post<T>(String path, {Object? body}) => _request<T>('POST', path, body: body);

  Future<T> put<T>(String path, {Object? body}) => _request<T>('PUT', path, body: body);

  Future<T> delete<T>(String path, {Object? body, Map<String, dynamic>? query}) =>
      _request<T>('DELETE', path, body: body, query: query);

  Future<T> _request<T>(String method, String path,
      {Map<String, dynamic>? query, Object? body}) async {
    try {
      final res = await _dio.request<dynamic>(
        path,
        queryParameters: query,
        data: body,
        options: Options(method: method),
      );
      return _unwrap<T>(res.data);
    } on DioException catch (e) {
      // 4xx/5xx 时后端仍返回 envelope,尝试拆出 message
      final data = e.response?.data;
      if (data is Map) {
        final code = (data['code'] as num?)?.toInt() ?? e.response?.statusCode ?? -1;
        final message = (data['message'] as String?) ?? _friendly(e);
        _maybeLogout(code);
        throw ApiError(code, message);
      }
      throw ApiError(e.response?.statusCode ?? -1, _friendly(e));
    }
  }

  T _unwrap<T>(dynamic payload) {
    if (payload is Map) {
      final code = (payload['code'] as num?)?.toInt() ?? 0;
      if (code == 0) {
        final data = payload['data'];
        if (data == null) return null as dynamic;
        return data as T;
      }
      _maybeLogout(code);
      throw ApiError(code, (payload['message'] as String?) ?? '请求失败');
    }
    // 非 envelope 响应(纯文本等)原样返回
    return payload as T;
  }

  void _maybeLogout(int code) {
    if (code == 401) {
      onUnauthorized?.call();
    }
  }

  /// 面向任意面板服务器的独立请求(扫码接入 /auth/app-bind、确认网页登录
  /// /auth/qr-login/:id/confirm、切换前 /auth/me 校验等:目标服务器可能不是
  /// 当前活跃服务器,不能走本实例的动态 baseUrl)。统一拆 envelope,错误抛 ApiError。
  static Future<Map<String, dynamic>> requestServer(
    String serverUrl,
    String method,
    String path, {
    Object? body,
    String? bearer,
  }) async {
    final dio = Dio(BaseOptions(
      connectTimeout: const Duration(seconds: 8),
      receiveTimeout: const Duration(seconds: 30),
      headers: {
        'Accept': 'application/json',
        if (bearer != null && bearer.isNotEmpty) 'Authorization': 'Bearer $bearer',
      },
    ));
    try {
      final res = await dio.request<dynamic>(
        '$serverUrl/api/v1$path',
        data: body,
        options: Options(method: method),
      );
      final payload = res.data;
      if (payload is Map) {
        final code = (payload['code'] as num?)?.toInt() ?? 0;
        if (code == 0) {
          final data = payload['data'];
          return data is Map ? data.cast<String, dynamic>() : <String, dynamic>{};
        }
        throw ApiError(code, (payload['message'] as String?) ?? '请求失败');
      }
      throw ApiError(-1, '响应格式错误');
    } on DioException catch (e) {
      final data = e.response?.data;
      if (data is Map) {
        throw ApiError(
          (data['code'] as num?)?.toInt() ?? e.response?.statusCode ?? -1,
          (data['message'] as String?) ?? _friendly(e),
        );
      }
      throw ApiError(e.response?.statusCode ?? -1, _friendly(e));
    }
  }

  static String _friendly(DioException e) {
    switch (e.type) {
      case DioExceptionType.connectionTimeout:
      case DioExceptionType.sendTimeout:
      case DioExceptionType.receiveTimeout:
        return '连接超时,请检查服务器地址';
      case DioExceptionType.connectionError:
        return '无法连接服务器';
      default:
        return e.message ?? '网络请求失败';
    }
  }
}
