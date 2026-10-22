// v0.6 库归属(MySQL 管理):普通用户仅见/建/删自己名下的库;
// 建库实际库名自动加 <username>_ 前缀,归属落 db_databases 表。
// v0.8 每库专属账号:建库自动建同名账号并授权 ALL(admin 建库也落归属行记账凭据);
// 删库连账号一并删除;库列表透传 username/password(历史行空串)。
package service

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ListDatabasesFor 库列表:admin 返回服务器全量;普通用户仅返回 db_databases 中归属自己的库
// (信息仍取自 information_schema,保留大小/字符集;归属行对应库已在外部被删时静默跳过)。
// v0.8:条目附每库专属账号凭据(历史行/无归属行 → 空串),归属过滤口径不变。
func (s *DatabaseService) ListDatabasesFor(ctx context.Context, viewer *Viewer, id uint) ([]DbDatabaseInfo, error) {
	all, err := s.ListDatabases(ctx, id)
	if err != nil {
		return nil, err
	}
	isAdmin := viewer == nil || viewer.IsAdmin
	var rows []model.DbDatabase
	q := s.DB.Where("server_id = ?", id)
	if !isAdmin {
		q = q.Where("user_id = ?", viewer.ID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, Errf(500, "查询库归属失败: %v", err)
	}
	creds := make(map[string]model.DbDatabase, len(rows))
	for i := range rows {
		creds[rows[i].Name] = rows[i]
	}
	list := make([]DbDatabaseInfo, 0, len(all))
	for _, d := range all {
		row, owned := creds[d.Name]
		if !isAdmin && !owned {
			continue // 普通用户:归属行未命中的库不可见
		}
		if owned {
			d.Username = row.Username // 历史行空串原样透传
			d.Password = row.Password
		}
		list = append(list, d)
	}
	return list, nil
}

// CreateDatabaseFor 建库:admin 原样;普通用户实际库名 = <username>_<name>(仍须合法)。
// v0.8:建库后自动创建同名专属账号(CREATE USER + GRANT ALL + FLUSH)并落归属行记账凭据
// (admin 建库也落行,UserID=viewer.ID,保证凭据可查)。返回实际库名与专属账号凭据。
func (s *DatabaseService) CreateDatabaseFor(ctx context.Context, viewer *Viewer, id uint, name, charset, password string) (*DbCreateResult, error) {
	actual := name
	if viewer == nil || !viewer.IsAdmin {
		if viewer == nil || viewer.Username == "" {
			return nil, Errf(403, "需要管理员权限")
		}
		actual = viewer.Username + "_" + name
	}
	if err := dbValidateDBName(actual); err != nil {
		return nil, err
	}
	if len(actual) > dbAccountNameMax {
		return nil, Errf(400, "库名过长,无法创建同名账号(≤32): %s", actual)
	}
	password, err := dbResolveAccountPassword(password)
	if err != nil {
		return nil, err
	}
	if err := s.CreateDatabase(ctx, id, actual, charset); err != nil {
		return nil, err
	}
	if err := s.dbCreateAccount(ctx, id, actual, password); err != nil {
		// 账号已存在等失败:回滚删除刚建的库与账号(尽力),避免孤儿库
		if derr := s.dbRollbackCreated(ctx, id, actual); derr != nil {
			return nil, Errf(500, "创建专属账号失败(已建库 %s 无法回滚): %v", actual, derr)
		}
		return nil, err
	}
	row := model.DbDatabase{ServerID: id, Name: actual, UserID: viewer.ID, Username: actual, Password: password}
	if err := s.DB.Create(&row).Error; err != nil {
		if derr := s.dbRollbackCreated(ctx, id, actual); derr != nil {
			return nil, Errf(500, "记录库归属失败(已建库 %s 无法回滚): %v", actual, derr)
		}
		return nil, Errf(500, "记录库归属失败: %v", err)
	}
	return &DbCreateResult{Name: actual, Username: actual, Password: password}, nil
}

// DropDatabaseFor 删库:普通用户仅限自己名下的库(否则 404);admin 删除也清理归属行。
// v0.8:归属行有专属账号时,先 DROP DATABASE 再 DROP USER 同名账号;
// 账号删除失败时库已删、归属行仍删除,错误以 400 返回提示前端。
func (s *DatabaseService) DropDatabaseFor(ctx context.Context, viewer *Viewer, id uint, name string) error {
	if err := dbValidateDBName(name); err != nil {
		return err
	}
	if viewer == nil {
		return Errf(403, "需要管理员权限")
	}
	var row model.DbDatabase
	q := s.DB.Where("server_id = ? AND name = ?", id, name)
	if !viewer.IsAdmin {
		q = q.Where("user_id = ?", viewer.ID)
	}
	if err := q.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if !viewer.IsAdmin {
				return Errf(404, "数据库不存在或无权访问")
			}
			// admin 删无归属行的库:仅删库(口径不变),row 保持零值 → 不删账号
		} else {
			return Errf(500, "查询库归属失败: %v", err)
		}
	}
	if err := s.DropDatabase(ctx, id, name); err != nil {
		return err
	}
	delErr := s.DB.Where("server_id = ? AND name = ?", id, name).Delete(&model.DbDatabase{}).Error
	if row.Username != "" {
		if aerr := s.dbDropAccount(ctx, id, row.Username); aerr != nil {
			return Errf(400, "数据库已删除,但专属账号删除失败: %v", aerr)
		}
	}
	if delErr != nil {
		return Errf(500, "清理库归属记录失败: %v", delErr)
	}
	return nil
}
