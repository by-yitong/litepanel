// 回收站:文件管理器删除与数据库删除默认入站(可恢复/彻底删除/清空),保留期可配置。
// 存储:<DataDir>/trash/files/<key>/(保 basename 原名)与 <DataDir>/trash/db/<key>/(dump.sql
// 或 <name>.db[|-wal|-shm]);入站流程统一先落盘成功再写 DB 行,expiresAt 入站时按当时配置固化。
// 契约见 docs/api/trash.md;同包并行开发:本文件包级符号一律 trash 前缀。
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

const (
	// trashSettingKey / trashDefaultRetainDays / trashMaxRetainDays 保留期配置:settings 键、缺省与上限。
	trashSettingKey        = "trash.retain_days"
	trashDefaultRetainDays = 30
	trashMaxRetainDays     = 365
	// trashCleanupInterval 过期清理循环周期。
	trashCleanupInterval = 24 * time.Hour
	// trashDumpTimeout dump 落盘命令超时(整库导出可能远超单条 SQL 的 30s)。
	trashDumpTimeout = 10 * time.Minute
	// trashKeyRandBytes 存储目录 key 的随机后缀字节数(纳秒时间戳 + hex 后缀)。
	trashKeyRandBytes = 4
)

// 回收站条目的数据库类型(DbTrashItem.DbType)。
const (
	trashDbTypeMysql  = "mysql"
	trashDbTypePg     = "postgres"
	trashDbTypeSqlite = "sqlite"
	trashDumpFileName = "dump.sql" // mysql/pg 入站的整库 dump 文件名
)

// trashDumpFn dump 命令落盘执行器:命令 stdout 直写 dst 文件(不受 ExportSQL 的 64MB 内存上限约束)。
type trashDumpFn func(ctx context.Context, env []string, dst, name string, args ...string) (stderr string, err error)

// trashRealDumpToFile 真实 dump 落盘:10 分钟超时,密码类环境变量经 env 注入不进 argv。
var trashRealDumpToFile trashDumpFn = func(ctx context.Context, env []string, dst, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, trashDumpTimeout)
	defer cancel()
	// 存储子目录仅 ensureDirs 到 trash/db 基目录,这里的 <key>/ 须自建;dump 含整库数据,0600
	if err := os.MkdirAll(filepath.Dir(dst), filesNewDirPerm); err != nil {
		return "", err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout = out
	var stderr strings.Builder
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if cerr := out.Close(); runErr == nil {
		runErr = cerr
	}
	return stderr.String(), runErr
}

// trashNewKey 生成存储目录 key:纳秒时间戳 + 8 位 hex 随机后缀。
func trashNewKey() string {
	raw := make([]byte, trashKeyRandBytes)
	_, _ = rand.Read(raw)
	return strconv.FormatInt(time.Now().UnixNano(), 10) + "-" + hex.EncodeToString(raw)
}

// trashMove 移动 src → dst:优先 rename,跨设备(EXDEV)回退复制+删源(filesCopyTree 模式);
// dst 父目录自动创建(回收站存储目录与恢复目标父目录共用)。
func trashMove(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), filesNewDirPerm); err != nil {
		return Errf(500, "创建目录失败: %v", err)
	}
	if err := filesRenameFunc(src, dst); err == nil {
		return nil
	} else if !errors.Is(err, syscall.EXDEV) {
		return Errf(500, "移动失败: %v", err)
	}
	if err := filesCopyTree(src, dst); err != nil {
		return Errf(500, "跨设备移动(复制阶段)失败: %v", err)
	}
	if err := os.RemoveAll(src); err != nil {
		return Errf(500, "跨设备移动(删除源)失败: %v", err)
	}
	return nil
}

// trashTreeSize 递归统计字节总数(符号链接按 Linkname 字符数计,socket/fifo/device 跳过)。
func trashTreeSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			total += int64(len(info.Name()))
		case info.Mode().IsRegular():
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		return 0, Errf(500, "统计大小失败: %v", err)
	}
	return total, nil
}

