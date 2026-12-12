// 软件商店目录动态化管理(管理员):内嵌目录 seed 之外,支持在线增删改目录条目。
// 响应形态与用户侧详情一致(StoreAppDef),AppKey 即用户侧 id;组装/安装语义不变。
package service

import (
	"errors"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// storeAppKeyRe AppKey 白名单:仅小写字母、数字与连字符。
var storeAppKeyRe = regexp.MustCompile(`^[a-z0-9-]+$`)

// StoreAppVersionPayload admin 请求中的单版本定义(结构同用户侧详情的版本模板)。
type StoreAppVersionPayload struct {
	Version string
	Image   string
	Ports   []model.PortMapping
	Env     []model.StoreEnvDef
	Volumes []model.VolumeMapping
	Command string
}

// StoreAppPayload admin 创建/更新目录条目的载荷(appKey 仅创建时由路径/请求提供)。
type StoreAppPayload struct {
	Name        string
	Category    string
	Description string
	Logo        string
	Website     string
	Github      string
	Document    string
	MinConfig   string
	Readme      string
	Versions    []StoreAppVersionPayload
}

// storeValidateAppKey 校验 AppKey:非空、仅 [a-z0-9-]、≤64 字符。
func storeValidateAppKey(appKey string) error {
	if appKey == "" {
		return Errf(400, "appKey 不能为空")
	}
	if len(appKey) > 64 {
		return Errf(400, "appKey 不能超过 64 字符")
	}
	if !storeAppKeyRe.MatchString(appKey) {
		return Errf(400, "appKey 仅允许小写字母、数字与连字符: %s", appKey)
	}
	return nil
}

// storeValidateLink URL 类元数据校验:非空时必须以 http:// 或 https:// 开头。
func storeValidateLink(field, value string) error {
	if value == "" {
		return nil
	}
	if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
		return Errf(400, "%s 必须以 http:// 或 https:// 开头", field)
	}
	return nil
}

// storeValidatePayload 校验载荷:name 非空、每个版本 version/image 非空、端口 1-65535 与
// tcp/udp 协议(复用 storeValidatePorts,顺带把空协议归一化为 tcp)、版本号不重复;
// website/github/document 非空时必须 http(s):// 开头,minConfig ≤191 字符。
func storeValidatePayload(p StoreAppPayload) error {
	if strings.TrimSpace(p.Name) == "" {
		return Errf(400, "应用名称不能为空")
	}
	for _, link := range []struct{ field, value string }{
		{"website", p.Website},
		{"github", p.Github},
		{"document", p.Document},
	} {
		if err := storeValidateLink(link.field, link.value); err != nil {
			return err
		}
	}
	if len([]rune(p.MinConfig)) > 191 {
		return Errf(400, "minConfig 不能超过 191 字符")
	}
	if len(p.Versions) == 0 {
		return Errf(400, "至少需要一个版本定义")
	}
	seen := map[string]bool{}
	for i := range p.Versions {
		v := &p.Versions[i]
		if strings.TrimSpace(v.Version) == "" {
			return Errf(400, "版本号不能为空")
		}
		if seen[v.Version] {
			return Errf(400, "版本号重复: %s", v.Version)
		}
		seen[v.Version] = true
		if strings.TrimSpace(v.Image) == "" {
			return Errf(400, "版本 %s 缺少镜像", v.Version)
		}
		validated, err := storeValidatePorts(v.Ports)
		if err != nil {
			return err
		}
		v.Ports = validated
		for _, e := range v.Env {
			if e.Name == "" {
				return Errf(400, "版本 %s 存在空环境变量名", v.Version)
			}
		}
	}
	return nil
}

// storeVersionRowsFromPayload 载荷 → 子表行。
func storeVersionRowsFromPayload(p StoreAppPayload) []model.StoreAppVersion {
	rows := make([]model.StoreAppVersion, 0, len(p.Versions))
	for i := range p.Versions {
		v := &p.Versions[i]
		rows = append(rows, model.StoreAppVersion{
			Version: v.Version,
			Image:   v.Image,
			Ports:   v.Ports,
			Env:     v.Env,
			Volumes: v.Volumes,
			Command: v.Command,
		})
	}
	return rows
}

// storeFindRow 按 AppKey 取目录行(含版本),不存在返回 404。
func (s *StoreService) storeFindRow(appKey string) (*model.StoreApp, error) {
	var row model.StoreApp
	err := s.DB.Preload("Versions").Where("app_key = ?", appKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Errf(404, "目录中不存在应用: %s", appKey)
	}
	if err != nil {
		return nil, Errf(500, "查询目录应用失败: %v", err)
	}
	return &row, nil
}

