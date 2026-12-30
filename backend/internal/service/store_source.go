// 应用源管理(管理员):配置 1Panel 格式应用商店 git 仓库,面板拉取并转换入库。
// 同步走任务中心异步执行(任务类型 store_sync),完成时回写 StoreSource 的
// status/message/imported/skipped/lastSyncAt;已导入条目(Source=import)下次同步整体替换。
package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// storeSourceBranchRe 分支名白名单(防以 - 开头的参数被 git 当选项解析)。
var storeSourceBranchRe = regexp.MustCompile(`^[A-Za-z0-9._/][A-Za-z0-9._/-]{0,63}$`)

// storeSyncMessageMax 同步失败 message 中携带 git 输出的最大长度。
const storeSyncMessageMax = 400

// StoreSourceService 应用源服务:源 CRUD + 异步同步(git 拉取 → 转换 → upsert 目录)。
type StoreSourceService struct {
	DB    *gorm.DB
	Tasks *TaskManager
	Cfg   *config.Config
}

// NewStoreSourceService 装配应用源服务。
func NewStoreSourceService(db *gorm.DB, tm *TaskManager, cfg *config.Config) *StoreSourceService {
	return &StoreSourceService{DB: db, Tasks: tm, Cfg: cfg}
}

// RecoverInterrupted 启动恢复:同步中被面板重启打断的源(status=syncing)回正为
// error,避免前端把"同步中"当成进行态而永久禁用操作按钮。
func (s *StoreSourceService) RecoverInterrupted() {
	res := s.DB.Model(&model.StoreSource{}).
		Where("status = ?", model.StoreSourceStatusSyncing).
		Updates(map[string]any{
			"status":  model.StoreSourceStatusError,
			"message": "同步被面板重启中断,请重新同步",
		})
	if res.Error != nil {
		log.Printf("[litepanel] 回正中断的应用源状态失败: %v", res.Error)
	} else if res.RowsAffected > 0 {
		log.Printf("[litepanel] 已回正 %d 个中断同步的应用源", res.RowsAffected)
	}
}

// AdminList 全量应用源列表(按 id 升序)。
func (s *StoreSourceService) AdminList() ([]model.StoreSource, error) {
	var rows []model.StoreSource
	if err := s.DB.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, Errf(500, "查询应用源失败: %v", err)
	}
	return rows, nil
}

// AdminCreate 新增应用源:branch 空默认 main;gitUrl 必须 http(s):// 开头。
func (s *StoreSourceService) AdminCreate(name, gitURL, branch string) (*model.StoreSource, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, Errf(400, "应用源名称不能为空")
	}
	if len([]rune(name)) > 191 {
		return nil, Errf(400, "应用源名称不能超过 191 字符")
	}
	gitURL = strings.TrimSpace(gitURL)
	if !strings.HasPrefix(gitURL, "http://") && !strings.HasPrefix(gitURL, "https://") {
		return nil, Errf(400, "gitUrl 必须以 http:// 或 https:// 开头")
	}
	if len(gitURL) > 255 {
		return nil, Errf(400, "gitUrl 不能超过 255 字符")
	}
	branch = strings.TrimSpace(branch)
	if branch == "" {
		branch = "main"
	}
	if !storeSourceBranchRe.MatchString(branch) {
		return nil, Errf(400, "非法分支名: %s", branch)
	}
	row := model.StoreSource{Name: name, GitURL: gitURL, Branch: branch}
	if err := s.DB.Create(&row).Error; err != nil {
		return nil, Errf(500, "创建应用源失败: %v", err)
	}
	return &row, nil
}