// TrashService 回收站:配置读写、文件/数据库条目入站-列表-恢复-彻底删-清空、过期清理循环。
type TrashService struct {
	DB       *gorm.DB
	filesDir string // <DataDir>/trash/files
	dbDir    string // <DataDir>/trash/db
	mysql    *DatabaseService
	pg       *PgService
	sqlite   *SqliteService
	runStdin dbStdinExecFn    // dump 重放(mysql/psql stdin 通道)
	dumpTo   trashDumpFn      // dump 落盘执行器
	now      func() time.Time // 时间入口(测试可注入固定时钟)
}

// NewTrashService 构造回收站服务并接线 MySQL/PG/SQLite 模块。
func NewTrashService(db *gorm.DB, cfg *config.Config, mysql *DatabaseService, pg *PgService, sqlite *SqliteService) *TrashService {
	return &TrashService{
		DB:       db,
		filesDir: filepath.Join(cfg.DataDir, "trash", "files"),
		dbDir:    filepath.Join(cfg.DataDir, "trash", "db"),
		mysql:    mysql,
		pg:       pg,
		sqlite:   sqlite,
		runStdin: dbRealStdinExec,
		dumpTo:   trashRealDumpToFile,
		now:      time.Now,
	}
}

// StartCleanupLoop 启动过期清理循环:立即执行一次,此后每 24 小时一次。
func (s *TrashService) StartCleanupLoop() {
	go func() {
		s.CleanupExpired()
		ticker := time.NewTicker(trashCleanupInterval)
		defer ticker.Stop()
		for range ticker.C {
			s.CleanupExpired()
		}
	}()
}

// ---------- 配置 ----------

// RetainDays 读取保留天数(未配置/值非法 → 缺省 30)。
func (s *TrashService) RetainDays() int {
	var setting model.Setting
	if err := s.DB.Where("key = ?", trashSettingKey).First(&setting).Error; err != nil {
		return trashDefaultRetainDays
	}
	days, err := strconv.Atoi(strings.TrimSpace(setting.Value))
	if err != nil || days < 1 || days > trashMaxRetainDays {
		return trashDefaultRetainDays
	}
	return days
}

// SetRetainDays 保存保留天数(1..365,范围外 400);只影响之后入站的条目。
func (s *TrashService) SetRetainDays(days int) error {
	if days < 1 || days > trashMaxRetainDays {
		return Errf(400, "retainDays 须在 1-365 之间")
	}
	setting := model.Setting{Key: trashSettingKey, Value: strconv.Itoa(days)}
	if err := s.DB.Where("key = ?", trashSettingKey).Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		return Errf(500, "保存回收站配置失败: %v", err)
	}
	return nil
}

// trashExpiry 按当前保留天数计算过期时刻。
func (s *TrashService) trashExpiry() time.Time {
	return s.now().AddDate(0, 0, s.RetainDays())
}

// ---------- 文件回收站 ----------

