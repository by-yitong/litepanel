# 系统资源详情 API(/api/v1/system/resources)

v0.15:「资源管理」页数据源,提供比 `/dashboard/overview` 更细的系统指标。**admin-only**(普通用户 → `403 需要管理员权限`,未认证 → `401`)。响应 envelope 与全局一致。

采集口径(best-effort):

- 单项采集失败一律降级零值/空集合,**接口整体不返回 5xx**;
- `tempC` 一律可空(`*float64`),拿不到 → JSON `null`;磁盘温度不做(SMART 未实现,恒 `null`);
- `gpus` 无 NVIDIA 卡 / `nvidia-smi` 不可用 → 空数组 `[]`;
- CPU `percent` 为 200ms 采样;`user`/`system`/`iowait` 为服务启动以来两次 `cpu.Times` 采样的差分占比,首次请求可能为 0;速率类指标(磁盘读写)为累计值,由前端差分;
- `disks` 已过滤虚拟文件系统(tmpfs/devtmpfs/squashfs/overlay/proc/sysfs/devpts/mqueue/cgroup/cgroup2/iso9660/efivarfs/bpf/tracefs/debugfs/fuse.*)及 `/snap/`、`/boot/efi` 等虚拟挂载点;
- `gpus.memUsed`/`memTotal` 单位 MiB(`nvidia-smi --format=...,nounits` 原值);GPU 采集超时 3s。

## GET /api/v1/system/resources

无请求参数。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "uptime": 813634,
    "cpu": {"model":"...","cores":4,"threads":4,"percent":2.0,"user":1.0,"system":0.5,"iowait":0.0,
             "load1":0.11,"load5":0.08,"load15":0.03,"tempC":35.0},
    "mem": {"total":8589934592,"used":3080296832,"available":5106597888,"percent":35.9,
             "swapTotal":2147483648,"swapUsed":0},
    "disks": [{"device":"/dev/sda1","mount":"/","total":512110190592,"used":1024,"percent":0.1,
                "readBytes":123456,"writeBytes":654321,"tempC":null}],
    "net": {"rxTotal":123456789,"txTotal":987654321},
    "gpus": [{"index":0,"name":"NVIDIA GeForce RTX 3060","utilPercent":12.0,"memUsed":1024,"memTotal":12288,"tempC":46.0}]
  }
}
// 401 未登录
{ "code": 401, "message": "未认证", "data": null }
// 403 非 admin
{ "code": 403, "message": "需要管理员权限", "data": null }
```

## 响应字段

### data

| 字段 | 类型 | 说明 |
|---|---|---|
| uptime | uint64 | 系统运行秒数 |
| cpu | object | CPU 指标,见下 |
| mem | object | 内存指标,见下 |
| disks | array | 逐磁盘用量与读写累计,见下;无物理挂载点可为 `[]` |
| net | object | 网络累计:`rxTotal`/`txTotal`(uint64,字节,全接口聚合,与 Overview 同口径) |
| gpus | array | GPU 列表,见下;无 GPU/采集不可用为 `[]` |

### data.cpu

| 字段 | 类型 | 说明 |
|---|---|---|
| model | string | CPU 型号(`cpu.Info`),拿不到为 `""` |
| cores | int | 物理核数,拿不到为 0 |
| threads | int | 逻辑核数(`runtime.NumCPU()`) |
| percent | float64 | 总体利用率(%),200ms 采样 |
| user | float64 | 用户态占比(%),Times 差分;首次请求可能为 0 |
| system | float64 | 内核态占比(%),同上 |
| iowait | float64 | IO 等待占比(%),同上 |
| load1 / load5 / load15 | float64 | 负载均值;拿不到为 0 |
| tempC | float64 \| null | CPU 温度(°C):优先 coretemp/package/x86_pkg 传感器最高值,否则全部传感器最高值;拿不到 → `null` |

### data.mem

| 字段 | 类型 | 说明 |
|---|---|---|
| total / used / available | uint64 | 总量/已用/可用(字节) |
| percent | float64 | 已用占比(%) |
| swapTotal / swapUsed | uint64 | Swap 总量/已用(字节);拿不到为 0 |

### data.disks[]

| 字段 | 类型 | 说明 |
|---|---|---|
| device | string | 设备名(如 `/dev/sda1`) |
| mount | string | 挂载点(如 `/`) |
| total / used | uint64 | 容量/已用(字节);采集失败为 0 |
| percent | float64 | 已用占比(%) |
| readBytes / writeBytes | uint64 | 开机以来读/写字节累计;速率由前端差分;IO 统计拿不到为 0 |
| tempC | float64 \| null | 恒 `null`(不做 SMART) |

### data.gpus[]

| 字段 | 类型 | 说明 |
|---|---|---|
| index | int | GPU 序号(nvidia-smi) |
| name | string | GPU 名称 |
| utilPercent | float64 | GPU 利用率(%) |
| memUsed / memTotal | uint64 | 显存已用/总量(MiB) |
| tempC | float64 \| null | GPU 温度(°C);该行任何字段解析失败则整行跳过 |

## 错误码

| HTTP | 场景 |
|---|---|
| 401 | 未认证 / 令牌无效或过期 / 账号已禁用 |
| 403 | 普通用户调用(admin-only) |
