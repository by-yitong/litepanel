import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/features/docker/docker_overview_models.dart';

void main() {
  group('groupContainerState', () {
    test('running → running', () {
      expect(groupContainerState('running'), ContainerStateGroup.running);
    });

    test('paused/restarting/dead → abnormal', () {
      expect(groupContainerState('paused'), ContainerStateGroup.abnormal);
      expect(groupContainerState('restarting'), ContainerStateGroup.abnormal);
      expect(groupContainerState('dead'), ContainerStateGroup.abnormal);
    });

    test('exited/created/removing → idle', () {
      expect(groupContainerState('exited'), ContainerStateGroup.idle);
      expect(groupContainerState('created'), ContainerStateGroup.idle);
      expect(groupContainerState('removing'), ContainerStateGroup.idle);
    });

    test('空串/未知值 → idle', () {
      expect(groupContainerState(''), ContainerStateGroup.idle);
      expect(groupContainerState('unknown'), ContainerStateGroup.idle);
      expect(groupContainerState('RUNNING'), ContainerStateGroup.idle);
    });
  });

  group('composeStatusIsRunning', () {
    test('null → false', () {
      expect(composeStatusIsRunning(null), isFalse);
    });

    test('空串/纯空白 → false', () {
      expect(composeStatusIsRunning(''), isFalse);
      expect(composeStatusIsRunning('   '), isFalse);
    });

    test('docker compose ls 形态', () {
      expect(composeStatusIsRunning('running(2)'), isTrue);
      expect(composeStatusIsRunning('exited(1)'), isFalse);
      expect(composeStatusIsRunning('paused'), isFalse);
      expect(composeStatusIsRunning('restarting'), isFalse);
    });

    test('大小写与首尾空白不敏感', () {
      expect(composeStatusIsRunning('RUNNING'), isTrue);
      expect(composeStatusIsRunning('  Running(3) '), isTrue);
    });
  });

  group('kDockerTaskTypes', () {
    test('含镜像拉取/编排操作/应用安装', () {
      expect(kDockerTaskTypes.contains('image.pull'), isTrue);
      expect(kDockerTaskTypes.contains('compose.op'), isTrue);
      expect(kDockerTaskTypes.contains('app_install'), isTrue);
      expect(kDockerTaskTypes.contains('cron'), isFalse);
    });
  });

  group('buildCreateContainerPayload', () {
    test('正常全字段:name/image trim、description 保留、行均合法', () {
      final payload = buildCreateContainerPayload(
        name: '  my-nginx ',
        description: ' 测试容器 ',
        image: ' nginx:1.27 ',
        autoStart: true,
        ports: const [
          (host: '8080', container: '80', protocol: 'tcp'),
          (host: '53', container: '53', protocol: 'udp'),
        ],
        volumes: const [(host: '/opt/data', container: '/data')],
        env: const [(name: 'KEY', value: 'v')],
      );
      expect(payload, <String, Object?>{
        'name': 'my-nginx',
        'description': '测试容器',
        'mode': 'docker',
        'image': 'nginx:1.27',
        'ports': [
          {'host': 8080, 'container': 80, 'protocol': 'tcp'},
          {'host': 53, 'container': 53, 'protocol': 'udp'},
        ],
        'volumes': [
          {'host': '/opt/data', 'container': '/data'},
        ],
        'env': [
          {'name': 'KEY', 'value': 'v'},
        ],
        'autoStart': true,
      });
    });

    test('description 空白 → 省略键', () {
      final payload = buildCreateContainerPayload(
        name: 'a',
        description: '   ',
        image: 'nginx',
        autoStart: false,
        ports: const [],
        volumes: const [],
        env: const [],
      );
      expect(payload.containsKey('description'), isFalse);
      expect(payload['autoStart'], isFalse);
      expect(payload['mode'], 'docker');
    });

    test('端口行非法(越界/非整数/单侧空/非法协议)整行丢弃', () {
      final payload = buildCreateContainerPayload(
        name: 'a',
        image: 'nginx',
        autoStart: false,
        ports: const [
          (host: '0', container: '80', protocol: 'tcp'), // host 越界
          (host: '65536', container: '80', protocol: 'tcp'), // host 越界
          (host: '8080', container: 'abc', protocol: 'tcp'), // container 非整数
          (host: '8080', container: '', protocol: 'tcp'), // container 空
          (host: '  ', container: '80', protocol: 'tcp'), // host 空白
          (host: '8080', container: '80', protocol: 'sctp'), // 协议非法
          (host: '1', container: '65535', protocol: 'udp'), // 合法
        ],
        volumes: const [],
        env: const [],
      );
      expect(payload['ports'], [
        {'host': 1, 'container': 65535, 'protocol': 'udp'},
      ]);
    });

    test('卷/环境变量行任一侧空白整行丢弃,保留值 trim', () {
      final payload = buildCreateContainerPayload(
        name: 'a',
        image: 'nginx',
        autoStart: false,
        ports: const [],
        volumes: const [
          (host: '/opt/data', container: ''), // container 空 → 丢弃
          (host: ' ', container: '/data'), // host 空 → 丢弃
          (host: ' /a ', container: ' /b '), // 合法,trim
        ],
        env: const [
          (name: 'K', value: ''), // value 空 → 丢弃
          (name: '', value: 'v'), // name 空 → 丢弃
          (name: ' K ', value: ' v '), // 合法,trim
        ],
      );
      expect(payload['volumes'], [
        {'host': '/a', 'container': '/b'},
      ]);
      expect(payload['env'], [
        {'name': 'K', 'value': 'v'},
      ]);
    });

    test('空列表照常提交空数组键', () {
      final payload = buildCreateContainerPayload(
        name: 'a',
        image: 'nginx',
        autoStart: false,
        ports: const [],
        volumes: const [],
        env: const [],
      );
      expect(payload['ports'], isEmpty);
      expect(payload['volumes'], isEmpty);
      expect(payload['env'], isEmpty);
    });
  });
}