// TrashFileEntry 文件回收站条目(列表响应)。
type TrashFileEntry struct {
	ID            uint      `json:"id"`
	Name          string    `json:"name"`
	OrigPathView  string    `json:"origPathView"`
	IsDir         bool      `json:"isDir"`
	Size          int64     `json:"size"`
	OwnerID       uint      `json:"ownerId"`
	OwnerUsername string    `json:"ownerUsername"`
	DeletedAt     time.Time `json:"deletedAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// AddFile 把单个路径移入回收站(沿用在站前校验:绝对路径、写禁区、顶层系统目录;
// 不存在的路径跳过)。absPath 为服务器绝对路径,viewPath 为删除时的用户视角路径(admin 传绝对路径)。
func (s *TrashService) AddFile(viewer *Viewer, absPath, viewPath string) error {
	if viewer == nil {
		return Errf(403, "需要管理员权限")
	}
	clean, err := filesCheckWritable(absPath)
	if err != nil {
		return err
	}
	if err := filesCheckNotCriticalRoot(clean); err != nil {
		return err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 不存在:跳过(与 Delete 口径一致)
		}
		return Errf(500, "访问路径失败: %v", err)
	}
	size := int64(0)
	if info.IsDir() {
		if size, err = trashTreeSize(clean); err != nil {
			return err
		}
	} else if info.Mode().IsRegular() {
		size = info.Size()
	}
	storeDir := filepath.Join(s.filesDir, trashNewKey())
	dst := filepath.Join(storeDir, filepath.Base(clean))
	if err := trashMove(clean, dst); err != nil {
		return err
	}
	item := &model.FileTrashItem{
		Name:          filepath.Base(clean),
		OrigPath:      clean,
		OrigPathView:  viewPath,
		StorePath:     storeDir,
		IsDir:         info.IsDir(),
		Size:          size,
		UserID:        viewer.ID,
		OwnerUsername: viewer.Username,
		DeletedAt:     s.now(),
		ExpiresAt:     s.trashExpiry(),
	}
	if err := s.DB.Create(item).Error; err != nil {
		_ = os.RemoveAll(storeDir) // 行写入失败:不留无主存储
		return Errf(500, "写入回收站记录失败: %v", err)
	}
	return nil
}

// ListFiles 列表:普通用户=自己入站的条目;admin=全部。
func (s *TrashService) ListFiles(viewer *Viewer) ([]TrashFileEntry, error) {
	var items []model.FileTrashItem
	if err := Scope(s.DB, viewer).Order("id DESC").Find(&items).Error; err != nil {
		return nil, Errf(500, "查询回收站失败: %v", err)
	}
	entries := make([]TrashFileEntry, 0, len(items))
	for i := range items {
		it := &items[i]
		entries = append(entries, TrashFileEntry{
			ID: it.ID, Name: it.Name, OrigPathView: it.OrigPathView, IsDir: it.IsDir,
			Size: it.Size, OwnerID: it.UserID, OwnerUsername: it.OwnerUsername,
			DeletedAt: it.DeletedAt, ExpiresAt: it.ExpiresAt,
		})
	}
	return entries, nil
}

// GetFileItem 取文件条目并做归属判定(非本人且非 admin → 404)。
func (s *TrashService) GetFileItem(viewer *Viewer, id uint) (*model.FileTrashItem, error) {
	var item model.FileTrashItem
	if err := s.DB.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "回收站条目不存在")
		}
		return nil, Errf(500, "查询回收站失败: %v", err)
	}
	if !canAccess(viewer, item.UserID) {
		return nil, Errf(404, "回收站条目不存在")
	}
	return &item, nil
}

// RestoreFile 把条目移回 dst(服务器绝对路径;普通用户的 jail 校验在 API 层完成)。
// 存储文件丢失 → 404 并清理该行;原路径已存在 → 400。
func (s *TrashService) RestoreFile(viewer *Viewer, id uint, dst string) error {
	item, err := s.GetFileItem(viewer, id)
	if err != nil {
		return err
	}
	clean, err := filesCheckWritable(dst)
	if err != nil {
		return err
	}
	src := filepath.Join(item.StorePath, item.Name)
	if _, err := os.Lstat(src); err != nil {
		_ = os.RemoveAll(item.StorePath)
		_ = s.DB.Delete(&model.FileTrashItem{}, item.ID).Error
		return Errf(404, "回收站文件已丢失")
	}
	if _, err := os.Lstat(clean); err == nil {
		return Errf(400, "原路径已被占用: %s", item.OrigPathView)
	}
	if err := trashMove(src, clean); err != nil {
		return err
	}
	_ = os.Remove(item.StorePath)
	if err := s.DB.Delete(&model.FileTrashItem{}, item.ID).Error; err != nil {
		return Errf(500, "删除回收站记录失败: %v", err)
	}
	return nil
}

// PurgeFile 彻底删除文件条目(存储+行)。
func (s *TrashService) PurgeFile(viewer *Viewer, id uint) error {
	item, err := s.GetFileItem(viewer, id)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(item.StorePath)
	if err := s.DB.Delete(&model.FileTrashItem{}, item.ID).Error; err != nil {
		return Errf(500, "删除回收站记录失败: %v", err)
	}
	return nil
}

// ClearFiles 清空可见范围(user=自己;admin=全部),返回清理条数。
func (s *TrashService) ClearFiles(viewer *Viewer) (int64, error) {
	var items []model.FileTrashItem
	if err := Scope(s.DB, viewer).Find(&items).Error; err != nil {
		return 0, Errf(500, "查询回收站失败: %v", err)
	}
	if len(items) == 0 {
		return 0, nil
	}
	ids := make([]uint, 0, len(items))
	for i := range items {
		_ = os.RemoveAll(items[i].StorePath)
		ids = append(ids, items[i].ID)
	}
	if err := s.DB.Where("id IN ?", ids).Delete(&model.FileTrashItem{}).Error; err != nil {
		return 0, Errf(500, "清空回收站失败: %v", err)
	}
	return int64(len(items)), nil
}

// ---------- 数据库回收站:删库入站 ----------

// trashOwnerSnapshot 解析入站条目的归属快照:优先原归属行用户(恢复时归属行 ownerId 用它),
// 无归属行(admin 删无归属库)回退为删除发起人。
func (s *TrashService) trashOwnerSnapshot(preferID uint, viewer *Viewer) (uint, string) {
	if preferID != 0 {
		if name, ok := usernamesByIDs(s.DB, []uint{preferID})[preferID]; ok {
			return preferID, name
		}
	}
	if viewer != nil {
		return viewer.ID, viewer.Username
	}
	return 0, ""
}

// trashCreateDbItem dump/文件已落盘成功后写 DbTrashItem 行(失败清理存储,不留无主目录)。
func (s *TrashService) trashCreateDbItem(item *model.DbTrashItem) error {
	if err := s.DB.Create(item).Error; err != nil {
		_ = os.RemoveAll(item.StorePath)
		return Errf(500, "写入回收站记录失败: %v", err)
	}
	return nil
}

// DropMysqlToTrash MySQL 删库入站:mysqldump 整库导出到回收站存储 → DROP DATABASE+删专属账号
// → 删归属行 → 写回收站条目。dump 失败 → 整个请求失败,库不动。
func (s *TrashService) DropMysqlToTrash(ctx context.Context, viewer *Viewer, id uint, name string) error {
	if err := dbValidateDBName(name); err != nil {
		return err
	}
	if viewer == nil {
		return Errf(403, "需要管理员权限")
	}
	// 归属预检与账号快照(口径同 DropDatabaseFor):普通用户未命中 → 404;admin 允许无归属行
	var row model.DbDatabase
	owned := true
	q := s.DB.Where("server_id = ? AND name = ?", id, name)
	if !viewer.IsAdmin {
		q = q.Where("user_id = ?", viewer.ID)
	}
	if err := q.First(&row).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return Errf(500, "查询库归属失败: %v", err)
		}
		if !viewer.IsAdmin {
			return Errf(404, "数据库不存在或无权访问")
		}
		owned = false
	}
	srv, err := s.mysql.dbGetServer(id)
	if err != nil {
		return err
	}
	// dump 落盘(失败即失败,库不动)
	storeDir := filepath.Join(s.dbDir, trashNewKey())
	dump := filepath.Join(storeDir, trashDumpFileName)
	dumpName, dumpArgs, env, err := dbBuildDumpCommand(srv, name, "")
	if err != nil {
		_ = os.RemoveAll(storeDir)
		return err
	}
	stderr, dumpErr := s.dumpTo(ctx, env, dump, dumpName, dumpArgs...)
	if dumpErr != nil {
		_ = os.RemoveAll(storeDir)
		if detail := dbFilterStderr(stderr); detail != "" {
			return Errf(400, "MySQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return Errf(400, "MySQL 导出超时")
		}
		return Errf(400, "MySQL 导出失败: %v", dumpErr)
	}
	var size int64
	if st, serr := os.Stat(dump); serr == nil {
		size = st.Size()
	}
	// 破坏性删除(复用存量 DropDatabaseFor:DROP + 删归属行 + 删专属账号)
	if err := s.mysql.DropDatabaseFor(ctx, viewer, id, name); err != nil {
		_ = os.RemoveAll(storeDir)
		return err
	}
	ownerID := uint(0)
	if owned {
		ownerID = row.UserID
	}
	snapID, snapName := s.trashOwnerSnapshot(ownerID, viewer)
	return s.trashCreateDbItem(&model.DbTrashItem{
		ServerID: id, ServerName: srv.Name, DbType: trashDbTypeMysql, Name: name,
		Account: row.Username, Password: row.Password, StorePath: storeDir, Size: size,
		UserID: snapID, OwnerUsername: snapName, DeletedAt: s.now(), ExpiresAt: s.trashExpiry(),
	})
}

// DropPgToTrash PostgreSQL 删库入站:pg_dump 整库导出 → DROP DATABASE+删专属角色
// → 删归属行 → 写回收站条目。dump 失败 → 整个请求失败,库不动。
func (s *TrashService) DropPgToTrash(ctx context.Context, viewer *Viewer, id uint, name string) error {
	if err := pgValidateDBName(name); err != nil {
		return err
	}
	if viewer == nil {
		return Errf(403, "需要管理员权限")
	}
	var row model.DbDatabase
	owned := true
	q := s.DB.Where("server_id = ? AND name = ?", id, name)
	if !viewer.IsAdmin {
		q = q.Where("user_id = ?", viewer.ID)
	}
	if err := q.First(&row).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return Errf(500, "查询库归属失败: %v", err)
		}
		if !viewer.IsAdmin {
			return Errf(404, "数据库不存在或无权访问")
		}
		owned = false
	}
	srv, err := s.pg.pgGetServer(id)
	if err != nil {
		return err
	}
	storeDir := filepath.Join(s.dbDir, trashNewKey())
	dump := filepath.Join(storeDir, trashDumpFileName)
	dumpName, dumpArgs, env, err := pgBuildDumpCommand(srv, name, "")
	if err != nil {
		_ = os.RemoveAll(storeDir)
		return err
	}
	stderr, dumpErr := s.dumpTo(ctx, env, dump, dumpName, dumpArgs...)
	if dumpErr != nil {
		_ = os.RemoveAll(storeDir)
		if detail := pgFilterStderr(stderr); detail != "" {
			return Errf(400, "PostgreSQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return Errf(400, "PostgreSQL 导出超时")
		}
		return Errf(400, "PostgreSQL 导出失败: %v", dumpErr)
	}
	var size int64
	if st, serr := os.Stat(dump); serr == nil {
		size = st.Size()
	}
	if err := s.pg.DropDatabaseFor(ctx, viewer, id, name); err != nil {
		_ = os.RemoveAll(storeDir)
		return err
	}
	ownerID := uint(0)
	if owned {
		ownerID = row.UserID
	}
	snapID, snapName := s.trashOwnerSnapshot(ownerID, viewer)
	return s.trashCreateDbItem(&model.DbTrashItem{
		ServerID: id, ServerName: srv.Name, DbType: trashDbTypePg, Name: name,
		Account: row.Username, Password: row.Password, StorePath: storeDir, Size: size,
		UserID: snapID, OwnerUsername: snapName, DeletedAt: s.now(), ExpiresAt: s.trashExpiry(),
	})
}

// DropSqliteToTrash SQLite 删库入站:<name>.db 及伴生 -wal/-shm 移入回收站存储 → 删 DbSqlite 行
// → 写条目。主库文件缺失时无物可存,退化为现有直删口径(删行+清残留文件),不写回收站条目。
func (s *TrashService) DropSqliteToTrash(viewer *Viewer, id uint) error {
	rec, err := s.sqlite.GetFile(viewer, id) // 归属判定(他人 404)
	if err != nil {
		return err
	}
	base := s.sqlite.Path(rec.Name)
	if _, err := os.Stat(base); err != nil {
		if !os.IsNotExist(err) {
			return Errf(500, "访问库文件失败: %v", err)
		}
		// 主文件缺失:按现有直删口径清理(记录+残留 sidecar),不入回收站
		if err := s.sqlite.DeleteFile(viewer, id); err != nil {
			return err
		}
		return nil
	}
	storeDir := filepath.Join(s.dbDir, trashNewKey())
	var size int64
	for _, p := range []string{base, base + "-wal", base + "-shm"} {
		if st, serr := os.Stat(p); serr == nil && st.Mode().IsRegular() {
			size += st.Size()
			if err := trashMove(p, filepath.Join(storeDir, filepath.Base(p))); err != nil {
				_ = os.RemoveAll(storeDir)
				return err
			}
		}
	}
	if err := s.DB.Delete(&model.DbSqlite{}, rec.ID).Error; err != nil {
		_ = os.RemoveAll(storeDir)
		return Errf(500, "删除文件库失败: %v", err)
	}
	snapID, snapName := s.trashOwnerSnapshot(rec.UserID, viewer)
	return s.trashCreateDbItem(&model.DbTrashItem{
		DbType: trashDbTypeSqlite, Name: rec.Name, StorePath: storeDir, Size: size,
		UserID: snapID, OwnerUsername: snapName, DeletedAt: s.now(), ExpiresAt: s.trashExpiry(),
	})
}

// ---------- 数据库回收站:列表 / 恢复 / 彻底删 / 清空 ----------

// TrashDbEntry 数据库回收站条目(列表响应)。
type TrashDbEntry struct {
	ID            uint      `json:"id"`
	ServerID      uint      `json:"serverId"`
	ServerName    string    `json:"serverName"`
	DbType        string    `json:"dbType"`
	Name          string    `json:"name"`
	Size          int64     `json:"size"`
	OwnerID       uint      `json:"ownerId"`
	OwnerUsername string    `json:"ownerUsername"`
	DeletedAt     time.Time `json:"deletedAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// ListDatabases 列表:普通用户=自己的条目;admin=全部。
func (s *TrashService) ListDatabases(viewer *Viewer) ([]TrashDbEntry, error) {
	var items []model.DbTrashItem
	if err := Scope(s.DB, viewer).Order("id DESC").Find(&items).Error; err != nil {
		return nil, Errf(500, "查询回收站失败: %v", err)
	}
	entries := make([]TrashDbEntry, 0, len(items))
	for i := range items {
		it := &items[i]
		entries = append(entries, TrashDbEntry{
			ID: it.ID, ServerID: it.ServerID, ServerName: it.ServerName, DbType: it.DbType,
			Name: it.Name, Size: it.Size, OwnerID: it.UserID, OwnerUsername: it.OwnerUsername,
			DeletedAt: it.DeletedAt, ExpiresAt: it.ExpiresAt,
		})
	}
	return entries, nil
}

// GetDbItem 取数据库条目并做归属判定(非本人且非 admin → 404)。
func (s *TrashService) GetDbItem(viewer *Viewer, id uint) (*model.DbTrashItem, error) {
	var item model.DbTrashItem
	if err := s.DB.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "回收站条目不存在")
		}
		return nil, Errf(500, "查询回收站失败: %v", err)
	}
	if !canAccess(viewer, item.UserID) {
		return nil, Errf(404, "回收站条目不存在")
	}
	return &item, nil
}

