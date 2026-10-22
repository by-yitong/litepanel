import 'dart:convert';

import 'package:dio/dio.dart';

import 'api_client.dart';

/// SSE 流式日志:GET responseType=stream,按行拆流。
/// 每行剥掉 "data: " 前缀;空行跳过;注释行(: 开头)跳过。
/// header 与 query 均带 token(EventSource 无法带 header,?token= 备用)。
extension SseApi on ApiClient {
  Stream<String> sseLines({required String path, Map<String, dynamic>? query}) async* {
    final t = token ?? '';
    final q = <String, dynamic>{...?query, 'token': t};
    final res = await dio.get<ResponseBody>(
      path,
      queryParameters: q,
      options: Options(
        responseType: ResponseType.stream,
        headers: {'Authorization': 'Bearer $t', 'Accept': 'text/event-stream'},
        receiveTimeout: null, // 长连接不设接收超时
      ),
    );
    final body = res.data;
    if (body == null) return;
    final lines = body.stream
        .cast<List<int>>()
        .transform(utf8.decoder)
        .transform(const LineSplitter());
    await for (final line in lines) {
      if (line.isEmpty || line.startsWith(':')) continue;
      if (line.startsWith('data: ')) {
        yield line.substring(6);
      } else if (line.startsWith('data:')) {
        yield line.substring(5);
      }
    }
  }
}
