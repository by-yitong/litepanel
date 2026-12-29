# Files 文件管理器 API

基础前缀 `/api/v1`,全部接口需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与全站一致:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP>,"message":"<说明>","data":null}`。

**多用户(v0.6)**:普通用户的文件系统视角被锁定在家目录 `/home/<username>/` 内(站点位于 `www/` 子目录)——请求路径按用户视角解释(`/x` 服务端解析为 `<root>/x`),响应中的 `path` 回译回用户视角;穿越或经符号链接逃出根目录 → `403` `路径超出可用范围`;首次访问自动创建根目录。admin 维持全盘绝对路径,行为不变。

**共享挂载(v0.7)**:被共享给自己的 **static 站点**根目录会以只读或可读写形式挂进用户视角的 `/@shared/` 命名空间:

- 挂载点前缀:`/@shared/<归属用户名>/<站点根目录名>`,如 `/@shared/alice/example.com`(`/shares/mine` 返回的 `mountPrefix` 即该值;两字段含义见 [shares.md](shares.md))。
- 前缀按**整段匹配**:`/@shared/alice/ex` 不匹配挂载 `/@shared/alice/example.com`,按普通路径落到自身根目录解析。
- 挂载内穿越(`../`)或符号链接逃出该站点根目录 → `403` `路径超出可用范围`;响应路径回译为挂载前缀形式。
- 可写性:授权含 `manage` → 挂载可写;仅 `view` → 只读,写类操作(mkdir / create / rename / copy / move / delete / chmod / compress / extract / upload / PUT content)命中该前缀 → `403` `该目录为只读共享`。copy / compress / extract 只校验写入目标(源可读)。
- proxy 站点无根目录、根目录在归属人家目录 `www/` 之外,均不产生挂载;站点删除或授权撤销后挂载即时消失。
- admin 不经挂载视角,维持全盘绝对路径。

## 通用规则

- **所有路径参数必须以 `/` 开头**(绝对路径),否则 `400`。
- **写类操作**(mkdir / create / rename / copy / move / delete / chmod / compress / extract / upload / PUT content)拒绝 `/proc`、`/sys`、`/dev` 及其子路径,否则 `400`。读类接口(list / content / download / search)不限制。
- 路径会先做清理(`filepath.Clean`),如 `/proc/../etc` 等价于 `/etc` 再做校验。
- 变更类操作成功统一返回 `data: {"ok": true}`。
- 目录条目 `entry` 结构:`{name, size, isDir, mode, modTime}`;`size` 目录恒为 `0`;`mode` 为 `drwxr-xr-x` 形式;`modTime` 为 RFC3339 字符串。

### 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 路径非绝对 / 写操作命中系统目录禁区 / 目标已存在 / 参数缺失或格式错误 / 二进制或超 2MB 文件读取 / 不支持的压缩格式 / 压缩包路径穿越 |
| 401 | 未认证 |
| 403 | 穿越/符号链接逃逸(`路径超出可用范围`)/ 写操作命中只读共享挂载(`该目录为只读共享`) |
| 404 | 读取/操作的目标不存在 |
| 500 | 文件系统 IO 失败 |

---

## GET /api/v1/files/list

目录列表。目录优先、同类按名称排序;`all=1` 含 `.` 开头隐藏条目。

| 参数 | 位置 | 说明 |
|---|---|---|
| path | query | 目录绝对路径,必填 |
| all | query | `1` 含隐藏文件,默认 `0` |

```json
// 200
{
  "code": 0, "message": "success",
  "data": {
    "path": "/home/alice/www",
    "entries": [
      { "name": "sites",  "size": 0,    "isDir": true,  "mode": "drwxr-xr-x", "modTime": "2026-10-17T09:30:00+08:00" },
      { "name": "a.txt",  "size": 12,   "isDir": false, "mode": "-rw-r--r--", "modTime": "2026-10-17T09:31:00+08:00" },
      { "name": "b.txt",  "size": 4096, "isDir": false, "mode": "-rw-r--r--", "modTime": "2026-10-16T18:02:11+08:00" }
    ]
  }
}
// 400 path 非绝对 / path 是文件
{ "code": 400, "message": "路径必须以 / 开头: \"rel\"", "data": null }
// 404 目录不存在
{ "code": 404, "message": "路径不存在: /no/such/dir", "data": null }
```

## GET /api/v1/files/content

读取文本文件。超过 2MB 或二进制(非 UTF-8 或含 NUL 字节)→ 400。

| 参数 | 位置 | 说明 |
|---|---|---|
| path | query | 文件绝对路径,必填 |

```json
// 200(binary 恒为 false;二进制文件直接 400)
{
  "code": 0, "message": "success",
  "data": { "path": "/home/alice/www/a.txt", "size": 12, "content": "hello world\n", "binary": false }
}
// 400 二进制
{ "code": 400, "message": "二进制文件不支持读取: /home/alice/www/logo.png", "data": null }
// 400 超过 2MB
{ "code": 400, "message": "文件超过 2MB,拒绝读取: /home/alice/www/big.log", "data": null }
// 400 是目录
{ "code": 400, "message": "不能读取目录内容: /home/alice/www", "data": null }
// 404 不存在
{ "code": 404, "message": "路径不存在: /home/alice/www/nope.txt", "data": null }
```

## PUT /api/v1/files/content

保存文本。已存在文件保留原权限;新文件 `0644`;父目录必须存在。

```json
// 请求
{ "path": "/home/alice/www/a.txt", "content": "hello panel\n" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 父目录不存在
{ "code": 400, "message": "父目录不存在: /home/alice/www/no", "data": null }
// 400 目标是目录 / 路径非绝对 / 写禁区
{ "code": 400, "message": "目标是目录,不能保存文件内容: /home/alice/www", "data": null }
```

## POST /api/v1/files/mkdir

新建目录(含父级,`0755`)。已存在 → 400。

```json
// 请求
{ "path": "/home/alice/www/newdir/sub" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 已存在
{ "code": 400, "message": "路径已存在: /home/alice/www/newdir", "data": null }
```

## POST /api/v1/files/create

新建空文件(`0644`)。已存在 → 400;父目录必须存在。

```json
// 请求
{ "path": "/home/alice/www/newdir/a.txt" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 已存在
{ "code": 400, "message": "文件已存在: /home/alice/www/newdir/a.txt", "data": null }
```

## POST /api/v1/files/rename

重命名/移动单项。源不存在 → 404;目标已存在 → 400;目标父目录不存在 → 400。

```json
// 请求
{ "path": "/home/alice/www/a.txt", "newPath": "/home/alice/www/b.txt" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 目标已存在
{ "code": 400, "message": "目标路径已存在: /home/alice/www/b.txt", "data": null }
// 404 源不存在
{ "code": 404, "message": "路径不存在: /home/alice/www/a.txt", "data": null }
```

## POST /api/v1/files/copy

递归复制(目录递归、文件保留源权限)。源不存在 → 404;目标已存在 → 400;自动创建目标父目录。

```json
// 请求
{ "src": "/home/alice/www/site1", "dst": "/backup/site1" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 目标已存在
{ "code": 400, "message": "目标路径已存在: /backup/site1", "data": null }
// 404 源不存在
{ "code": 404, "message": "路径不存在: /home/alice/www/site1", "data": null }
```

## POST /api/v1/files/move

移动。优先 `os.Rename`,跨设备(EXDEV)自动回退为复制+删除。错误语义同 rename(源 404 / 目标已存在 400)。

```json
// 请求
{ "src": "/home/alice/www/site1", "dst": "/home/alice/www/site2" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
```

## POST /api/v1/files/delete

批量递归删除。不存在的路径跳过,不报错。逐条处理,遇错立即返回(已处理条目不回滚)。

**回收站(默认)**:`permanent` 缺省 `false`,逐条**移入回收站**(而非直删),可在 [trash.md](trash.md) 的文件回收站中恢复/彻底删除/等待保留期(默认 30 天)自动清理。入站沿用现有校验(绝对路径、写禁区、顶层系统目录、只读共享挂载);`permanent: true` 跳过回收站维持直删。

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| paths | string[] | 是 | 待删除路径(用户视角绝对路径) |
| permanent | bool | 否 | `true` 永久删除(跳过回收站);缺省 `false` 入回收站 |

```json
// 请求(默认入回收站)
{ "paths": ["/home/alice/www/a.txt", "/home/alice/www/olddir", "/already/gone"] }
// 200(第三个路径不存在,静默跳过)
{ "code": 0, "message": "success", "data": { "ok": true } }
// 请求(永久删除)
{ "paths": ["/home/alice/www/a.txt"], "permanent": true }
// 400 命中写禁区
{ "code": 400, "message": "禁止对系统目录执行写操作: /proc", "data": null }
```

审计:`files.delete`(permanent 时 detail 注明「永久删除」)。

## POST /api/v1/files/chmod

批量修改权限。`mode` 为八进制字符串;解析失败 → 400;不存在的路径跳过。

```json
// 请求
{ "paths": ["/home/alice/www/a.txt", "/home/alice/www/b.sh"], "mode": "0755" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 mode 非八进制
{ "code": 400, "message": "mode 解析失败(需八进制字符串,如 0644): \"999\"", "data": null }
```

## POST /api/v1/files/compress

打包 tar.gz。`dest` 必须以 `.tar.gz` 或 `.tgz` 结尾(不区分大小写);归档内各 `paths` 以其 basename 为根;`dest` 不能位于待压缩路径内部。

```json
// 请求
{ "paths": ["/home/alice/www/site1", "/home/alice/www/a.txt"], "dest": "/backup/site1.tar.gz" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 dest 后缀不合法
{ "code": 400, "message": "dest 必须以 .tar.gz 或 .tgz 结尾: /backup/x.zip", "data": null }
// 400 paths 为空 / dest 父目录不存在 / dest 位于待压缩路径内部
// 404 任一待压缩路径不存在
{ "code": 404, "message": "路径不存在: /home/alice/www/site1", "data": null }
```

## POST /api/v1/files/extract

解压 `.tar.gz` / `.tgz` / `.zip` 到 `dest`(自动创建)。其他格式 → 400;逐条目校验,拒绝 `../` 路径穿越与绝对路径条目(400)。

```json
// 请求
{ "src": "/backup/site1.tar.gz", "dest": "/home/alice/www/restored" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 不支持的格式
{ "code": 400, "message": "仅支持 .tar.gz / .tgz / .zip: /backup/x.rar", "data": null }
// 400 恶意压缩包(含 ../ 条目)
{ "code": 400, "message": "压缩包内含非法路径(路径穿越): \"../evil.txt\"", "data": null }
// 400 损坏的压缩包(非合法 gzip/zip)
{ "code": 400, "message": "不是合法的 gzip/tar.gz 文件: ...", "data": null }
// 404 压缩包不存在
{ "code": 404, "message": "路径不存在: /backup/nope.tar.gz", "data": null }
```

## GET /api/v1/files/download

文件附件下载(`Content-Disposition: attachment`)。目录 → 400;不存在 → 404。成功响应为文件流,非 JSON envelope。

| 参数 | 位置 | 说明 |
|---|---|---|
| path | query | 文件绝对路径,必填 |

```
// 200 文件流
Content-Disposition: attachment; filename="a.txt"
// 400 是目录
{ "code": 400, "message": "不能下载目录: /home/alice/www", "data": null }
// 404 不存在
{ "code": 404, "message": "路径不存在: /home/alice/www/nope", "data": null }
```

## POST /api/v1/files/upload

multipart 上传。字段 `dir`(目标目录,绝对路径)+ `file`(单个);可选 `files[]`(多个)。同名覆盖,文件权限 `0644`,文件名取 basename(拒绝路径穿越文件名)。

| 字段 | 类型 | 说明 |
|---|---|---|
| dir | form 字段 | 目标目录绝对路径,必填 |
| file | file | 单文件,必填(或提供 files[]) |
| files[] | file | 多文件,可选 |

```
curl -X POST /api/v1/files/upload -H "Authorization: Bearer <jwt>" \
  -F "dir=/home/alice/www/site1" -F "file=@a.txt" -F "files[]=@b.txt" -F "files[]=@c.txt"
```

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 缺 dir / 缺文件 / 目标目录不存在 / 写禁区
{ "code": 400, "message": "缺少 dir 参数(目标目录,须绝对路径)", "data": null }
{ "code": 400, "message": "缺少上传文件(multipart 字段 file 或 files[])", "data": null }
```

## GET /api/v1/files/search

有界搜索:条目名包含 `q`(不区分大小写)即命中;收集满 `limit` 条或 5 秒超时即停,超时返回已收集的部分结果(不报错)。无权限目录跳过。

| 参数 | 位置 | 说明 |
|---|---|---|
| path | query | 搜索根目录绝对路径,必填 |
| q | query | 关键字,必填;空白返回空结果 |
| limit | query | 结果上限,默认 200,上限 1000;非法(非正整数)→ 400 |

```json
// 200
{
  "code": 0, "message": "success",
  "data": {
    "entries": [
      { "path": "/home/alice/www/needle-a.txt", "size": 12, "isDir": false },
      { "path": "/home/alice/www/sub/needle-b.txt", "size": 5, "isDir": false }
    ]
  }
}
// 400 非法 limit / path 非绝对
{ "code": 400, "message": "非法的 limit 参数: 0", "data": null }
// 404 根目录不存在
{ "code": 404, "message": "路径不存在: /no/such/root", "data": null }
```

## 补充说明(安全审查后)

- `copy` / `compress` 的**源路径**同样受写操作禁区(`/proc` `/sys` `/dev`)限制,从禁区读取源会返回 400。
- 解压(tar.gz/zip)会跳过符号链接等特殊条目,且目标路径被非常规文件占用时拒绝覆盖;顶层系统目录(`/`、`/etc`、`/usr` 等)整目录递归删除会被拒绝(子路径不受限)。