// RestoreDatabase 恢复库条目,成功返回库名。mysql/pg:重建库→重建专属账号(快照凭据)
// →重放 dump→重建归属行;sqlite:移回文件并重建 DbSqlite 行。中途失败尽力回滚已建对象。
func (s *TrashService) RestoreDatabase(ctx context.Context, viewer *Viewer, id uint) (string, error) {
	item, err := s.GetDbItem(viewer, id)
	if err != nil {
		return "", err
	}
	switch item.DbType {
	case trashDbTypeMysql:
		return item.Name, s.trashRestoreMysql(ctx, item)
	case trashDbTypePg:
		return item.Name, s.trashRestorePg(ctx, item)
	case trashDbTypeSqlite:
		return item.Name, s.trashRestoreSqlite(item)
	default:
		return "", Errf(400, "未知的数据库类型: %s", item.DbType)
	}
}

// trashRestoreMysql MySQL 恢复流程(错误映射与存量一致;失败尽力回滚库与账号)。
func (s *TrashService) trashRestoreMysql(ctx context.Context, item *model.DbTrashItem) error {
	if err := dbValidateDBName(item.Name); err != nil {
		return err
	}
	srv, err := s.mysql.dbGetServer(item.ServerID)
	if err != nil {
		return Errf(400, "服务器已被删除,无法恢复")
	}
	dump := filepath.Join(item.StorePath, trashDumpFileName)
	if err := s.trashRequireFile(item, dump); err != nil {
		return err
	}
	// 库已存在 → 400
	rows, err := s.mysql.dbRunSQL(ctx, srv, "SHOW DATABASES LIKE '"+item.Name+"'", false)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		return Errf(400, "同名数据库已存在: %s", item.Name)
	}
	// 重建库 → 账号 → 重放 dump → 归属行;中途失败回滚已建对象
	if err := s.mysql.CreateDatabase(ctx, item.ServerID, item.Name, ""); err != nil {
		return err
	}
	if item.Account != "" {
		if err := s.mysql.dbCreateAccount(ctx, item.ServerID, item.Name, item.Password); err != nil {
			_ = s.mysql.DropDatabase(ctx, item.ServerID, item.Name)
			return err
		}
	}
	if err := s.trashReplayDump(ctx, item, dump, func() (string, []string, []string, error) {
		return dbBuildStdinCommand(srv, item.Name)
	}, "MySQL"); err != nil {
		if item.Account != "" {
			_ = s.mysql.dbDropAccount(ctx, item.ServerID, item.Account)
		}
		_ = s.mysql.DropDatabase(ctx, item.ServerID, item.Name)
		return err
	}
	row := &model.DbDatabase{
		ServerID: item.ServerID, Name: item.Name, UserID: item.UserID,
		Username: item.Account, Password: item.Password,
	}
	if err := s.DB.Create(row).Error; err != nil {
		if item.Account != "" {
			_ = s.mysql.dbDropAccount(ctx, item.ServerID, item.Account)
		}
		_ = s.mysql.DropDatabase(ctx, item.ServerID, item.Name)
		return Errf(500, "记录库归属失败: %v", err)
	}
	return s.trashFinishRestore(item)
}