// AdminList 全量目录列表(含版本明细),字段同用户侧详情,按插入序返回。
func (s *StoreService) AdminList() ([]*StoreAppDef, error) {
	var rows []model.StoreApp
	if err := s.DB.Preload("Versions").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, Errf(500, "查询目录应用失败: %v", err)
	}
	defs := make([]*StoreAppDef, 0, len(rows))
	for i := range rows {
		defs = append(defs, storeDefFromRow(&rows[i]))
	}
	return defs, nil
}

// AdminCreate 新增目录条目(Source=manual);AppKey 重复 → 409。
func (s *StoreService) AdminCreate(appKey string, p StoreAppPayload) (*StoreAppDef, error) {
	if err := storeValidateAppKey(appKey); err != nil {
		return nil, err
	}
	if err := storeValidatePayload(p); err != nil {
		return nil, err
	}
	var dup int64
	if err := s.DB.Model(&model.StoreApp{}).Where("app_key = ?", appKey).Count(&dup).Error; err != nil {
		return nil, Errf(500, "查询目录应用失败: %v", err)
	}
	if dup > 0 {
		return nil, Errf(409, "应用标识已存在: %s", appKey)
	}
	row := model.StoreApp{
		AppKey:      appKey,
		Name:        p.Name,
		Category:    p.Category,
		Description: p.Description,
		Logo:        p.Logo,
		Website:     p.Website,
		Github:      p.Github,
		Document:    p.Document,
		MinConfig:   p.MinConfig,
		Readme:      p.Readme,
		Source:      model.StoreSourceManual,
		Versions:    storeVersionRowsFromPayload(p),
	}
	if err := s.DB.Create(&row).Error; err != nil {
		return nil, Errf(500, "创建目录应用失败: %v", err)
	}
	return s.Get(appKey)
}

// AdminUpdate 按 AppKey 整体替换目录条目(versions 删旧插新;Source 保留原值;
// builtin 条目同样允许编辑),不存在 → 404。
func (s *StoreService) AdminUpdate(appKey string, p StoreAppPayload) (*StoreAppDef, error) {
	if err := storeValidatePayload(p); err != nil {
		return nil, err
	}
	row, err := s.storeFindRow(appKey)
	if err != nil {
		return nil, err
	}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		row.Name = p.Name
		row.Category = p.Category
		row.Description = p.Description
		row.Logo = p.Logo
		row.Website = p.Website
		row.Github = p.Github
		row.Document = p.Document
		row.MinConfig = p.MinConfig
		row.Readme = p.Readme
		if err := tx.Model(&model.StoreApp{}).Where("id = ?", row.ID).Updates(map[string]any{
			"name":        row.Name,
			"category":    row.Category,
			"description": row.Description,
			"logo":        row.Logo,
			"website":     row.Website,
			"github":      row.Github,
			"document":    row.Document,
			"min_config":  row.MinConfig,
			"readme":      row.Readme,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("store_app_id = ?", row.ID).Delete(&model.StoreAppVersion{}).Error; err != nil {
			return err
		}
		rows := storeVersionRowsFromPayload(p)
		for i := range rows {
			rows[i].StoreAppID = row.ID
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, Errf(500, "更新目录应用失败: %v", err)
	}
	return s.Get(appKey)
}

// AdminDelete 按 AppKey 删除目录条目;存在已安装实例(store_key 前缀 `<appKey>@`)→ 409,
// 不存在 → 404。
func (s *StoreService) AdminDelete(appKey string) error {
	row, err := s.storeFindRow(appKey)
	if err != nil {
		return err
	}
	// AppKey 仅 [a-z0-9-],不含 LIKE 通配符,前缀匹配安全
	var installed int64
	if err := s.DB.Model(&model.App{}).Where("store_key LIKE ?", appKey+"@%").Count(&installed).Error; err != nil {
		return Errf(500, "查询已安装应用失败: %v", err)
	}
	if installed > 0 {
		return Errf(409, "应用 %s 存在 %d 个已安装实例,请先卸载后再删除", appKey, installed)
	}
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("store_app_id = ?", row.ID).Delete(&model.StoreAppVersion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.StoreApp{}, row.ID).Error
	})
	if err != nil {
		return Errf(500, "删除目录应用失败: %v", err)
	}
	return nil
}
