import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/utils/panel_qr.dart';

void main() {
  group('parsePanelQr:bind', () {
    test('完整参数:u/t/n 均解析,urlDecode 生效', () {
      const raw =
          'litepanel://bind?u=http%3A%2F%2F192.168.1.10%3A8899&t=TICKET-123&n=MyPanel';
      final qr = parsePanelQr(raw);
      expect(qr, isA<PanelBindQr>());
      final bind = qr! as PanelBindQr;
      expect(bind.url, 'http://192.168.1.10:8899');
      expect(bind.ticket, 'TICKET-123');
      expect(bind.name, 'MyPanel');
    });

    test('缺 n:name 为 null', () {
      const raw = 'litepanel://bind?u=http%3A%2F%2Fp.local%3A8899&t=ABC';
      final bind = parsePanelQr(raw)! as PanelBindQr;
      expect(bind.name, isNull);
      expect(bind.ticket, 'ABC');
    });

    test('u 无 scheme:规范化补 http:// 并去尾斜杠', () {
      const raw = 'litepanel://bind?u=192.168.1.5%3A8899%2F&t=T';
      final bind = parsePanelQr(raw)! as PanelBindQr;
      expect(bind.url, 'http://192.168.1.5:8899');
    });

    test('缺 t 或缺 u:非法返回 null', () {
      expect(parsePanelQr('litepanel://bind?u=http%3A%2F%2Fa.local'), isNull);
      expect(parsePanelQr('litepanel://bind?t=ONLY_TICKET'), isNull);
      expect(parsePanelQr('litepanel://bind'), isNull);
    });
  });

  group('parsePanelQr:login', () {
    test('u/k 均解析', () {
      const raw =
          'litepanel://login?u=http%3A%2F%2F192.168.1.10%3A8899&k=qr-abc-123';
      final qr = parsePanelQr(raw);
      expect(qr, isA<PanelLoginQr>());
      final login = qr! as PanelLoginQr;
      expect(login.url, 'http://192.168.1.10:8899');
      expect(login.qrId, 'qr-abc-123');
    });

    test('缺 k 或缺 u:非法返回 null', () {
      expect(parsePanelQr('litepanel://login?u=http%3A%2F%2Fa.local'), isNull);
      expect(parsePanelQr('litepanel://login?k=onlykey'), isNull);
    });
  });

  group('parsePanelQr:非法内容', () {
    test('非 litepanel 协议', () {
      expect(parsePanelQr('https://example.com/qr'), isNull);
      expect(parsePanelQr('http://192.168.1.1:8899'), isNull);
      expect(parsePanelQr('weixin://dl/business'), isNull);
    });

    test('未知 litepanel host', () {
      expect(parsePanelQr('litepanel://other?u=x&t=y'), isNull);
    });

    test('乱码/空串', () {
      expect(parsePanelQr('random text not a url'), isNull);
      expect(parsePanelQr(''), isNull);
    });

    test('畸形百分号转义:截断多字节序列令 queryParameters 抛异常,按无效码返回 null', () {
      // %zz/%gg 等非法 hex 会被 Dart 宽松放行;截断的多字节序列才抛 FormatException
      expect(parsePanelQr('litepanel://bind?u=%E0%A4%A&t=abc'), isNull);
      expect(parsePanelQr('litepanel://login?u=http%3A%2F%2Fx&k=%E0%A4%A'), isNull);
    });
  });
}