// trashRestorePg PostgreSQL 恢复流程(结构同 MySQL 版)。
func (s *TrashService) trashRestorePg(ctx context.Context, item *model.DbTrashItem) error {
	if err := pgValidateDBName(item.Name); err != nil {
		return err
	}
	srv, err := s.pg.pgGetServer(item.ServerID)
	if err != nil {
		return Errf(400, "服务器已被删除,无法恢复")
	}
	dump := filepath.Join(item.StorePath, trashDumpFileName)
	if err := s.trashRequireFile(item, dump); err != nil {
		return err
	}
	rows, err := s.pg.pgRunSQL(ctx, srv, "SELECT 1 FROM pg_database WHERE datname='"+item.Name+"'", false)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		return Errf(400, "同名数据库已存在: %s", item.Name)
	}
	if err := s.pg.CreateDatabase(ctx, item.ServerID, item.Name); err != nil {
		return err
	}
	if item.Account != "" {
		if err := s.pg.pgCreateAccount(ctx, item.ServerID, item.Name, item.Password); err != nil {
			_ = s.pg.DropDatabase(ctx, item.ServerID, item.Name)
			return err
		}
	}
	if err := s.trashReplayDump(ctx, item, dump, func() (string, []string, []string, error) {
		return pgBuildStdinCommand(srv, item.Name)
	}, "PostgreSQL"); err != nil {
		if item.Account != "" {
			_ = s.pg.pgDropAccount(ctx, item.ServerID, item.Name, item.Account)
		}
		_ = s.pg.DropDatabase(ctx, item.ServerID, item.Name)
		return err
	}
	row := &model.DbDatabase{
		ServerID: item.ServerID, Name: item.Name, UserID: item.UserID,
		Username: item.Account, Password: item.Password,
	}
	if err := s.DB.Create(row).Error; err != nil {
		if item.Account != "" {
			_ = s.pg.pgDropAccount(ctx, item.ServerID, item.Name, item.Account)
		}
		_ = s.pg.DropDatabase(ctx, item.ServerID, item.Name)
		return Errf(500, "记录库归属失败: %v", err)
	}
	return s.trashFinishRestore(item)
}