// AdminFind 按 id 查应用源(handler 用于审计快照);不存在或出错返回错误。
func (s *StoreSourceService) AdminFind(id uint) (*model.StoreSource, error) {
	var row model.StoreSource
	if err := s.DB.First(&row, id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// AdminDelete 删除应用源配置;已导入的目录条目保留不动;不存在 → 404。
func (s *StoreSourceService) AdminDelete(id uint) error {
	res := s.DB.Delete(&model.StoreSource{}, id)
	if res.Error != nil {
		return Errf(500, "删除应用源失败: %v", res.Error)
	}
	if res.RowsAffected == 0 {
		return Errf(404, "应用源不存在")
	}
	return nil
}

// AdminSync 触发应用源同步(异步任务):已有同源 pending/running 任务 → 409;不存在 → 404。
// 返回创建的任务;完成时任务体回写源状态与统计。
func (s *StoreSourceService) AdminSync(viewer *Viewer, id uint) (*model.Task, error) {
	var src model.StoreSource
	if err := s.DB.First(&src, id).Error; err != nil {
		return nil, Errf(404, "应用源不存在")
	}
	var running int64
	if err := s.DB.Model(&model.Task{}).
		Where("type = ? AND target_id = ? AND status IN ?",
			model.TaskTypeStoreSync, id, []string{model.TaskStatusPending, model.TaskStatusRunning}).
		Count(&running).Error; err != nil {
		return nil, Errf(500, "查询同步任务失败: %v", err)
	}
	if running > 0 {
		return nil, Errf(409, "该应用源正在同步中")
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeStoreSync, "同步应用源 "+src.Name, "store", &id)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Model(&model.StoreSource{}).Where("id = ?", id).
		Update("status", model.StoreSourceStatusSyncing).Error; err != nil {
		return nil, Errf(500, "更新应用源状态失败: %v", err)
	}
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.syncRepo(ctx, task.ID, log, &src)
	})
	return task, nil
}

// syncRepo 同步任务体:git 拉取 → 转换 → upsert → 清理 → 回写源状态;
// git/入库失败时任务置 failed,同时源 status=error(message 带输出)。
func (s *StoreSourceService) syncRepo(ctx context.Context, taskID uint, log *TaskLogger, src *model.StoreSource) error {
	imported, skipped, skips, err := s.fetchAndImport(ctx, taskID, log, src)
	finished := time.Now()
	if err != nil {
		log.Logf("同步失败: %v", err)
		s.finishSource(src.ID, model.StoreSourceStatusError, imported, skipped, err.Error(), &finished)
		return err
	}
	message := storeSkipMessage(imported, skipped, skips)
	log.Logf("同步完成: %s", message)
	s.finishSource(src.ID, model.StoreSourceStatusOK, imported, skipped, message, &finished)
	return nil
}

// fetchAndImport 拉取仓库并导入目录,返回(导入数, 跳过数, 跳过明细, 错误)。
func (s *StoreSourceService) fetchAndImport(ctx context.Context, taskID uint, log *TaskLogger, src *model.StoreSource) (int, int, []StoreImportSkip, error) {
	repoDir := filepath.Join(s.Cfg.DataDir, "store", "repos", strconv.Itoa(int(src.ID)))
	log.Logf("拉取仓库 %s(分支 %s)", src.GitURL, src.Branch)
	if err := s.gitFetch(ctx, taskID, log, repoDir, src); err != nil {
		return 0, 0, nil, err
	}
	apps, skips := StoreImportRepo(repoDir)
	imported, allSkips, err := s.applyImport(apps, skips, log)
	return imported, len(allSkips), allSkips, err
}

// githubMirrorPrefixes GitHub 仓库的国内镜像前缀(2026-12-30 十堰服务器实测:
// gh-proxy.com/.org 可达,ghproxy.net/mirror.ghproxy.com 当时超时留作后备,直连最后)。
// 国内服务器直连 github.com 常连接超时(130 秒),镜像链自动兜底,用户不用改源地址。
var githubMirrorPrefixes = []string{
	"https://gh-proxy.com/",
	"https://gh-proxy.org/",
	"https://ghproxy.net/",
	"https://mirror.ghproxy.com/",
}

// storeGitCandidates 生成拉取候选地址:github.com 仓库依次试镜像→直连,其它地址只直连。
// 已是镜像地址(包含 github.com 路径但 host 非 github.com)不重复套镜像。
func storeGitCandidates(gitURL string) []string {
	u, err := url.Parse(gitURL)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return []string{gitURL}
	}
	candidates := make([]string, 0, len(githubMirrorPrefixes)+1)
	for _, prefix := range githubMirrorPrefixes {
		candidates = append(candidates, prefix+gitURL)
	}
	return append(candidates, gitURL)
}

// storeGitEnv git 拉取环境:禁交互式凭据询问(公开仓库不需要,卡住只会拖到超时)。
var storeGitEnv = []string{"GIT_TERMINAL_PROMPT=0"}

// storeGitArgs 低速熔断:速度低于 1KB/s 持续 60 秒即放弃该候选换下一个,
// 避免单个候选连接挂死 130 秒以上;正常慢速下载(百 KB/s 级)不受影响。
var storeGitArgs = []string{"-c", "http.lowSpeedLimit=1024", "-c", "http.lowSpeedTime=60"}

