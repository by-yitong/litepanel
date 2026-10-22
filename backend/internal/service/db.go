package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"litepanel/internal/model"
)

// OpenDB 打开(必要时创建)SQLite 数据库并执行表迁移。
func OpenDB(path string) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", path)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	if err := db.AutoMigrate(model.AllModels()...); err != nil {
		return nil, fmt.Errorf("数据库迁移失败: %w", err)
	}
	// v0.3 回填:空 type 按 mode 推导(proxy → proxy,其余 → static);幂等,只影响空值行。
	if err := db.Exec(`UPDATE sites SET type = CASE WHEN mode = 'proxy' THEN 'proxy' ELSE 'static' END WHERE type IS NULL OR type = ''`).Error; err != nil {
		return nil, fmt.Errorf("回填站点类型失败: %w", err)
	}
	if err := migrateV05MultiUser(db); err != nil {
		return nil, fmt.Errorf("v0.5 多用户迁移失败: %w", err)
	}
	if err := migrateV06ModuleOwnership(db); err != nil {
		return nil, fmt.Errorf("v0.6 模块归属迁移失败: %w", err)
	}
	return db, nil
}

// migrateV06ModuleOwnership v0.6 六模块开放迁移(幂等):
//  1. 删除 cron_jobs 表 name 单列唯一索引(任务名改为每用户内唯一,复合索引由 AutoMigrate 创建);
//  2. 存量 CronJob 的 user_id(NULL/0)回填为首个 admin 的 id。
func migrateV06ModuleOwnership(db *gorm.DB) error {
	if err := dropLegacyUniqueIndexOn(db, "cron_jobs", "name"); err != nil {
		return err
	}
	var admin model.User
	if err := db.Where("role = ?", model.RoleAdmin).Order("id ASC").First(&admin).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil // 空库(尚未 setup),无需回填
		}
		return err
	}
	return db.Exec(`UPDATE cron_jobs SET user_id = ? WHERE user_id IS NULL OR user_id = 0`, admin.ID).Error
}

// dropLegacyUniqueIndexOn 删除 table 上仅含 column 单列的唯一索引(AutoMigrate 不会删旧索引)。
func dropLegacyUniqueIndexOn(db *gorm.DB, table, column string) error {
	rows, err := db.Raw(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND sql IS NOT NULL`, table).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	var drops []string
	for rows.Next() {
		var name, sql string
		if err := rows.Scan(&name, &sql); err != nil {
			return err
		}
		if !strings.Contains(strings.ToUpper(sql), "UNIQUE") {
			continue
		}
		open := strings.LastIndex(sql, "(")
		closeIdx := strings.LastIndex(sql, ")")
		if open < 0 || closeIdx <= open {
			continue
		}
		cols := strings.Split(sql[open+1:closeIdx], ",")
		if len(cols) != 1 {
			continue
		}
		if strings.TrimSpace(strings.ReplaceAll(cols[0], "`", "")) != column {
			continue
		}
		drops = append(drops, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range drops {
		if err := db.Exec(fmt.Sprintf("DROP INDEX IF EXISTS %s", name)).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateV05MultiUser v0.5 多用户迁移(幂等):
//  1. 删除 apps 表上 name 单列唯一索引(应用名改为每用户内唯一,复合索引由 AutoMigrate 创建);
//  2. 系统无 admin 时把首个用户(id 最小)提升为 admin;
//  3. 存量 App/Site/Task 中 user_id=0 的行回填为该 admin 的 id(任务同时补 username 快照)。
//
// 回滚方式:本迁移不删数据、不改行内容(除空归属回填),降级版本只需重建 apps 单列唯一索引
// 并按需将 user_id 置 0,表结构向后兼容(新列对旧版本未知但 SQLite 不校验)。
func migrateV05MultiUser(db *gorm.DB) error {
	if err := dropLegacyAppNameUniqueIndex(db); err != nil {
		return err
	}
	// 旧库新增列对存量行为 NULL,先规范化角色/状态默认值
	if err := db.Exec(`UPDATE users SET role = ? WHERE role IS NULL OR role = ''`, model.RoleUser).Error; err != nil {
		return err
	}
	if err := db.Exec(`UPDATE users SET status = ? WHERE status IS NULL OR status = ''`, model.UserStatusEnabled).Error; err != nil {
		return err
	}
	var adminCount int64
	if err := db.Model(&model.User{}).Where("role = ?", model.RoleAdmin).Count(&adminCount).Error; err != nil {
		return err
	}
	if adminCount == 0 {
		if err := db.Exec(`UPDATE users SET role = ? WHERE id = (SELECT MIN(id) FROM users)`, model.RoleAdmin).Error; err != nil {
			return err
		}
	}
	var admin model.User
	if err := db.Where("role = ?", model.RoleAdmin).Order("id ASC").First(&admin).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil // 空库(尚未 setup),无需回填
		}
		return err
	}
	// 旧库新增的归属列对存量行为 NULL(AutoMigrate 加列无默认值),连同 0 一起回填
	for _, table := range []string{"apps", "sites", "tasks"} {
		if err := db.Exec(fmt.Sprintf("UPDATE %s SET user_id = ? WHERE user_id IS NULL OR user_id = 0", table), admin.ID).Error; err != nil {
			return err
		}
	}
	// 上一句已把空归属行全部指向 admin,这里仅补 username 快照
	return db.Exec(`UPDATE tasks SET username = ? WHERE user_id = ? AND (username IS NULL OR username = '')`, admin.Username, admin.ID).Error
}

// dropLegacyAppNameUniqueIndex 查 sqlite_master,删除 apps 表上仅含 name 单列的唯一索引
// (AutoMigrate 不会删除旧索引;复合唯一索引 idx_apps_user_name 不受影响)。
func dropLegacyAppNameUniqueIndex(db *gorm.DB) error {
	rows, err := db.Raw(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'apps' AND sql IS NOT NULL`).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	var drops []string
	for rows.Next() {
		var name, sql string
		if err := rows.Scan(&name, &sql); err != nil {
			return err
		}
		if !strings.Contains(strings.ToUpper(sql), "UNIQUE") {
			continue
		}
		// 取语句末尾的列清单括号,仅当其中恰为 name 单列时删除
		open := strings.LastIndex(sql, "(")
		closeIdx := strings.LastIndex(sql, ")")
		if open < 0 || closeIdx <= open {
			continue
		}
		cols := strings.Split(sql[open+1:closeIdx], ",")
		if len(cols) != 1 {
			continue
		}
		if strings.TrimSpace(strings.ReplaceAll(cols[0], "`", "")) != "name" {
			continue
		}
		drops = append(drops, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range drops {
		if err := db.Exec(fmt.Sprintf("DROP INDEX IF EXISTS %s", name)).Error; err != nil {
			return err
		}
	}
	return nil
}