// trashRestoreSqlite SQLite 恢复:移回 <name>.db(含伴生文件)并重建 DbSqlite 行。
func (s *TrashService) trashRestoreSqlite(item *model.DbTrashItem) error {
	if err := dbSqliteValidateName(item.Name); err != nil {
		return err
	}
	var count int64
	if err := s.DB.Model(&model.DbSqlite{}).Where("name = ?", item.Name).Count(&count).Error; err != nil {
		return Errf(500, "查询文件库失败: %v", err)
	}
	if count > 0 {
		return Errf(400, "同名文件库已存在: %s", item.Name)
	}
	base := s.sqlite.Path(item.Name)
	if _, err := os.Stat(base); err == nil {
		return Errf(400, "同名文件库已存在: %s(磁盘文件已存在)", item.Name)
	}
	srcDb := filepath.Join(item.StorePath, item.Name+".db")
	if err := s.trashRequireFile(item, srcDb); err != nil {
		return err
	}
	if err := trashMove(srcDb, base); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		src := filepath.Join(item.StorePath, item.Name+".db"+suffix)
		if _, err := os.Stat(src); err == nil {
			if err := trashMove(src, base+suffix); err != nil {
				return err
			}
		}
	}
	rec := &model.DbSqlite{Name: item.Name, UserID: item.UserID}
	if err := s.DB.Create(rec).Error; err != nil {
		return Errf(500, "创建文件库失败: %v", err)
	}
	return s.trashFinishRestore(item)
}