// storeGitAttemptTimeout 单个候选的拉取上限(浅克隆大仓库在慢网下可能数分钟)。
const storeGitAttemptTimeout = 15 * time.Minute

// gitFetch 克隆或更新仓库:已克隆(存在 .git)则 fetch + reset,否则清目录后浅克隆。
// GitHub 源自动依次尝试国内镜像与直连,任一成功即用;全失败返回可读错误。
func (s *StoreSourceService) gitFetch(ctx context.Context, taskID uint, log *TaskLogger, repoDir string, src *model.StoreSource) error {
	candidates := storeGitCandidates(src.GitURL)
	gitDir := filepath.Join(repoDir, ".git")
	cloned := false
	if info, err := os.Stat(gitDir); err == nil && info.IsDir() {
		cloned = true
	}
	var lastBuf *syncOutputBuffer
	for i, candidate := range candidates {
		if len(candidates) > 1 {
			log.Logf("尝试拉取(%d/%d): %s", i+1, len(candidates), candidate)
		}
		buf := &syncOutputBuffer{}
		lastBuf = buf
		attemptCtx, cancel := context.WithTimeout(ctx, storeGitAttemptTimeout)
		var err error
		if cloned {
			err = s.gitFetchExisting(attemptCtx, taskID, log, buf, repoDir, candidate, src.Branch)
		} else {
			_ = os.RemoveAll(repoDir)
			if merr := os.MkdirAll(filepath.Dir(repoDir), 0o755); merr != nil {
				cancel()
				return fmt.Errorf("创建仓库目录失败: %v", merr)
			}
			args := append(append([]string{}, storeGitArgs...),
				"clone", "--depth", "1", "-b", src.Branch, candidate, repoDir)
			err = s.Tasks.Exec(attemptCtx, taskID, io.MultiWriter(log, buf), "", storeGitEnv, "git", args...)
			if err != nil {
				_ = os.RemoveAll(repoDir)
			}
		}
		cancel()
		if err == nil {
			if i > 0 {
				log.Logf("拉取成功(经 %s)", candidate)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Logf("该地址拉取失败%s", buf.tail())
	}
	action := "克隆"
	if cloned {
		action = "更新"
	}
	return storeGitReadableError(action, len(candidates), lastBuf)
}

// gitFetchExisting 已克隆仓库的更新:先把 origin 切到候选地址再 fetch + reset。
func (s *StoreSourceService) gitFetchExisting(ctx context.Context, taskID uint, log *TaskLogger, buf *syncOutputBuffer, repoDir, candidate, branch string) error {
	out := io.MultiWriter(log, buf)
	if err := s.Tasks.Exec(ctx, taskID, out, repoDir, storeGitEnv,
		"git", "remote", "set-url", "origin", candidate); err != nil {
		// 无 origin(手工放的仓库)时补加
		_ = s.Tasks.Exec(ctx, taskID, out, repoDir, storeGitEnv,
			"git", "remote", "add", "origin", candidate)
	}
	args := append(append([]string{}, storeGitArgs...),
		"fetch", "--depth", "1", "origin", branch)
	if err := s.Tasks.Exec(ctx, taskID, out, repoDir, storeGitEnv, "git", args...); err != nil {
		return err
	}
	return s.Tasks.Exec(ctx, taskID, out, repoDir, storeGitEnv,
		"git", "reset", "--hard", "FETCH_HEAD")
}

// storeGitReadableError 把 git 原始报错翻成可读原因(不只甩 exit status),
// 原始输出尾部保留在括号里供排查。
func storeGitReadableError(action string, attempts int, buf *syncOutputBuffer) error {
	raw := ""
	if buf != nil {
		raw = buf.b.String()
	}
	reason := "拉取仓库失败"
	switch {
	case strings.Contains(raw, "Couldn't connect") || strings.Contains(raw, "Failed to connect") ||
		strings.Contains(raw, "Connection timed out") || strings.Contains(raw, "Operation timed out") ||
		strings.Contains(raw, "Could not resolve host") || strings.Contains(raw, "Network is unreachable") ||
		strings.Contains(raw, "low speed") || strings.Contains(raw, "too slow"):
		reason = "连接仓库超时:服务器外网慢或不通"
	case strings.Contains(raw, "Repository not found") || strings.Contains(raw, "not found"):
		reason = "仓库不存在或无权访问,请检查源地址"
	case strings.Contains(raw, "Remote branch") && strings.Contains(raw, "not found"):
		reason = "分支不存在,请检查源的分支设置"
	case strings.Contains(raw, "Authentication failed") || strings.Contains(raw, "could not read Username"):
		reason = "仓库需要登录凭据,应用源仅支持公开仓库"
	}
	tried := ""
	if attempts > 1 {
		tried = fmt.Sprintf(",已自动尝试 %d 个地址(含国内镜像)", attempts)
	}
	detail := ""
	if buf != nil {
		detail = buf.tail()
	}
	return fmt.Errorf("git %s失败:%s%s,请检查服务器网络后点「重试同步」%s", action, reason, tried, detail)
}

// syncOutputBuffer 收集 git 输出(用于失败 message),非并发安全(单任务内顺序执行)。
type syncOutputBuffer struct{ b bytes.Buffer }

func (o *syncOutputBuffer) Write(p []byte) (int, error) { return o.b.Write(p) }

// tail 取输出的尾部片段(压缩换行,≤storeSyncMessageMax 字符)。
func (o *syncOutputBuffer) tail() string {
	text := strings.TrimSpace(o.b.String())
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > storeSyncMessageMax {
		runes = runes[len(runes)-storeSyncMessageMax:]
	}
	out := strings.Join(strings.Fields(string(runes)), " ")
	if out == "" {
		return ""
	}
	return ": " + out
}

// applyImport 转换结果 upsert 入库 + logo 复制 + 清理本次未出现的 import 条目。
// builtin/manual 条目冲突:元数据空列回填后仍计为跳过(管理员想覆盖可先删);
// 清理时存在已安装实例的条目保留。
func (s *StoreSourceService) applyImport(apps []StoreImportApp, repoSkips []StoreImportSkip, log *TaskLogger) (int, []StoreImportSkip, error) {
	skips := append([]StoreImportSkip{}, repoSkips...)
	importedKeys := make(map[string]bool, len(apps))
	for i := range apps {
		item := &apps[i]
		appKey := item.App.AppKey
		var existing model.StoreApp
		err := s.DB.Where("app_key = ?", appKey).First(&existing).Error
		switch {
		case err == nil && existing.Source != model.StoreSourceImport:
			s.storeBackfillMeta(&existing, item, log)
			skips = append(skips, StoreImportSkip{AppKey: appKey,
				Reason: "AppKey 与 " + existing.Source + " 条目冲突,如需覆盖请先删除"})
			log.Logf("跳过 %s: AppKey 与 %s 条目冲突", appKey, existing.Source)
			continue
		case err == nil: // 上次导入的条目:整体替换(删旧版本插新;minConfig 仓库无此数据,不改动)
			err = s.DB.Transaction(func(tx *gorm.DB) error {
				if err := tx.Model(&model.StoreApp{}).Where("id = ?", existing.ID).Updates(map[string]any{
					"name":        item.App.Name,
					"category":    item.App.Category,
					"description": item.App.Description,
					"logo":        item.App.Logo,
					"website":     item.App.Website,
					"github":      item.App.Github,
					"document":    item.App.Document,
					"readme":      item.App.Readme,
				}).Error; err != nil {
					return err
				}
				if err := tx.Where("store_app_id = ?", existing.ID).Delete(&model.StoreAppVersion{}).Error; err != nil {
					return err
				}
				return storeInsertVersions(tx, existing.ID, item.App.Versions)
			})
		case errors.Is(err, gorm.ErrRecordNotFound): // 新条目(GORM 随行创建版本子表)
			row := item.App
			err = s.DB.Create(&row).Error
		default:
			return 0, nil, Errf(500, "查询目录应用失败: %v", err)
		}
		if err != nil {
			return 0, nil, Errf(500, "导入应用 %s 失败: %v", appKey, err)
		}
		importedKeys[appKey] = true
		if item.LogoSrc != "" {
			if cerr := s.copyLogo(item.LogoSrc, appKey); cerr != nil {
				log.Logf("复制 logo 失败 %s: %v(不影响导入)", appKey, cerr)
			}
		}
		log.Logf("导入应用 %s(%d 个版本)", appKey, len(item.App.Versions))
	}

	if err := s.cleanupImports(importedKeys, log); err != nil {
		return len(importedKeys), skips, err
	}
	return len(importedKeys), skips, nil
}

// storeSourceLabels 冲突回填日志里的来源中文名。
var storeSourceLabels = map[string]string{
	model.StoreSourceBuiltin: "内置",
	model.StoreSourceManual:  "手工",
}

// storeBackfillMeta builtin/manual 条目与导入冲突时的空列回填:logo/website/github/document
// 四列中现有值为空且仓库侧有值的,UPDATE 为仓库值(logo 回填时照常 copyLogo 到
// <DataDir>/store/assets/<appKey>.png);任何非空列不覆盖;不改变 Source 与 versions;
// 回填与否都不影响该条目仍计为跳过。
func (s *StoreSourceService) storeBackfillMeta(existing *model.StoreApp, item *StoreImportApp, log *TaskLogger) {
	updates := map[string]any{}
	if existing.Logo == "" && item.App.Logo != "" {
		updates["logo"] = item.App.Logo
	}
	if existing.Website == "" && item.App.Website != "" {
		updates["website"] = item.App.Website
	}
	if existing.Github == "" && item.App.Github != "" {
		updates["github"] = item.App.Github
	}
	if existing.Document == "" && item.App.Document != "" {
		updates["document"] = item.App.Document
	}
	if len(updates) == 0 {
		return
	}
	if err := s.DB.Model(&model.StoreApp{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
		log.Logf("回填 %s 失败: %v", existing.AppKey, err)
		return
	}
	if _, ok := updates["logo"]; ok && item.LogoSrc != "" {
		if err := s.copyLogo(item.LogoSrc, existing.AppKey); err != nil {
			log.Logf("复制 logo 失败 %s: %v(不影响回填)", existing.AppKey, err)
		}
	}
	label := storeSourceLabels[existing.Source]
	if label == "" {
		label = existing.Source
	}
	log.Logf("回填%s应用 %s 的图标/链接", label, existing.AppKey)
}

// storeInsertVersions 批量插入版本子行。
func storeInsertVersions(tx *gorm.DB, appID uint, versions []model.StoreAppVersion) error {
	if len(versions) == 0 {
		return nil
	}
	rows := make([]model.StoreAppVersion, len(versions))
	copy(rows, versions)
	for i := range rows {
		rows[i].ID = 0
		rows[i].StoreAppID = appID
	}
	return tx.Create(&rows).Error
}

// cleanupImports 删除「本次未出现且无已安装实例」的 import 条目;有实例的保留。
func (s *StoreSourceService) cleanupImports(importedKeys map[string]bool, log *TaskLogger) error {
	var stale []model.StoreApp
	if err := s.DB.Where("source = ?", model.StoreSourceImport).Find(&stale).Error; err != nil {
		return Errf(500, "查询导入条目失败: %v", err)
	}
	for i := range stale {
		appKey := stale[i].AppKey
		if importedKeys[appKey] {
			continue
		}
		var installed int64
		// AppKey 仅 [a-z0-9-],不含 LIKE 通配符,前缀匹配安全
		if err := s.DB.Model(&model.App{}).Where("store_key LIKE ?", appKey+"@%").Count(&installed).Error; err != nil {
			return Errf(500, "查询已安装应用失败: %v", err)
		}
		if installed > 0 {
			log.Logf("保留已不在源中的 %s(存在 %d 个已安装实例)", appKey, installed)
			continue
		}
		err := s.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("store_app_id = ?", stale[i].ID).Delete(&model.StoreAppVersion{}).Error; err != nil {
				return err
			}
			return tx.Delete(&model.StoreApp{}, stale[i].ID).Error
		})
		if err != nil {
			return Errf(500, "清理过期导入条目 %s 失败: %v", appKey, err)
		}
		log.Logf("清理过期导入条目 %s", appKey)
	}
	return nil
}

// copyLogo 复制仓库内 logo 到 <DataDir>/store/assets/<appKey>.png(失败仅记日志,不影响导入)。
func (s *StoreSourceService) copyLogo(src, appKey string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.Cfg.DataDir, "store", "assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, appKey+".png"), raw, 0o644)
}

// finishSource 回写源的最近一次同步结果(行不存在时静默,如同步期间被删除)。
func (s *StoreSourceService) finishSource(id uint, status string, imported, skipped int, message string, at *time.Time) {
	if len([]rune(message)) > 1000 {
		message = string([]rune(message)[:1000])
	}
	if err := s.DB.Model(&model.StoreSource{}).Where("id = ?", id).Updates(map[string]any{
		"status":       status,
		"message":      message,
		"imported":     imported,
		"skipped":      skipped,
		"last_sync_at": at,
	}).Error; err != nil {
		log.Printf("[litepanel] 回写应用源同步结果失败 source=%d: %v", id, err)
	}
}
