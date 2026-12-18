package api_test

// 回收站 API 层集成测试(契约:docs/api/trash.md)。
// 覆盖:files.delete permanent 两态、文件/数据库条目列表归属隔离、恢复(占用 400/存储丢失 404/
// 出牢笼与只读共享 403)、彻底删与清空、三个删库端点入站与直删、配置读写与越界、审计行。
// MySQL/PG/SQLite CLI 经 PATH 前置假脚本构造(不起真实数据库;用完 t.Setenv 自动还原)。

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

// ---------- 测试辅助(包级符号 trash 前缀)----------

// trashFakeScript 往 bin 目录落一个可执行假脚本。
func trashFakeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// trashInstallFakeCLI 构造假 mysql/mysqldump/psql/pg_dump/sqlite3 脚本并前置 PATH。
// mysql 带状态文件:CREATE/DROP DATABASE 维护库清单,SHOW DATABASES LIKE 按清单应答,
// 由此可在 API 层构造「同名库已存在」;mysqldump 由 FAKE_MYSQLDUMP_FAIL=1 模拟失败。
// 状态文件路径经 FAKE_MYSQL_STATE 传递(dbRealExec 恒继承进程环境)。
func trashInstallFakeCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(bin, "mysql-dbs")
	trashFakeScript(t, bin, "mysqldump", `#!/bin/sh
if [ "$FAKE_MYSQLDUMP_FAIL" = "1" ]; then
  echo "dump: connection refused" >&2
  exit 1
fi
echo "-- fake mysqldump"
`)
	trashFakeScript(t, bin, "pg_dump", "#!/bin/sh\necho \"-- fake pg_dump\"\n")
	trashFakeScript(t, bin, "psql", `#!/bin/sh
for a in "$@"; do
  [ "$a" = "-c" ] && exit 0
done
cat > /dev/null
`)
	trashFakeScript(t, bin, "sqlite3", `#!/bin/sh
db=""
for a in "$@"; do
  case "$a" in -*) ;; *) [ -z "$db" ] && db="$a" ;; esac
done
[ -n "$db" ] && [ ! -e "$db" ] && : > "$db"
echo "1"
`)
	trashFakeScript(t, bin, "mysql", `#!/bin/sh
state="${FAKE_MYSQL_STATE:-}"
sql=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-e" ]; then sql="$a"; fi
  prev="$a"
done
if [ -z "$sql" ]; then cat > /dev/null; exit 0; fi
case "$sql" in
  "SHOW DATABASES LIKE "*)
    name=$(printf '%s\n' "$sql" | sed -n "s/^SHOW DATABASES LIKE '\([^']*\)'.*$/\1/p")
    if [ -n "$state" ] && [ -f "$state" ] && grep -Fxq -- "$name" "$state"; then
      printf '%s\n' "$name"
    fi
    ;;
  "CREATE DATABASE "*)
    name=$(printf '%s\n' "$sql" | grep -oE '[A-Za-z0-9_]+' | sed -n 3p)
    [ -n "$state" ] && printf '%s\n' "$name" >> "$state"
    ;;
  "DROP DATABASE "*)
    name=$(printf '%s\n' "$sql" | grep -oE '[A-Za-z0-9_]+' | sed -n 3p)
    if [ -n "$state" ] && [ -f "$state" ]; then
      grep -Fxv -- "$name" "$state" > "$state.tmp"; mv "$state.tmp" "$state"
    fi
    ;;
esac
exit 0
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_MYSQL_STATE", state)
	return state
}

// trashMakeServer 落一台 kind=local 的数据库服务器行(local 走宿主机客户端,可被假脚本接管)。
func trashMakeServer(t *testing.T, e *env, name, typ string) *model.DbServer {
	t.Helper()
	srv := &model.DbServer{Name: name, Type: typ, Kind: "local", Username: "root", Password: "pw"}
	if err := e.panel.DB.Create(srv).Error; err != nil {
		t.Fatal(err)
	}
	return srv
}

// trashMakeDbRow 落一条库归属行(含专属账号快照)。
func trashMakeDbRow(t *testing.T, e *env, srvID uint, name string, userID int, account, password string) {
	t.Helper()
	row := &model.DbDatabase{ServerID: srvID, Name: name, UserID: uint(userID), Username: account, Password: password}
	if err := e.panel.DB.Create(row).Error; err != nil {
		t.Fatal(err)
	}
}

// trashDoOK 发请求并断言 200(编排类调用,响应体在此消费)。
func trashDoOK(t *testing.T, e *env, method, path string, body any, token string) {
	t.Helper()
	expectEnvelope(t, e.do(t, method, path, body, token), 200)
}

// trashListFiles GET /trash/files → items 条目数组。
func trashListFiles(t *testing.T, e *env, token string) []map[string]any {
	t.Helper()
	resp := e.do(t, http.MethodGet, "/api/v1/trash/files", nil, token)
	out := expectEnvelope(t, resp, 200)
	obj, _ := out["data"].(map[string]any)
	raw, _ := obj["items"].([]any)
	items := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		items = append(items, r.(map[string]any))
	}
	return items
}

// trashListDbs GET /trash/databases → items 条目数组。
func trashListDbs(t *testing.T, e *env, token string) []map[string]any {
	t.Helper()
	resp := e.do(t, http.MethodGet, "/api/v1/trash/databases", nil, token)
	out := expectEnvelope(t, resp, 200)
	obj, _ := out["data"].(map[string]any)
	raw, _ := obj["items"].([]any)
	items := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		items = append(items, r.(map[string]any))
	}
	return items
}

// trashUserFile 用户视角路径建文件并写内容(POST /files/create + PUT /files/content)。
func trashUserFile(t *testing.T, e *env, token, viewPath, content string) {
	t.Helper()
	resp := e.do(t, http.MethodPost, "/api/v1/files/create", map[string]string{"path": viewPath}, token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPut, "/api/v1/files/content", map[string]string{"path": viewPath, "content": content}, token)
	expectEnvelope(t, resp, 200)
}

// trashFileItemCount / trashDbItemCount 面板库内条目行数。
func trashFileItemCount(t *testing.T, e *env) int64 {
	t.Helper()
	var n int64
	if err := e.panel.DB.Model(&model.FileTrashItem{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func trashDbItemCount(t *testing.T, e *env) int64 {
	t.Helper()
	var n int64
	if err := e.panel.DB.Model(&model.DbTrashItem{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// trashFileItemRow 按 id 取文件条目行。
func trashFileItemRow(t *testing.T, e *env, id int) model.FileTrashItem {
	t.Helper()
	var item model.FileTrashItem
	if err := e.panel.DB.First(&item, id).Error; err != nil {
		t.Fatal(err)
	}
	return item
}

// trashParseTime 解析 RFC3339(含纳秒)。
func trashParseTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("时间格式不符: %q (%v)", s, err)
	}
	return tm
}

// trashExpiryDiff 断言 expiresAt-deletedAt ≈ want(秒级容差)。
func trashExpiryDiff(t *testing.T, entry map[string]any, want time.Duration) {
	t.Helper()
	d := trashParseTime(t, entry["deletedAt"].(string))
	x := trashParseTime(t, entry["expiresAt"].(string))
	diff := x.Sub(d)
	if diff < want-time.Second || diff > want+time.Second {
		t.Fatalf("保留期不符: %v (want %v)", diff, want)
	}
}

// ---------- 文件回收站 ----------

// TestTrashFilesAdminDelete admin 删除:缺省入站(磁盘消失+条目快照+30 天过期),permanent 直删,
// 不存在路径跳过。
func TestTrashFilesAdminDelete(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	soft := filepath.Join(base, "a.txt")
	hard := filepath.Join(base, "b.txt")
	for _, p := range []string{soft, hard} {
		if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 缺省入站
	resp := e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{soft}}, e.token)
	expectEnvelope(t, resp, 200)
	if _, err := os.Stat(soft); !os.IsNotExist(err) {
		t.Fatal("入站后磁盘文件应消失")
	}
	entries := trashListFiles(t, e, e.token)
	if len(entries) != 1 {
		t.Fatalf("应 1 条,实际 %d", len(entries))
	}
	en := entries[0]
	for _, key := range []string{"id", "name", "origPathView", "isDir", "size", "ownerId", "ownerUsername", "deletedAt", "expiresAt"} {
		if _, ok := en[key]; !ok {
			t.Fatalf("条目缺少字段 %s: %v", key, en)
		}
	}
	if en["name"] != "a.txt" || en["isDir"] != false || en["size"] != float64(5) ||
		en["origPathView"] != soft || en["ownerUsername"] != "admin" {
		t.Fatalf("条目快照不符: %v", en)
	}
	trashExpiryDiff(t, en, 30*24*time.Hour)

	// permanent 直删:不入回收站
	resp = e.do(t, http.MethodPost, "/api/v1/files/delete",
		map[string]any{"paths": []string{hard}, "permanent": true}, e.token)
	expectEnvelope(t, resp, 200)
	if _, err := os.Stat(hard); !os.IsNotExist(err) {
		t.Fatal("permanent 删除后磁盘文件应消失")
	}
	if got := len(trashListFiles(t, e, e.token)); got != 1 {
		t.Fatalf("permanent 删除不应新增条目,实际 %d", got)
	}

	// 不存在路径:跳过不报错、不产生条目
	resp = e.do(t, http.MethodPost, "/api/v1/files/delete",
		map[string]any{"paths": []string{filepath.Join(base, "gone.txt")}}, e.token)
	expectEnvelope(t, resp, 200)
	if got := trashFileItemCount(t, e); got != 1 {
		t.Fatalf("不存在路径应跳过,条目应仍为 1,实际 %d", got)
	}
}

// TestTrashFilesUserVisibilityAndRestore 普通用户:视角路径入站、归属可见性、恢复 200 附视角路径。
func TestTrashFilesUserVisibilityAndRestore(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")

	trashUserFile(t, e, aliceToken, "/a.txt", "body")

	resp := e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{"/a.txt"}}, aliceToken)
	expectEnvelope(t, resp, 200)
	// 磁盘:用户牢笼 <DataDir>/wwwroot/alice 下文件应消失
	abs := filepath.Join(e.panel.Cfg.DataDir, "wwwroot", "alice", "a.txt")
	if _, err := os.Stat(abs); !os.IsNotExist(err) {
		t.Fatal("入站后用户目录下文件应消失")
	}

	// 可见性:alice 1 条 / bob 0 条 / admin 1 条(条目 origPathView 为用户视角路径)
	aliceEntries := trashListFiles(t, e, aliceToken)
	if len(aliceEntries) != 1 || aliceEntries[0]["origPathView"] != "/a.txt" ||
		aliceEntries[0]["ownerUsername"] != "alice" {
		t.Fatalf("alice 条目不符: %+v", aliceEntries)
	}
	if got := len(trashListFiles(t, e, bobToken)); got != 0 {
		t.Fatalf("bob 应看不到 alice 的条目,实际 %d", got)
	}
	if got := len(trashListFiles(t, e, e.token)); got != 1 {
		t.Fatalf("admin 应全量可见,实际 %d", got)
	}
	id := int(aliceEntries[0]["id"].(float64))

	// 未认证 401
	resp = e.do(t, http.MethodGet, "/api/v1/trash/files", nil, "")
	expectEnvelope(t, resp, 401)

	// 非本人恢复 404
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, bobToken)
	out := expectEnvelope(t, resp, 404)
	if out["message"] != "回收站条目不存在" {
		t.Fatalf("非本人恢复文案不符: %v", out["message"])
	}

	// 非法 id 400 / 不存在 id 404
	resp = e.do(t, http.MethodPost, "/api/v1/trash/files/abc/restore", nil, aliceToken)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/trash/files/99999/restore", nil, aliceToken)
	expectEnvelope(t, resp, 404)

	// 本人恢复:200 {ok,path},文件回原位,条目清理
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, aliceToken)
	out = expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["ok"] != true || data["path"] != "/home/alice/a.txt" {
		t.Fatalf("恢复响应不符: %v", data)
	}
	if body, err := os.ReadFile(abs); err != nil || string(body) != "body" {
		t.Fatalf("恢复后内容不符: %q (%v)", body, err)
	}
	if got := trashFileItemCount(t, e); got != 0 {
		t.Fatalf("恢复后条目应清理,实际 %d", got)
	}
}

// TestTrashFilesRestoreOccupied 原路径被占 → 400 固定文案(用户视角路径)。
func TestTrashFilesRestoreOccupied(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	trashUserFile(t, e, aliceToken, "/a.txt", "v1")
	resp := e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{"/a.txt"}}, aliceToken)
	expectEnvelope(t, resp, 200)
	entries := trashListFiles(t, e, aliceToken)
	id := int(entries[0]["id"].(float64))

	// 重建同名文件占用原路径
	trashUserFile(t, e, aliceToken, "/a.txt", "occupied")
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, aliceToken)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "原路径已被占用: /a.txt" {
		t.Fatalf("占用文案不符: %v", out["message"])
	}
	// 条目保留,可随后正常恢复(先移走占用文件)
	abs := filepath.Join(e.panel.Cfg.DataDir, "wwwroot", "alice", "a.txt")
	if err := os.Remove(abs); err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, aliceToken)
	expectEnvelope(t, resp, 200)
	if body, err := os.ReadFile(abs); err != nil || string(body) != "v1" {
		t.Fatalf("恢复内容不符: %q (%v)", body, err)
	}
}

// TestTrashFilesRestoreStoreMissing 存储丢失 → 404 固定文案并自动清理该条目。
func TestTrashFilesRestoreStoreMissing(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	trashUserFile(t, e, aliceToken, "/a.txt", "x")
	resp := e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{"/a.txt"}}, aliceToken)
	expectEnvelope(t, resp, 200)
	entries := trashListFiles(t, e, aliceToken)
	id := int(entries[0]["id"].(float64))
	if err := os.RemoveAll(trashFileItemRow(t, e, id).StorePath); err != nil {
		t.Fatal(err)
	}

	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, aliceToken)
	out := expectEnvelope(t, resp, 404)
	if out["message"] != "回收站文件已丢失" {
		t.Fatalf("存储丢失文案不符: %v", out["message"])
	}
	if got := trashFileItemCount(t, e); got != 0 {
		t.Fatalf("存储丢失应自动清行,实际 %d", got)
	}
}

// TestTrashFilesRestoreJail 普通用户恢复的牢笼校验:只读共享 403 固定文案;
// 视角路径出牢笼 403;恢复成功路径回译为挂载前缀。
func TestTrashFilesRestoreJail(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, bobID := createUserViaAPI(t, e, "bob")

	siteID, root := shareCreateStaticSite(t, e, aliceToken, "ttrash.example.com")
	key := strconv.Itoa(siteID)
	mount := "/home/bob/@shared/alice/" + root[strings.LastIndex(root, "/")+1:]

	// 先给 manage(bob 可写挂载),bob 删除挂载内文件入站
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": key,
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view", "manage"},
	})
	victim := mount + "/index.html"
	resp := e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{victim}}, bobToken)
	expectEnvelope(t, resp, 200)
	entries := trashListFiles(t, e, bobToken)
	if len(entries) != 1 || entries[0]["origPathView"] != victim {
		t.Fatalf("挂载内删除应入站且固化视角路径: %+v", entries)
	}
	id := int(entries[0]["id"].(float64))

	// 降级为只读 view → bob 恢复 403 固定文案,条目保留
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": key,
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view"},
	})
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, bobToken)
	out := expectEnvelope(t, resp, 403)
	if out["message"] != "该目录为只读共享" {
		t.Fatalf("只读共享恢复文案不符: %v", out["message"])
	}
	if got := trashFileItemCount(t, e); got != 1 {
		t.Fatalf("403 后条目应保留,实际 %d", got)
	}

	// 出牢笼的视角路径 → 403 路径超出可用范围(直落一条 bob 名下条目构造该场景)
	handcraft := &model.FileTrashItem{
		Name: "escape.txt", OrigPath: "/nonexistent", OrigPathView: "/../../escape.txt",
		StorePath: t.TempDir(), UserID: uint(bobID), OwnerUsername: "bob",
		DeletedAt: time.Now(), ExpiresAt: time.Now().AddDate(0, 0, 30),
	}
	if err := e.panel.DB.Create(handcraft).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", handcraft.ID), nil, bobToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "路径超出可用范围" {
		t.Fatalf("出牢笼文案不符: %v", out["message"])
	}

	// 升回 manage → 恢复成功,path 回译为挂载前缀
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": key,
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view", "manage"},
	})
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	if data := out["data"].(map[string]any); data["path"] != victim {
		t.Fatalf("恢复 path 应为挂载视角路径: %v", data)
	}
}

// TestTrashFilesPurgeAndClear 彻底删单条(存储+行,他人 404)与清空可见范围(admin 全量)。
func TestTrashFilesPurgeAndClear(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")
	for _, u := range []struct{ token, name string }{{aliceToken, "alice"}, {bobToken, "bob"}} {
		trashUserFile(t, e, u.token, "/"+u.name+".txt", "x")
		resp := e.do(t, http.MethodPost, "/api/v1/files/delete",
			map[string]any{"paths": []string{"/" + u.name + ".txt"}}, u.token)
		expectEnvelope(t, resp, 200)
	}

	aliceEntries := trashListFiles(t, e, aliceToken)
	bobEntries := trashListFiles(t, e, bobToken)
	if len(aliceEntries) != 1 || len(bobEntries) != 1 {
		t.Fatalf("各应 1 条: alice=%d bob=%d", len(aliceEntries), len(bobEntries))
	}
	aliceID := int(aliceEntries[0]["id"].(float64))
	bobID := int(bobEntries[0]["id"].(float64))

	// 他人彻底删 404
	resp := e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/trash/files/%d", aliceID), nil, bobToken)
	expectEnvelope(t, resp, 404)

	// 本人彻底删:存储目录与行一并清理
	store := trashFileItemRow(t, e, aliceID).StorePath
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/trash/files/%d", aliceID), nil, aliceToken)
	out := expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatalf("purge 响应不符: %v", out["data"])
	}
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatal("purge 应删除存储目录")
	}

	// alice 清空(空范围)仍 200;bob 清空只清自己的
	resp = e.do(t, http.MethodDelete, "/api/v1/trash/files", nil, aliceToken)
	expectEnvelope(t, resp, 200)
	if got := trashFileItemCount(t, e); got != 1 {
		t.Fatalf("alice 清空后应剩 bob 1 条,实际 %d", got)
	}
	bobStore := trashFileItemRow(t, e, bobID).StorePath
	resp = e.do(t, http.MethodDelete, "/api/v1/trash/files", nil, bobToken)
	expectEnvelope(t, resp, 200)
	if _, err := os.Stat(bobStore); !os.IsNotExist(err) {
		t.Fatal("清空应删除存储目录")
	}
	if got := trashFileItemCount(t, e); got != 0 {
		t.Fatalf("bob 清空后应无残留,实际 %d", got)
	}

	// admin 清空全量:alice/bob 各留一条,admin 一把清光
	for _, u := range []struct{ token, name string }{{aliceToken, "a2"}, {bobToken, "b2"}} {
		trashUserFile(t, e, u.token, "/"+u.name+".txt", "x")
		resp := e.do(t, http.MethodPost, "/api/v1/files/delete",
			map[string]any{"paths": []string{"/" + u.name + ".txt"}}, u.token)
		expectEnvelope(t, resp, 200)
	}
	resp = e.do(t, http.MethodDelete, "/api/v1/trash/files", nil, e.token)
	expectEnvelope(t, resp, 200)
	if got := trashFileItemCount(t, e); got != 0 {
		t.Fatalf("admin 清空后应无残留,实际 %d", got)
	}
}

// ---------- 保留期配置 ----------

// TestTrashConfig GET 默认 30;PUT 权限/边界/类型校验;改值只影响之后入站的条目。
func TestTrashConfig(t *testing.T) {
	e := newEnv(t)
	userToken, _ := createUserViaAPI(t, e, "carl")

	// 登录即可读;匿名 401
	resp := e.do(t, http.MethodGet, "/api/v1/trash/config", nil, userToken)
	out := expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["retainDays"]; got != float64(30) {
		t.Fatalf("缺省 retainDays 应 30: %v", got)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/trash/config", nil, "")
	expectEnvelope(t, resp, 401)

	// 非 admin 403
	resp = e.do(t, http.MethodPut, "/api/v1/trash/config", map[string]any{"retainDays": 15}, userToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "需要管理员权限" {
		t.Fatalf("非 admin 写配置文案不符: %v", out["message"])
	}

	// 越界/类型错误/缺字段 → 400(0 触发 binding required,同样 400)
	for _, bad := range []map[string]any{
		{"retainDays": 0}, {"retainDays": -1}, {"retainDays": 366}, {"retainDays": 1000},
		{"retainDays": "abc"}, {},
	} {
		resp = e.do(t, http.MethodPut, "/api/v1/trash/config", bad, e.token)
		expectEnvelope(t, resp, 400)
	}

	// 边界 1/365 合法
	for _, ok := range []int{1, 365} {
		resp = e.do(t, http.MethodPut, "/api/v1/trash/config", map[string]any{"retainDays": ok}, e.token)
		expectEnvelope(t, resp, 200)
	}

	// 改 15:生效,且只影响之后入站的条目
	resp = e.do(t, http.MethodPut, "/api/v1/trash/config", map[string]any{"retainDays": 15}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/trash/config", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["retainDays"]; got != float64(15) {
		t.Fatalf("改后 retainDays 应 15: %v", got)
	}

	before := filepath.Join(t.TempDir(), "before.txt")
	after := filepath.Join(t.TempDir(), "after.txt")
	for _, p := range []string{before, after} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	resp = e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{before}}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPut, "/api/v1/trash/config", map[string]any{"retainDays": 30}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{after}}, e.token)
	expectEnvelope(t, resp, 200)

	entries := trashListFiles(t, e, e.token)
	if len(entries) != 2 {
		t.Fatalf("应 2 条,实际 %d", len(entries))
	}
	byName := map[string]map[string]any{}
	for _, en := range entries {
		byName[en["name"].(string)] = en
	}
	trashExpiryDiff(t, byName["before.txt"], 15*24*time.Hour)
	trashExpiryDiff(t, byName["after.txt"], 30*24*time.Hour)
}

// ---------- MySQL 回收入口与生命周期 ----------

// TestTrashDbMysqlLifecycle DELETE /db/servers/:id/databases/:name 缺省入站(dump 落盘、归属行删、
// dbType=mysql)→ 恢复 200 {ok,name}(归属行按快照重建)。
func TestTrashDbMysqlLifecycle(t *testing.T) {
	state := trashInstallFakeCLI(t)
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")
	srv := trashMakeServer(t, e, "srv-mysql", "mysql")
	trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")
	if err := os.WriteFile(state, []byte("alice_shop\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	path := fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_shop", srv.ID)
	resp := e.do(t, http.MethodDelete, path, nil, aliceToken)
	expectEnvelope(t, resp, 200)

	// 归属行已删;条目 dbType/服务器名/归属快照正确
	var rows int64
	e.panel.DB.Model(&model.DbDatabase{}).Where("server_id = ? AND name = ?", srv.ID, "alice_shop").Count(&rows)
	if rows != 0 {
		t.Fatal("入站后归属行应删除")
	}
	entries := trashListDbs(t, e, aliceToken)
	if len(entries) != 1 {
		t.Fatalf("alice 应见 1 条,实际 %d", len(entries))
	}
	en := entries[0]
	for _, key := range []string{"id", "serverId", "serverName", "dbType", "name", "size", "ownerId", "ownerUsername", "deletedAt", "expiresAt"} {
		if _, ok := en[key]; !ok {
			t.Fatalf("库条目缺少字段 %s: %v", key, en)
		}
	}
	if en["dbType"] != "mysql" || en["name"] != "alice_shop" || en["serverName"] != "srv-mysql" ||
		en["serverId"] != float64(srv.ID) || en["ownerUsername"] != "alice" || en["size"] != float64(len("-- fake mysqldump\n")) {
		t.Fatalf("mysql 条目不符: %v", en)
	}
	// dump 存储在 <DataDir>/trash/db 下
	var item model.DbTrashItem
	if err := e.panel.DB.First(&item, int(en["id"].(float64))).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(item.StorePath, filepath.Join(e.panel.Cfg.DataDir, "trash", "db")) {
		t.Fatalf("存储应位于 DataDir/trash/db: %s", item.StorePath)
	}
	if _, err := os.Stat(filepath.Join(item.StorePath, "dump.sql")); err != nil {
		t.Fatalf("dump.sql 应落盘: %v", err)
	}

	// 恢复:200 {ok,name},归属行按快照重建,条目与存储清理
	id := int(en["id"].(float64))
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", id), nil, aliceToken)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["ok"] != true || data["name"] != "alice_shop" {
		t.Fatalf("恢复响应不符: %v", data)
	}
	var restored model.DbDatabase
	if err := e.panel.DB.Where("server_id = ? AND name = ?", srv.ID, "alice_shop").First(&restored).Error; err != nil {
		t.Fatalf("归属行应重建: %v", err)
	}
	if restored.UserID != uint(aliceID) || restored.Username != "alice_shop" || restored.Password != "Pw123456" {
		t.Fatalf("归属行快照不符: %+v", restored)
	}
	if got := trashDbItemCount(t, e); got != 0 {
		t.Fatalf("恢复后条目应清理,实际 %d", got)
	}
	if _, err := os.Stat(item.StorePath); !os.IsNotExist(err) {
		t.Fatal("恢复后存储目录应清理")
	}
}

// TestTrashDbMysqlPermanent ?permanent=1 直删:归属行删、无回收站条目。
func TestTrashDbMysqlPermanent(t *testing.T) {
	trashInstallFakeCLI(t)
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")
	srv := trashMakeServer(t, e, "srv-mysql2", "mysql")
	trashMakeDbRow(t, e, srv.ID, "alice_blog", aliceID, "alice_blog", "Pw123456")

	path := fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_blog?permanent=1", srv.ID)
	resp := e.do(t, http.MethodDelete, path, nil, aliceToken)
	expectEnvelope(t, resp, 200)
	var rows, items int64
	e.panel.DB.Model(&model.DbDatabase{}).Count(&rows)
	e.panel.DB.Model(&model.DbTrashItem{}).Count(&items)
	if rows != 0 || items != 0 {
		t.Fatalf("permanent 应直删不入站: rows=%d items=%d", rows, items)
	}
}

// TestTrashDbMysqlDropFails dump 失败 → 400 含 stderr,库与归属行不动,无条目无存储。
func TestTrashDbMysqlDropFails(t *testing.T) {
	trashInstallFakeCLI(t)
	t.Setenv("FAKE_MYSQLDUMP_FAIL", "1")
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")
	srv := trashMakeServer(t, e, "srv-mysql3", "mysql")
	trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")

	path := fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_shop", srv.ID)
	resp := e.do(t, http.MethodDelete, path, nil, aliceToken)
	out := expectEnvelope(t, resp, 400)
	if !strings.Contains(out["message"].(string), "dump: connection refused") {
		t.Fatalf("dump 失败应 400 含 stderr: %v", out["message"])
	}
	var rows, items int64
	e.panel.DB.Model(&model.DbDatabase{}).Count(&rows)
	e.panel.DB.Model(&model.DbTrashItem{}).Count(&items)
	if rows != 1 || items != 0 {
		t.Fatalf("dump 失败库不动: rows=%d items=%d", rows, items)
	}
	if got := len(trashListDbs(t, e, aliceToken)); got != 0 {
		t.Fatalf("不应产生回收站条目,实际 %d", got)
	}
}

// TestTrashDbMysqlRestoreGuards 恢复前置:服务器已删 400 固定文案;同名库已存在 400。
func TestTrashDbMysqlRestoreGuards(t *testing.T) {
	t.Run("服务器已被删除", func(t *testing.T) {
		state := trashInstallFakeCLI(t)
		e := newEnv(t)
		aliceToken, aliceID := createUserViaAPI(t, e, "alice")
		srv := trashMakeServer(t, e, "srv-mysql4", "mysql")
		trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")
		os.WriteFile(state, []byte("alice_shop\n"), 0o644)

		resp := e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_shop", srv.ID), nil, aliceToken)
		expectEnvelope(t, resp, 200)
		if err := e.panel.DB.Delete(&model.DbServer{}, srv.ID).Error; err != nil {
			t.Fatal(err)
		}
		entries := trashListDbs(t, e, aliceToken)
		resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", int(entries[0]["id"].(float64))), nil, aliceToken)
		out := expectEnvelope(t, resp, 400)
		if out["message"] != "服务器已被删除,无法恢复" {
			t.Fatalf("服务器缺失文案不符: %v", out["message"])
		}
	})
	t.Run("同名库已存在", func(t *testing.T) {
		state := trashInstallFakeCLI(t)
		e := newEnv(t)
		aliceToken, aliceID := createUserViaAPI(t, e, "alice")
		srv := trashMakeServer(t, e, "srv-mysql5", "mysql")
		trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")
		os.WriteFile(state, []byte("alice_shop\n"), 0o644)

		resp := e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_shop", srv.ID), nil, aliceToken)
		expectEnvelope(t, resp, 200)
		// DROP DATABASE 已把名字从假状态移除;手工塞回,模拟真实端同名库仍存在
		f, err := os.OpenFile(state, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("alice_shop\n")
		f.Close()

		entries := trashListDbs(t, e, aliceToken)
		resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", int(entries[0]["id"].(float64))), nil, aliceToken)
		out := expectEnvelope(t, resp, 400)
		if !strings.Contains(out["message"].(string), "同名数据库已存在") {
			t.Fatalf("重名恢复应 400,实际: %v", out["message"])
		}
	})
}

// ---------- PostgreSQL ----------

// TestTrashDbPgLifecycle PG 删库缺省入站(dbType=postgres)→ 恢复 → permanent=1 直删。
func TestTrashDbPgLifecycle(t *testing.T) {
	trashInstallFakeCLI(t)
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")
	srv := trashMakeServer(t, e, "srv-pg", "postgres")
	trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")

	// 缺省入站
	path := fmt.Sprintf("/api/v1/db/pg/servers/%d/databases/alice_shop", srv.ID)
	resp := e.do(t, http.MethodDelete, path, nil, aliceToken)
	expectEnvelope(t, resp, 200)
	entries := trashListDbs(t, e, aliceToken)
	if len(entries) != 1 || entries[0]["dbType"] != "postgres" || entries[0]["name"] != "alice_shop" ||
		entries[0]["serverName"] != "srv-pg" {
		t.Fatalf("PG 条目不符: %+v", entries)
	}

	// 恢复:重建归属行,条目清理
	id := int(entries[0]["id"].(float64))
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", id), nil, aliceToken)
	out := expectEnvelope(t, resp, 200)
	if data := out["data"].(map[string]any); data["ok"] != true || data["name"] != "alice_shop" {
		t.Fatalf("PG 恢复响应不符: %v", data)
	}
	var restored model.DbDatabase
	if err := e.panel.DB.Where("server_id = ? AND name = ?", srv.ID, "alice_shop").First(&restored).Error; err != nil {
		t.Fatalf("PG 归属行应重建: %v", err)
	}
	if restored.UserID != uint(aliceID) || restored.Username != "alice_shop" {
		t.Fatalf("PG 归属行不符: %+v", restored)
	}
	if got := trashDbItemCount(t, e); got != 0 {
		t.Fatalf("PG 恢复后条目应清理,实际 %d", got)
	}

	// 恢复后归属行已重建:permanent=1 直删(归属行删除,不产生条目)
	resp = e.do(t, http.MethodDelete, path+"?permanent=1", nil, aliceToken)
	expectEnvelope(t, resp, 200)
	var rows int64
	e.panel.DB.Model(&model.DbDatabase{}).Count(&rows)
	if rows != 0 {
		t.Fatalf("PG permanent 应删除归属行,实际 %d", rows)
	}
	if got := trashDbItemCount(t, e); got != 0 {
		t.Fatalf("PG permanent 应直删,实际条目 %d", got)
	}
}

// ---------- SQLite ----------

// TestTrashDbSqliteLifecycle 文件库删默认入站(dbType=sqlite, serverId=0)→ 恢复(磁盘移回+行重建)
// → 重名 400;permanent=1 直删。
func TestTrashDbSqliteLifecycle(t *testing.T) {
	trashInstallFakeCLI(t)
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")

	// 建文件库(假 sqlite3 落盘空库文件)
	resp := e.do(t, http.MethodPost, "/api/v1/db/sqlite/files", map[string]string{"name": "blog"}, aliceToken)
	expectEnvelope(t, resp, 200)
	dbPath := filepath.Join(e.panel.Cfg.DataDir, "sqlite", "blog.db")
	if err := os.WriteFile(dbPath, []byte("sqlite-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 缺省入站:磁盘文件移走、记录删除、条目快照
	var rec model.DbSqlite
	e.panel.DB.Where("name = ?", "blog").First(&rec)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/sqlite/files/%d", rec.ID), nil, aliceToken)
	expectEnvelope(t, resp, 200)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatal("入站后库文件应移走")
	}
	entries := trashListDbs(t, e, aliceToken)
	if len(entries) != 1 {
		t.Fatalf("应 1 条,实际 %d", len(entries))
	}
	en := entries[0]
	if en["dbType"] != "sqlite" || en["name"] != "blog" || en["serverId"] != float64(0) || en["serverName"] != "" ||
		en["size"] != float64(len("sqlite-bytes")) || en["ownerUsername"] != "alice" {
		t.Fatalf("sqlite 条目不符: %v", en)
	}

	// 恢复:文件移回 + DbSqlite 行重建
	id := int(en["id"].(float64))
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", id), nil, aliceToken)
	out := expectEnvelope(t, resp, 200)
	if data := out["data"].(map[string]any); data["ok"] != true || data["name"] != "blog" {
		t.Fatalf("sqlite 恢复响应不符: %v", data)
	}
	if body, err := os.ReadFile(dbPath); err != nil || string(body) != "sqlite-bytes" {
		t.Fatalf("恢复后库文件内容不符: %q (%v)", body, err)
	}
	var restored model.DbSqlite
	if err := e.panel.DB.Where("name = ?", "blog").First(&restored).Error; err != nil {
		t.Fatalf("DbSqlite 行应重建: %v", err)
	}

	// 再删后重名恢复 → 400(面板行已占名)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/sqlite/files/%d", restored.ID), nil, aliceToken)
	expectEnvelope(t, resp, 200)
	// 手工补一条同名 DbSqlite 行占名(恢复出的行已在删除时移除)
	occupier := &model.DbSqlite{Name: "blog", UserID: uint(aliceID)}
	if err := e.panel.DB.Create(occupier).Error; err != nil {
		t.Fatal(err)
	}
	entries = trashListDbs(t, e, aliceToken)
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", int(entries[0]["id"].(float64))), nil, aliceToken)
	out = expectEnvelope(t, resp, 400)
	if !strings.Contains(out["message"].(string), "同名文件库已存在") {
		t.Fatalf("重名恢复应 400,实际: %v", out["message"])
	}

	// 清场后 permanent=1 直删:行删、磁盘删、无新条目(重名场景遗留的 1 条保持不动)
	e.panel.DB.Delete(occupier)
	os.WriteFile(dbPath, []byte("x"), 0o644)
	fresh := &model.DbSqlite{Name: "blog", UserID: uint(aliceID)}
	e.panel.DB.Create(fresh)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/sqlite/files/%d?permanent=1", fresh.ID), nil, aliceToken)
	expectEnvelope(t, resp, 200)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatal("permanent 直删应移除磁盘文件")
	}
	var files int64
	e.panel.DB.Model(&model.DbSqlite{}).Count(&files)
	if files != 0 {
		t.Fatalf("permanent 直删后 DbSqlite 行应清空,实际 %d", files)
	}
	if got := trashDbItemCount(t, e); got != 1 {
		t.Fatalf("permanent 不应新增条目(仅重名遗留 1 条),实际 %d", got)
	}
	// 遗留条目 purge 清掉,保持断言闭环
	entries = trashListDbs(t, e, aliceToken)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/trash/databases/%d", int(entries[0]["id"].(float64))), nil, aliceToken)
	expectEnvelope(t, resp, 200)
	if got := trashDbItemCount(t, e); got != 0 {
		t.Fatalf("purge 后应无条目,实际 %d", got)
	}
}

// ---------- 库条目归属 / 清空 ----------

// TestTrashDbOwnershipAndClear 他人条目 restore/purge 404、列表隔离、清空可见范围、存储清理。
func TestTrashDbOwnershipAndClear(t *testing.T) {
	state := trashInstallFakeCLI(t)
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")
	srv := trashMakeServer(t, e, "srv-own", "mysql")
	trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")
	trashMakeDbRow(t, e, srv.ID, "bob_data", 0, "", "")
	os.WriteFile(state, []byte("alice_shop\nbob_data\n"), 0o644)

	// alice / bob(admin 代删无归属行的 bob_data 亦可,此处用 bob 自己的归属行)
	resp := e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_shop", srv.ID), nil, aliceToken)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/db/servers/%d/databases/bob_data", srv.ID), nil, e.token)
	expectEnvelope(t, resp, 200)

	// 列表隔离:alice 只见自己;admin 全量
	aliceEntries := trashListDbs(t, e, aliceToken)
	if len(aliceEntries) != 1 || aliceEntries[0]["name"] != "alice_shop" {
		t.Fatalf("alice 条目不符: %+v", aliceEntries)
	}
	if got := len(trashListDbs(t, e, bobToken)); got != 0 {
		t.Fatalf("bob 应看不到 alice 条目,实际 %d", got)
	}
	if got := len(trashListDbs(t, e, e.token)); got != 2 {
		t.Fatalf("admin 应见 2 条,实际 %d", got)
	}
	aliceIDEntry := int(aliceEntries[0]["id"].(float64))

	// 他人 restore / purge → 404
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", aliceIDEntry), nil, bobToken)
	out := expectEnvelope(t, resp, 404)
	if out["message"] != "回收站条目不存在" {
		t.Fatalf("他人恢复文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/trash/databases/%d", aliceIDEntry), nil, bobToken)
	expectEnvelope(t, resp, 404)

	// admin 彻底删 alice 条目:存储+行清理
	var item model.DbTrashItem
	e.panel.DB.First(&item, aliceIDEntry)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/trash/databases/%d", aliceIDEntry), nil, e.token)
	expectEnvelope(t, resp, 200)
	if _, err := os.Stat(item.StorePath); !os.IsNotExist(err) {
		t.Fatal("purge 应删除存储目录")
	}

	// bob 无可见条目时清空仍 200;admin 清空收尾
	resp = e.do(t, http.MethodDelete, "/api/v1/trash/databases", nil, bobToken)
	expectEnvelope(t, resp, 200)
	if got := trashDbItemCount(t, e); got != 1 {
		t.Fatalf("bob 清空不应影响他人条目,实际剩 %d", got)
	}
	resp = e.do(t, http.MethodDelete, "/api/v1/trash/databases", nil, e.token)
	expectEnvelope(t, resp, 200)
	if got := trashDbItemCount(t, e); got != 0 {
		t.Fatalf("admin 清空后应无条目,实际 %d", got)
	}
}

// ---------- 审计 ----------

// TestTrashAuditLogs 入站/恢复/彻底删/清空/配置更新各有对应 AuditLog action。
func TestTrashAuditLogs(t *testing.T) {
	trashInstallFakeCLI(t)
	e := newEnv(t)
	aliceToken, aliceID := createUserViaAPI(t, e, "alice")

	// 文件:入站 → 恢复 → 再入站 → purge → 再入站 → 清空
	trashUserFile(t, e, aliceToken, "/a.txt", "x")
	trashDoOK(t, e, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{"/a.txt"}}, aliceToken)
	entries := trashListFiles(t, e, aliceToken)
	id := int(entries[0]["id"].(float64))
	trashDoOK(t, e, http.MethodPost, fmt.Sprintf("/api/v1/trash/files/%d/restore", id), nil, aliceToken)
	trashDoOK(t, e, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{"/a.txt"}}, aliceToken)
	entries = trashListFiles(t, e, aliceToken)
	id = int(entries[0]["id"].(float64))
	trashDoOK(t, e, http.MethodDelete, fmt.Sprintf("/api/v1/trash/files/%d", id), nil, aliceToken)
	trashUserFile(t, e, aliceToken, "/a.txt", "x") // purge 后文件已随存储删除,重建后再入站供清空
	trashDoOK(t, e, http.MethodPost, "/api/v1/files/delete", map[string]any{"paths": []string{"/a.txt"}}, aliceToken)
	trashDoOK(t, e, http.MethodDelete, "/api/v1/trash/files", nil, aliceToken)

	// 库:mysql 入站 + 恢复
	srv := trashMakeServer(t, e, "srv-audit", "mysql")
	trashMakeDbRow(t, e, srv.ID, "alice_shop", aliceID, "alice_shop", "Pw123456")
	os.WriteFile(os.Getenv("FAKE_MYSQL_STATE"), []byte("alice_shop\n"), 0o644)
	trashDoOK(t, e, http.MethodDelete, fmt.Sprintf("/api/v1/db/servers/%d/databases/alice_shop", srv.ID), nil, aliceToken)
	dbEntries := trashListDbs(t, e, aliceToken)
	trashDoOK(t, e, http.MethodPost, fmt.Sprintf("/api/v1/trash/databases/%d/restore", int(dbEntries[0]["id"].(float64))), nil, aliceToken)

	// 配置更新
	trashDoOK(t, e, http.MethodPut, "/api/v1/trash/config", map[string]any{"retainDays": 20}, e.token)

	// admin 日志检索:逐 action 断言存在且 targetName/detail 符合
	for _, want := range []struct {
		action     string
		targetName string
		detail     string
	}{
		{"trash.file.restore", "/a.txt", ""},
		{"trash.file.purge", "/a.txt", ""},
		{"trash.file.clear", "", "1 条"},
		{"trash.db.restore", "alice_shop", ""},
		{"trash.config.update", "", "20"},
	} {
		resp := e.do(t, http.MethodGet, "/api/v1/logs?action="+want.action+"&pageSize=50", nil, e.token)
		out := expectEnvelope(t, resp, 200)
		items := out["data"].(map[string]any)["items"].([]any)
		found := false
		for _, raw := range items {
			log := raw.(map[string]any)
			if log["targetName"] == want.targetName && (want.detail == "" || log["detail"] == want.detail) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("应存在审计 %s(targetName=%q detail=%q): %v", want.action, want.targetName, want.detail, items)
		}
	}

	// 普通用户日志只见自己:alice 也有 file.restore 记录
	resp := e.do(t, http.MethodGet, "/api/v1/logs?action=trash.file.restore", nil, aliceToken)
	out := expectEnvelope(t, resp, 200)
	if total := out["data"].(map[string]any)["total"]; total.(float64) < 1 {
		t.Fatalf("alice 应看到自己的 trash.file.restore: %v", total)
	}
}