// trashRequireFile 校验回收站存储文件仍在(dump/库文件);丢失 → 404 并清理该条目(存储+行)。
func (s *TrashService) trashRequireFile(item *model.DbTrashItem, path string) error {
	if _, err := os.Stat(path); err != nil {
		_ = os.RemoveAll(item.StorePath)
		_ = s.DB.Delete(&model.DbTrashItem{}, item.ID).Error
		return Errf(404, "回收站文件已丢失")
	}
	return nil
}

// trashReplayDump 经 stdin 通道重放 dump 文件(mysql/psql;命令构造复用存量导入通道)。
func (s *TrashService) trashReplayDump(ctx context.Context, item *model.DbTrashItem, dump string, build func() (string, []string, []string, error), engine string) error {
	name, args, env, err := build()
	if err != nil {
		return err
	}
	f, err := os.Open(dump)
	if err != nil {
		return Errf(500, "读取回收站导出文件失败: %v", err)
	}
	defer f.Close()
	_, stderr, runErr := s.runStdin(ctx, env, f, name, args...)
	if runErr != nil {
		filter := dbFilterStderr
		if engine != "MySQL" {
			filter = pgFilterStderr
		}
		if detail := filter(stderr); detail != "" {
			return Errf(400, "%s 执行失败: %s", engine, detail)
		}
		if ctx.Err() != nil {
			return Errf(400, "%s 导入超时", engine)
		}
		return Errf(400, "%s 导入失败: %v", engine, runErr)
	}
	return nil
}

