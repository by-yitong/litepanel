import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/storage/panel_server.dart';

PanelServer _s({
  required String name,
  required String url,
  String? username,
  String? role,
  String? remark,
  String? id,
  String addedAt = '2026-01-01T00:00:00.000',
}) {
  final norm = normalizeServerUrl(url);
  return PanelServer(
    id: id ?? serverIdFromUrl(norm),
    name: name,
    url: norm,
    username: username,
    role: role,
    remark: remark,
    addedAt: addedAt,
  );
}

void main() {
  group('normalizeServerUrl', () {
    test('trim + 去尾斜杠 + 补 http://', () {
      expect(normalizeServerUrl(' 192.168.1.10:8899/ '), 'http://192.168.1.10:8899');
      expect(normalizeServerUrl('http://a.local///'), 'http://a.local');
      expect(normalizeServerUrl('https://a.local:8443/'), 'https://a.local:8443');
      expect(normalizeServerUrl('panel.cn'), 'http://panel.cn');
    });

    test('空串保持空', () {
      expect(normalizeServerUrl('   '), '');
      expect(normalizeServerUrl(''), '');
    });
  });

  group('serverIdFromUrl', () {
    test('同一 url 恒定,不同 url 不同', () {
      final a1 = serverIdFromUrl('http://a.local:8899');
      final a2 = serverIdFromUrl('http://a.local:8899');
      final b = serverIdFromUrl('http://b.local:8899');
      expect(a1, a2);
      expect(a1, isNot(b));
      expect(a1, matches(RegExp(r'^[0-9a-f]{8}$')));
    });
  });

  group('upsertServerList', () {
    test('新 url 追加', () {
      final list = upsertServerList([], _s(name: 'A', url: 'http://a.local'));
      expect(list.length, 1);
      final list2 = upsertServerList(list, _s(name: 'B', url: 'http://b.local'));
      expect(list2.length, 2);
      expect(list2.map((s) => s.name), ['A', 'B']);
    });

    test('url 相同视为同一台:沿用旧 id/addedAt,更新其余字段,不重复', () {
      final old = _s(name: '旧名', url: 'http://a.local', username: 'u1');
      final incoming = PanelServer(
        id: 'will-be-replaced',
        name: '新名',
        url: normalizeServerUrl('http://a.local/'),
        username: 'u2',
        role: 'admin',
        addedAt: '2099-01-01T00:00:00.000',
      );
      final next = upsertServerList([old], incoming);
      expect(next.length, 1);
      final merged = next.single;
      expect(merged.id, old.id, reason: '应沿用旧 id');
      expect(merged.addedAt, old.addedAt, reason: '应沿用旧 addedAt');
      expect(merged.name, '新名');
      expect(merged.username, 'u2');
      expect(merged.role, 'admin');
    });

    test('upsert 合并 remark:incoming.remark ?? old.remark', () {
      final old = _s(name: 'A', url: 'http://a.local', remark: '旧备注');
      // incoming 无备注 → 保留旧备注
      expect(upsertServerList([old], _s(name: 'B', url: 'http://a.local')).single.remark,
          '旧备注');
      // incoming 带新备注 → 覆盖
      expect(
          upsertServerList([old], _s(name: 'C', url: 'http://a.local', remark: '新备注'))
              .single
              .remark,
          '新备注');
    });

    test('incoming 名称为空时保留旧名称', () {
      final old = _s(name: '旧名', url: 'http://a.local');
      final next = upsertServerList([old], _s(name: '', url: 'http://a.local'));
      expect(next.single.name, '旧名');
    });
  });

  group('removeServerResult', () {
    final a = _s(name: 'A', url: 'http://a.local');
    final b = _s(name: 'B', url: 'http://b.local');
    final c = _s(name: 'C', url: 'http://c.local');

    test('删除非活跃:活跃位不变', () {
      final r = removeServerResult([a, b, c], b.id, a.id);
      expect(r.servers.map((s) => s.name), ['A', 'C']);
      expect(r.activeId, a.id);
    });

    test('删除活跃:切到剩余第一台', () {
      final r = removeServerResult([a, b, c], a.id, a.id);
      expect(r.servers.map((s) => s.name), ['B', 'C']);
      expect(r.activeId, b.id);
    });

    test('删除最后一台:活跃位为 null', () {
      final r = removeServerResult([a], a.id, a.id);
      expect(r.servers, isEmpty);
      expect(r.activeId, isNull);
    });

    test('删除不存在 id:原样返回', () {
      final r = removeServerResult([a, b], 'nope', b.id);
      expect(r.servers.length, 2);
      expect(r.activeId, b.id);
    });
  });

  group('synthesizeLegacyServer(旧版迁移合成)', () {
    test('serverUrl 为空返回 null', () {
      expect(synthesizeLegacyServer(serverUrl: null), isNull);
      expect(synthesizeLegacyServer(serverUrl: '   '), isNull);
    });

    test('合成条目:id 由 url 派生,name 取 host,携带用户信息', () {
      final s = synthesizeLegacyServer(
        serverUrl: 'http://192.168.1.10:8899/',
        username: 'admin',
        role: 'admin',
      )!;
      expect(s.id, serverIdFromUrl('http://192.168.1.10:8899'));
      expect(s.url, 'http://192.168.1.10:8899');
      expect(s.name, '192.168.1.10');
      expect(s.username, 'admin');
      expect(s.role, 'admin');
      expect(s.addedAt, isNotEmpty);
    });
  });

  group('parseServers(脏数据容错)', () {
    test('非列表/空值回退空列表', () {
      expect(parseServers(null), isEmpty);
      expect(parseServers('garbage'), isEmpty);
    });

    test('跳过损坏条目,恢复合法条目', () {
      final list = parseServers([
        {
          'id': 'abc',
          'name': 'A',
          'url': 'http://a.local',
          'username': 'u',
          'role': 'admin',
          'addedAt': '2026-01-01T00:00:00.000',
        },
        'garbage',
        <String, Object?>{'name': '缺 url'},
      ]);
      expect(list.length, 1);
      expect(list.single.id, 'abc');
      expect(list.single.url, 'http://a.local');
    });

    test('toJson → fromJson 往返一致', () {
      final s = _s(name: 'A', url: 'http://a.local', username: 'u', role: 'admin');
      final back = PanelServer.fromJson(s.toJson());
      expect(back.id, s.id);
      expect(back.name, s.name);
      expect(back.url, s.url);
      expect(back.username, s.username);
      expect(back.role, s.role);
      expect(back.addedAt, s.addedAt);
    });
  });

  group('remark 字段', () {
    test('copyWith 更新 remark 且不影响其他字段', () {
      final s = _s(name: 'A', url: 'http://a.local', remark: '原备注');
      final s2 = s.copyWith(remark: '新备注');
      expect(s2.remark, '新备注');
      expect(s2.name, 'A');
      expect(s2.id, s.id);
      expect(s2.url, s.url);
      expect(s.remark, '原备注', reason: '原对象不变');
      expect(_s(name: 'B', url: 'http://b.local').copyWith(name: 'C').remark, isNull);
    });

    test('remark json 往返一致(非空才写 key)', () {
      final s = _s(name: 'A', url: 'http://a.local', remark: '主控节点');
      final json = s.toJson();
      expect(json['remark'], '主控节点');
      final back = PanelServer.fromJson(json.cast<String, Object?>());
      expect(back.remark, '主控节点');
      // 无 remark 的对象不写 key
      expect(_s(name: 'B', url: 'http://b.local').toJson().containsKey('remark'), isFalse);
    });

    test('旧数据无 remark → null', () {
      final back = PanelServer.fromJson({
        'id': 'abc',
        'name': 'A',
        'url': 'http://a.local',
        'username': 'u',
        'role': 'admin',
        'addedAt': '2026-01-01T00:00:00.000',
      });
      expect(back.remark, isNull);
      expect(back.toJson().containsKey('remark'), isFalse);
    });
  });

  group('parseServerMetrics', () {
    test('正常 json 全字段解析', () {
      final m = parseServerMetrics({
        'cpu': {'percent': 12.5},
        'mem': {
          'percent': 45.2,
          'used': 8 * 1024 * 1024 * 1024,
          'total': 16 * 1024 * 1024 * 1024,
        },
        'disk': {'percent': 77},
        'load': {'load1': 0.42},
        'uptime': 3600,
        'net': {'rxTotal': 1, 'txTotal': 2},
      });
      expect(m.cpuPercent, 12.5);
      expect(m.memPercent, 45.2);
      expect(m.memUsed, 8 * 1024 * 1024 * 1024);
      expect(m.memTotal, 16 * 1024 * 1024 * 1024);
      expect(m.diskPercent, 77);
      expect(m.load1, 0.42);
      expect(m.uptime, 3600);
    });

    test('缺字段容错为 0', () {
      final empty = parseServerMetrics(const {});
      expect(empty.cpuPercent, 0);
      expect(empty.memPercent, 0);
      expect(empty.memUsed, 0);
      expect(empty.memTotal, 0);
      expect(empty.diskPercent, 0);
      expect(empty.load1, 0);
      expect(empty.uptime, 0);

      final partial = parseServerMetrics({
        'cpu': {'percent': 5},
        'mem': {'used': 1024}, // 缺 percent/total
      });
      expect(partial.cpuPercent, 5);
      expect(partial.memUsed, 1024);
      expect(partial.memPercent, 0);
      expect(partial.memTotal, 0);
    });
  });

  group('sortServers(排序纯函数)', () {
    final a = _s(name: 'alpha', url: 'http://a.local');
    final b = _s(name: 'Beta', url: 'http://b.local');
    final c = _s(name: 'gamma', url: 'http://c.local'); // 无指标
    final servers = [a, b, c];
    final metrics = {
      a.id: const ServerMetrics(
          cpuPercent: 10,
          memPercent: 50,
          memUsed: 1,
          memTotal: 2,
          diskPercent: 30,
          load1: 0.1,
          uptime: 100),
      b.id: const ServerMetrics(
          cpuPercent: 90,
          memPercent: 20,
          memUsed: 1,
          memTotal: 2,
          diskPercent: 80,
          load1: 0.2,
          uptime: 900),
    };

    List<String> names(List<PanelServer> l) => l.map((s) => s.name).toList();

    test('默认 = 添加顺序', () {
      expect(names(sortServers(servers, metrics, ServerSortMode.added)),
          ['alpha', 'Beta', 'gamma']);
    });

    test('名称升序(忽略大小写)', () {
      expect(names(sortServers(servers, metrics, ServerSortMode.name)),
          ['alpha', 'Beta', 'gamma']);
    });

    test('CPU 降序,无指标排最后', () {
      expect(names(sortServers(servers, metrics, ServerSortMode.cpu)),
          ['Beta', 'alpha', 'gamma']);
    });

    test('内存/磁盘/运行时长降序,无指标排最后', () {
      expect(names(sortServers(servers, metrics, ServerSortMode.mem)),
          ['alpha', 'Beta', 'gamma']);
      expect(names(sortServers(servers, metrics, ServerSortMode.disk)),
          ['Beta', 'alpha', 'gamma']);
      expect(names(sortServers(servers, metrics, ServerSortMode.uptime)),
          ['Beta', 'alpha', 'gamma']);
    });

    test('全部无指标:保持原顺序', () {
      expect(names(sortServers(servers, const {}, ServerSortMode.cpu)),
          ['alpha', 'Beta', 'gamma']);
    });
  });
}
