// v0.5 多用户接线适配层(软件商店)。
// 约束:不改六模块 service 内部逻辑,故在本文件以同包适配函数复用 StoreService 的
// 包内助手,把 viewer 传入 AppService.CreateFor,并按 viewer Scope 重算目录 installed 状态。
// 流程与 StoreService.Install / List 保持一致,若其变更需同步本文件。
package service

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"litepanel/internal/model"
)

// StoreInstallAs 带归属用户的安装:校验/组装/建数据目录/回写 store_key 与 Install 一致,
// 应用归属当前 viewer(经 AppService.CreateFor)。
func (s *StoreService) StoreInstallAs(viewer *Viewer, input StoreInstallInput) (*model.App, *model.Task, error) {
	def, err := s.Get(input.AppID)
	if err != nil {
		return nil, nil, err
	}
	ver, ok := def.Versions[input.Version]
	if !ok {
		return nil, nil, Errf(400, "应用 %s 不存在版本 %s", input.AppID, input.Version)
	}

	spec, err := storeAssembleInstall(def, ver, input.Name, input.Env, input.Ports, s.Cfg.DataDir)
	if err != nil {
		return nil, nil, err
	}

	// 仅对数据目录下的宿主路径建目录;固定系统路径(如 docker.sock)不创建(与 Install 一致)。
	dataRoot := filepath.Clean(s.Cfg.DataDir)
	for _, v := range spec.Volumes {
		host := filepath.Clean(v.Host)
		if host == dataRoot || strings.HasPrefix(host, dataRoot+string(filepath.Separator)) {
			if err := os.MkdirAll(v.Host, 0o755); err != nil {
				return nil, nil, Errf(500, "创建数据目录失败 %s: %v", v.Host, err)
			}
		}
	}

	app, task, err := s.Apps.CreateFor(viewer, *spec)
	if err != nil {
		return nil, nil, err
	}

	// store_key 回写失败降级为日志告警(与 Install 一致:应用已创建,返回失败会诱导重复安装)
	storeKey := input.AppID + "@" + input.Version
	if err := s.DB.Model(&model.App{}).Where("id = ?", app.ID).Update("store_key", storeKey).Error; err != nil {
		log.Printf("[litepanel] 软件商店回写 store_key 失败 app=%d: %v", app.ID, err)
	} else {
		app.StoreKey = storeKey
	}
	return app, task, nil
}

// StoreListAs 带 viewer 的目录列表:admin 返回全量 installed;
// 普通用户 installed 仅按自己名下应用计算(接线层经 viewer Scope 重查)。
func (s *StoreService) StoreListAs(viewer *Viewer) ([]StoreAppSummary, error) {
	summaries, err := s.List()
	if err != nil {
		return nil, err
	}
	if viewer != nil && viewer.IsAdmin {
		return summaries, nil
	}
	uid := uint(0)
	if viewer != nil {
		uid = viewer.ID
	}
	var apps []model.App
	if err := s.DB.Where("user_id = ? AND store_key <> ''", uid).Find(&apps).Error; err != nil {
		return nil, Errf(500, "查询已安装应用失败: %v", err)
	}
	installedByApp := map[string][]StoreInstalledApp{}
	for i := range apps {
		key := apps[i].StoreKey
		idx := strings.Index(key, "@")
		if idx <= 0 {
			continue
		}
		installedByApp[key[:idx]] = append(installedByApp[key[:idx]], StoreInstalledApp{
			AppID:   apps[i].ID,
			Name:    apps[i].Name,
			Version: key[idx+1:],
		})
	}
	for i := range summaries {
		if installed := installedByApp[summaries[i].ID]; installed != nil {
			summaries[i].Installed = installed
		} else {
			summaries[i].Installed = []StoreInstalledApp{}
		}
	}
	return summaries, nil
}