// trashFinishRestore 恢复成功后的清理:删回收站存储目录与行。
func (s *TrashService) trashFinishRestore(item *model.DbTrashItem) error {
	_ = os.RemoveAll(item.StorePath)
	if err := s.DB.Delete(&model.DbTrashItem{}, item.ID).Error; err != nil {
		return Errf(500, "删除回收站记录失败: %v", err)
	}
	return nil
}

// PurgeDatabase 彻底删除库条目(存储+行)。
func (s *TrashService) PurgeDatabase(viewer *Viewer, id uint) error {
	item, err := s.GetDbItem(viewer, id)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(item.StorePath)
	if err := s.DB.Delete(&model.DbTrashItem{}, item.ID).Error; err != nil {
		return Errf(500, "删除回收站记录失败: %v", err)
	}
	return nil
}

// ClearDatabases 清空可见范围(user=自己;admin=全部),返回清理条数。
func (s *TrashService) ClearDatabases(viewer *Viewer) (int64, error) {
	var items []model.DbTrashItem
	if err := Scope(s.DB, viewer).Find(&items).Error; err != nil {
		return 0, Errf(500, "查询回收站失败: %v", err)
	}
	if len(items) == 0 {
		return 0, nil
	}
	ids := make([]uint, 0, len(items))
	for i := range items {
		_ = os.RemoveAll(items[i].StorePath)
		ids = append(ids, items[i].ID)
	}
	if err := s.DB.Where("id IN ?", ids).Delete(&model.DbTrashItem{}).Error; err != nil {
		return 0, Errf(500, "清空回收站失败: %v", err)
	}
	return int64(len(items)), nil
}

// ---------- 过期清理 ----------

// CleanupExpired 删除两类已到期条目(expiresAt <= now;存储+行),返回清理条数。
func (s *TrashService) CleanupExpired() int64 {
	now := s.now()
	var removed int64
	var fileItems []model.FileTrashItem
	if err := s.DB.Where("expires_at <= ?", now).Find(&fileItems).Error; err == nil {
		for i := range fileItems {
			_ = os.RemoveAll(fileItems[i].StorePath)
			if s.DB.Delete(&model.FileTrashItem{}, fileItems[i].ID).Error == nil {
				removed++
			}
		}
	}
	var dbItems []model.DbTrashItem
	if err := s.DB.Where("expires_at <= ?", now).Find(&dbItems).Error; err == nil {
		for i := range dbItems {
			_ = os.RemoveAll(dbItems[i].StorePath)
			if s.DB.Delete(&model.DbTrashItem{}, dbItems[i].ID).Error == nil {
				removed++
			}
		}
	}
	return removed
}
