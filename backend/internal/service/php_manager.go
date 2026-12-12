package service

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"litepanel/internal/model"
	"litepanel/internal/utils"
)

// phpManagedMarker 面板管理文件的归属标记(包装脚本注释行与 php.ini 引导行共用):
// /usr/local/bin 条目"是否面板管理"的普通文件判定依据。
const phpManagedMarker = "litepanel-managed"

// usrLocalBinDir 面板对外暴露命令的目录(修复 dataDir/bin 不在 shell PATH 的问题)。
// var 仅为测试可注入临时目录。
var usrLocalBinDir = "/usr/local/bin"

// phpIniBootstrap 非 legacy php 的 php.ini 引导内容(文件缺失时创建,0644)。
const phpIniBootstrap = "; " + phpManagedMarker + " php.ini\n"

// ---------- php.ini 路径与创建 ----------

// phpIniPath 该 php 运行环境的 php.ini 路径:
//   - 7.4(legacy):<InstallPath>/php.ini(安装时已生成);
//   - 其他版本:<InstallPath>/etc/php.ini。
func (s *RuntimeService) phpIniPath(rt *model.Runtime) string {
	if rt.Version == phpLegacyVersion {
		return filepath.Join(rt.InstallPath, "php.ini")
	}
	return filepath.Join(rt.InstallPath, "etc", "php.ini")
}

// PHPIniPath php.ini 路径(API 层组装响应用)。
func (s *RuntimeService) PHPIniPath(rt *model.Runtime) string { return s.phpIniPath(rt) }

// ensurePHPIni 确保 php.ini 落盘:缺失时创建仅含标记行的引导文件(0644)。
// legacy 7.4 正常情况安装即有,文件丢失时同样按引导重建(创建时机:install 完成、
// SetDefault、PUT ini;GET 不创建)。
func (s *RuntimeService) ensurePHPIni(rt *model.Runtime) (string, error) {
	path := s.phpIniPath(rt)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", Errf(500, "创建 php 配置目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(phpIniBootstrap), 0o644); err != nil {
		return "", Errf(500, "创建 php.ini 失败: %v", err)
	}
	return path, nil
}

// ---------- /usr/local/bin 命令行配置 ----------

func (s *RuntimeService) usrLocalBinPath(name string) string {
	return filepath.Join(usrLocalBinDir, name)
}

// isPanelManaged 判断 /usr/local/bin/<name> 是否面板管理:
// 符号链接且指向 DataDir 内路径,或普通文件内容含 litepanel-managed 标记行。
// 不存在 → (false, nil)。
func (s *RuntimeService) isPanelManaged(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return false, err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		return s.linkPointsIntoDataDir(target), nil
	}
	if info.Mode().IsRegular() {
		data, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		return strings.Contains(string(data), phpManagedMarker), nil
	}
	return false, nil
}

// linkPointsIntoDataDir 链接目标是否落在 DataDir 内(DataDir 本身是符号链接时按解析后路径再判一次)。
func (s *RuntimeService) linkPointsIntoDataDir(target string) bool {
	if target == "" {
		return false
	}
	dirs := []string{s.Cfg.DataDir}
	if ev, err := filepath.EvalSymlinks(s.Cfg.DataDir); err == nil && ev != s.Cfg.DataDir {
		dirs = append(dirs, ev)
	}
	for _, dir := range dirs {
		if target == dir || strings.HasPrefix(target, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// installCommandLineCommand 在 /usr/local/bin/<name> 配置到命令行(设为默认时与
// dataDir/bin/<name> 同步提供):
//   - 非 php:符号链接 → rt.BinPath;
//   - php:0755 sh 包装脚本(export PHPRC=<iniPath> 后 exec rt.BinPath)。
//
// 已存在且非面板管理 → 400「<path> 已存在且非面板管理,请手动处理」,不覆盖;
// /usr/local/bin 不可写时错误带路径上下文。
func (s *RuntimeService) installCommandLineCommand(rt *model.Runtime) error {
	target := s.usrLocalBinPath(rt.Name)
	managed, err := s.isPanelManaged(target)
	if err != nil {
		return Errf(500, "检查 %s 失败: %v", target, err)
	}
	if !managed {
		if _, serr := os.Lstat(target); serr == nil {
			return Errf(400, "%s 已存在且非面板管理,请手动处理", target)
		} else if !os.IsNotExist(serr) {
			return Errf(500, "检查 %s 失败: %v", target, serr)
		}
	}
	_ = os.Remove(target) // 清掉面板管理的残留(符号链接/旧包装)再重建
	if rt.Name == "php" {
		iniPath, ierr := s.ensurePHPIni(rt)
		if ierr != nil {
			return ierr
		}
		content := fmt.Sprintf("#!/bin/sh\n# %s\nexport PHPRC=%q\nexec %q \"$@\"\n", phpManagedMarker, iniPath, rt.BinPath)
		if werr := os.WriteFile(target, []byte(content), 0o755); werr != nil {
			return Errf(500, "写入 %s 失败: %v(目录可能不可写)", target, werr)
		}
		return nil
	}
	if lerr := os.Symlink(rt.BinPath, target); lerr != nil {
		return Errf(500, "创建符号链接 %s 失败: %v(目录可能不可写)", target, lerr)
	}
	return nil
}

// removeCommandLineCommand 从命令行移除 /usr/local/bin/<name>:仅删除面板管理的条目
// (不存在视为成功;非面板管理的保留不动)。
func (s *RuntimeService) removeCommandLineCommand(name string) error {
	target := s.usrLocalBinPath(name)
	managed, err := s.isPanelManaged(target)
	if err != nil {
		return Errf(500, "检查 %s 失败: %v", target, err)
	}
	if !managed {
		return nil
	}
	if rerr := os.Remove(target); rerr != nil && !os.IsNotExist(rerr) {
		return Errf(500, "删除 %s 失败: %v", target, rerr)
	}
	return nil
}

// RecoverShellCommands 面板启动对账:为每个 ready 且 is_default 的运行环境重建
// /usr/local/bin 命令,兜住「设默认早于本功能」的存量部署(升级后无需重新设默认)。
// 失败仅记日志不阻塞启动(如 /usr/local/bin 有同名非面板管理文件)。
func (s *RuntimeService) RecoverShellCommands() {
	var rts []model.Runtime
	if err := s.DB.Where("status = ? AND is_default = ?", model.RuntimeStatusReady, true).Find(&rts).Error; err != nil {
		log.Printf("[litepanel] 恢复命令行命令查询失败: %v", err)
		return
	}
	for i := range rts {
		rt := &rts[i]
		if rt.BinPath == "" {
			continue
		}
		if _, err := os.Stat(rt.BinPath); err != nil {
			continue
		}
		if err := s.installCommandLineCommand(rt); err != nil {
			log.Printf("[litepanel] 恢复 %s 命令行命令失败: %v", rt.Name, err)
		}
	}
}

// ---------- php 管理端点服务层 ----------

// PHPRuntime php 管理端点通用校验:不存在 → 404「运行环境不存在」;
// 非 php 或非 ready → 400。
func (s *RuntimeService) PHPRuntime(id uint) (*model.Runtime, error) {
	rt, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if rt.Name != "php" || rt.Status != model.RuntimeStatusReady {
		return nil, Errf(400, "仅 ready 状态的 PHP 运行环境支持该操作(当前: %s %s)", rt.Name, rt.Status)
	}
	return rt, nil
}

// runPHPCapture 执行 php 子命令(10s 超时;ini 文件存在时注入 PHPRC),返回 stdout。
func (s *RuntimeService) runPHPCapture(ctx context.Context, rt *model.Runtime, label string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, rt.BinPath, args...)
	if iniPath := s.phpIniPath(rt); iniPath != "" {
		if _, err := os.Stat(iniPath); err == nil {
			cmd.Env = append(os.Environ(), "PHPRC="+iniPath)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		return "", Errf(500, "%s 失败: %v %s", label, err, detail)
	}
	return stdout.String(), nil
}

// PHPModules php -m 已加载模块列表。
func (s *RuntimeService) PHPModules(ctx context.Context, rt *model.Runtime) ([]string, error) {
	raw, err := s.runPHPCapture(ctx, rt, "php -m", "-m")
	if err != nil {
		return nil, err
	}
	return filterPHPModules(raw), nil
}

// filterPHPModules 按行拆分,过滤空行与以 [ 开头的分节头行。
func filterPHPModules(raw string) []string {
	lines := strings.Split(raw, "\n")
	modules := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		modules = append(modules, line)
	}
	return modules
}

// PHPInfoRaw php -i 原文。
func (s *RuntimeService) PHPInfoRaw(ctx context.Context, rt *model.Runtime) (string, error) {
	return s.runPHPCapture(ctx, rt, "php -i", "-i")
}

// PHPIniSections php.ini 结构化 sections。GET 响应里 nil 指针 → null(键缺失);
// 同一组子对象类型复用于 PUT 请求解码(子对象与键均可选,omitted 不动)。
type PHPIniSections struct {
	Upload           phpIniUploadSection      `json:"upload"`
	Timeout          phpIniTimeoutSection     `json:"timeout"`
	Performance      phpIniPerformanceSection `json:"performance"`
	Session          phpIniSessionSection     `json:"session"`
	DisableFunctions []string                 `json:"disableFunctions"`
}

type phpIniUploadSection struct {
	UploadMaxFilesize *string `json:"uploadMaxFilesize"`
	PostMaxSize       *string `json:"postMaxSize"`
}

type phpIniTimeoutSection struct {
	MaxExecutionTime     *string `json:"maxExecutionTime"`
	MaxInputTime         *string `json:"maxInputTime"`
	DefaultSocketTimeout *string `json:"defaultSocketTimeout"`
}

type phpIniPerformanceSection struct {
	MemoryLimit                  *string `json:"memoryLimit"`
	OpcacheEnable                *string `json:"opcacheEnable"`
	OpcacheMemoryConsumption     *string `json:"opcacheMemoryConsumption"`
	OpcacheInternedStringsBuffer *string `json:"opcacheInternedStringsBuffer"`
	OpcacheMaxAcceleratedFiles   *string `json:"opcacheMaxAcceleratedFiles"`
}

type phpIniSessionSection struct {
	SaveHandler   *string `json:"saveHandler"`
	SavePath      *string `json:"savePath"`
	GcMaxLifetime *string `json:"gcMaxLifetime"`
}

// PHPIniSectionsUpdate PUT /php/ini/sections 请求体:各子对象可选。
type PHPIniSectionsUpdate struct {
	Upload           *phpIniUploadSection      `json:"upload"`
	Timeout          *phpIniTimeoutSection     `json:"timeout"`
	Performance      *phpIniPerformanceSection `json:"performance"`
	Session          *phpIniSessionSection     `json:"session"`
	DisableFunctions *[]string                 `json:"disableFunctions"`
}

// sections→ini 键映射(契约冻结,写死):
// uploadMaxFilesize→upload_max_filesize 等;disableFunctions→disable_functions(逗号连接无空格)。

var (
	phpIniSizePattern = regexp.MustCompile(`(?i)^\d+([KMG])?$`)
	phpIniIntPattern  = regexp.MustCompile(`^\d+$`)
	phpIniFuncPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// validatePHPIniSectionsUpdate 校验 PUT sections 各字段,失败 → 400 带字段名。
// 空串为合法值,语义是「删除该键,回退 PHP 内置默认」。
func validatePHPIniSectionsUpdate(upd *PHPIniSectionsUpdate) error {
	badSize := func(field, v string) error {
		return Errf(400, "%s 格式非法: %q(须为空或非负整数,可带 K/M/G 后缀)", field, v)
	}
	badInt := func(field, v string) error {
		return Errf(400, "%s 格式非法: %q(须为空或非负整数)", field, v)
	}
	if upd.Upload != nil {
		if upd.Upload.UploadMaxFilesize != nil && *upd.Upload.UploadMaxFilesize != "" && !phpIniSizePattern.MatchString(*upd.Upload.UploadMaxFilesize) {
			return badSize("uploadMaxFilesize", *upd.Upload.UploadMaxFilesize)
		}
		if upd.Upload.PostMaxSize != nil && *upd.Upload.PostMaxSize != "" && !phpIniSizePattern.MatchString(*upd.Upload.PostMaxSize) {
			return badSize("postMaxSize", *upd.Upload.PostMaxSize)
		}
	}
	if upd.Timeout != nil {
		if upd.Timeout.MaxExecutionTime != nil && *upd.Timeout.MaxExecutionTime != "" && !phpIniIntPattern.MatchString(*upd.Timeout.MaxExecutionTime) {
			return badInt("maxExecutionTime", *upd.Timeout.MaxExecutionTime)
		}
		if upd.Timeout.MaxInputTime != nil && *upd.Timeout.MaxInputTime != "" && !phpIniIntPattern.MatchString(*upd.Timeout.MaxInputTime) {
			return badInt("maxInputTime", *upd.Timeout.MaxInputTime)
		}
		if upd.Timeout.DefaultSocketTimeout != nil && *upd.Timeout.DefaultSocketTimeout != "" && !phpIniIntPattern.MatchString(*upd.Timeout.DefaultSocketTimeout) {
			return badInt("defaultSocketTimeout", *upd.Timeout.DefaultSocketTimeout)
		}
	}
	if upd.Performance != nil {
		if upd.Performance.MemoryLimit != nil && *upd.Performance.MemoryLimit != "" && !phpIniSizePattern.MatchString(*upd.Performance.MemoryLimit) {
			return badSize("memoryLimit", *upd.Performance.MemoryLimit)
		}
		if upd.Performance.OpcacheEnable != nil && *upd.Performance.OpcacheEnable != "0" && *upd.Performance.OpcacheEnable != "1" && *upd.Performance.OpcacheEnable != "" {
			return Errf(400, "opcacheEnable 取值非法: %q(仅允许空、0 或 1)", *upd.Performance.OpcacheEnable)
		}
		if upd.Performance.OpcacheMemoryConsumption != nil && *upd.Performance.OpcacheMemoryConsumption != "" && !phpIniIntPattern.MatchString(*upd.Performance.OpcacheMemoryConsumption) {
			return badInt("opcacheMemoryConsumption", *upd.Performance.OpcacheMemoryConsumption)
		}
		if upd.Performance.OpcacheInternedStringsBuffer != nil && *upd.Performance.OpcacheInternedStringsBuffer != "" && !phpIniIntPattern.MatchString(*upd.Performance.OpcacheInternedStringsBuffer) {
			return badInt("opcacheInternedStringsBuffer", *upd.Performance.OpcacheInternedStringsBuffer)
		}
		if upd.Performance.OpcacheMaxAcceleratedFiles != nil && *upd.Performance.OpcacheMaxAcceleratedFiles != "" && !phpIniIntPattern.MatchString(*upd.Performance.OpcacheMaxAcceleratedFiles) {
			return badInt("opcacheMaxAcceleratedFiles", *upd.Performance.OpcacheMaxAcceleratedFiles)
		}
	}
	if upd.Session != nil {
		if upd.Session.SaveHandler != nil {
			v := *upd.Session.SaveHandler
			switch {
			case len([]rune(v)) > 64:
				return Errf(400, "saveHandler 长度超限: %d(上限 64 字符)", len([]rune(v)))
			case strings.IndexFunc(v, unicode.IsSpace) >= 0:
				return Errf(400, "saveHandler 不能包含空白字符: %q", v)
			}
		}
		if upd.Session.SavePath != nil && strings.ContainsAny(*upd.Session.SavePath, "\n\r") {
			return Errf(400, "savePath 不允许包含换行符")
		}
		if upd.Session.GcMaxLifetime != nil && *upd.Session.GcMaxLifetime != "" && !phpIniIntPattern.MatchString(*upd.Session.GcMaxLifetime) {
			return badInt("gcMaxLifetime", *upd.Session.GcMaxLifetime)
		}
	}
	if upd.DisableFunctions != nil {
		for i, fn := range *upd.DisableFunctions {
			if !phpIniFuncPattern.MatchString(fn) {
				return Errf(400, "disableFunctions[%d] 非法函数名: %q(须匹配 ^[A-Za-z_][A-Za-z0-9_]*$)", i, fn)
			}
		}
	}
	return nil
}

// UpdatePHPIniSections 结构化更新 php.ini:逐键 upsert(omitted 键不动),文件缺失先创建;
// 成功后按需重启 php-fpm。返回是否触发重启。
func (s *RuntimeService) UpdatePHPIniSections(rt *model.Runtime, upd *PHPIniSectionsUpdate) (bool, error) {
	if err := validatePHPIniSectionsUpdate(upd); err != nil {
		return false, err
	}
	iniPath, err := s.ensurePHPIni(rt)
	if err != nil {
		return false, err
	}
	upsert := func(iniKey, value string) error {
		if err := utils.IniUpsert(iniPath, iniKey, value); err != nil {
			return Errf(500, "写入 %s 失败: %v", iniPath, err)
		}
		return nil
	}
	// apply 空串 = 删除该键,回退 PHP 内置默认
	apply := func(iniKey string, value *string) error {
		if *value == "" {
			if err := utils.IniRemove(iniPath, iniKey); err != nil {
				return Errf(500, "写入 %s 失败: %v", iniPath, err)
			}
			return nil
		}
		return upsert(iniKey, *value)
	}
	if upd.Upload != nil {
		if upd.Upload.UploadMaxFilesize != nil {
			if err := apply("upload_max_filesize", upd.Upload.UploadMaxFilesize); err != nil {
				return false, err
			}
		}
		if upd.Upload.PostMaxSize != nil {
			if err := apply("post_max_size", upd.Upload.PostMaxSize); err != nil {
				return false, err
			}
		}
	}
	if upd.Timeout != nil {
		if upd.Timeout.MaxExecutionTime != nil {
			if err := apply("max_execution_time", upd.Timeout.MaxExecutionTime); err != nil {
				return false, err
			}
		}
		if upd.Timeout.MaxInputTime != nil {
			if err := apply("max_input_time", upd.Timeout.MaxInputTime); err != nil {
				return false, err
			}
		}
		if upd.Timeout.DefaultSocketTimeout != nil {
			if err := apply("default_socket_timeout", upd.Timeout.DefaultSocketTimeout); err != nil {
				return false, err
			}
		}
	}
	if upd.Performance != nil {
		if upd.Performance.MemoryLimit != nil {
			if err := apply("memory_limit", upd.Performance.MemoryLimit); err != nil {
				return false, err
			}
		}
		if upd.Performance.OpcacheEnable != nil {
			if err := apply("opcache.enable", upd.Performance.OpcacheEnable); err != nil {
				return false, err
			}
		}
		if upd.Performance.OpcacheMemoryConsumption != nil {
			if err := apply("opcache.memory_consumption", upd.Performance.OpcacheMemoryConsumption); err != nil {
				return false, err
			}
		}
		if upd.Performance.OpcacheInternedStringsBuffer != nil {
			if err := apply("opcache.interned_strings_buffer", upd.Performance.OpcacheInternedStringsBuffer); err != nil {
				return false, err
			}
		}
		if upd.Performance.OpcacheMaxAcceleratedFiles != nil {
			if err := apply("opcache.max_accelerated_files", upd.Performance.OpcacheMaxAcceleratedFiles); err != nil {
				return false, err
			}
		}
	}
	if upd.Session != nil {
		if upd.Session.SaveHandler != nil {
			if err := apply("session.save_handler", upd.Session.SaveHandler); err != nil {
				return false, err
			}
		}
		if upd.Session.SavePath != nil {
			if err := apply("session.save_path", upd.Session.SavePath); err != nil {
				return false, err
			}
		}
		if upd.Session.GcMaxLifetime != nil {
			if err := apply("session.gc_maxlifetime", upd.Session.GcMaxLifetime); err != nil {
				return false, err
			}
		}
	}
	if upd.DisableFunctions != nil {
		if len(*upd.DisableFunctions) == 0 {
			if err := utils.IniRemove(iniPath, "disable_functions"); err != nil {
				return false, Errf(500, "写入 %s 失败: %v", iniPath, err)
			}
		} else if err := upsert("disable_functions", strings.Join(*upd.DisableFunctions, ",")); err != nil {
			return false, err
		}
	}
	return s.restartFPMForRuntime(rt)
}

// UpdatePHPIniRaw 原样整文件写入 php.ini(≤512KB 由 API 层校验;文件缺失先建目录),
// 成功后按需重启 php-fpm。返回是否触发重启。
func (s *RuntimeService) UpdatePHPIniRaw(rt *model.Runtime, raw string) (bool, error) {
	iniPath := s.phpIniPath(rt)
	if err := os.MkdirAll(filepath.Dir(iniPath), 0o755); err != nil {
		return false, Errf(500, "创建 php 配置目录失败: %v", err)
	}
	if err := os.WriteFile(iniPath, []byte(raw), 0o644); err != nil {
		return false, Errf(500, "写入 %s 失败: %v", iniPath, err)
	}
	return s.restartFPMForRuntime(rt)
}

// restartFPMForRuntime php.ini/扩展变更后的 fpm 联动(v0.16 多实例):该 runtime
// 的 major.minor 对应实例运行中 → 只重启该实例;未运行 → 不动作。返回是否重启。
// 重启失败向上报错(配置已落盘,但 fpm 未恢复运行的事实必须暴露)。
func (s *RuntimeService) restartFPMForRuntime(rt *model.Runtime) (bool, error) {
	if s.PHPFPM == nil {
		return false, nil
	}
	minor := MajorMinor(rt.Version)
	if !s.PHPFPM.IsRunning(minor) {
		return false, nil
	}
	if err := s.PHPFPM.Operate(minor, "restart"); err != nil {
		return false, Errf(500, "配置已更新,但重启 php-fpm 失败: %v", err)
	}
	return true, nil
}

// PHPIniFile GET /php/ini 响应(GET 不落盘:文件缺失时 exists=false、raw 空、sections 各值 null)。
type PHPIniFile struct {
	Path     string         `json:"path"`
	Exists   bool           `json:"exists"`
	Raw      string         `json:"raw"`
	Sections PHPIniSections `json:"sections"`
}

// PHPIni 读取 php.ini 与结构化 sections。
func (s *RuntimeService) PHPIni(rt *model.Runtime) (*PHPIniFile, error) {
	iniPath := s.phpIniPath(rt)
	file := &PHPIniFile{Path: iniPath, Sections: PHPIniSections{DisableFunctions: []string{}}}
	raw, err := os.ReadFile(iniPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, Errf(500, "读取 %s 失败: %v", iniPath, err)
		}
		return file, nil
	}
	file.Exists = true
	file.Raw = string(raw)
	file.Sections = parsePHPIniSections(file.Raw)
	return file, nil
}

// parsePHPIniSections 从 ini 文本抽取固定 sections;键缺失 → null,disableFunctions 缺失 → []。
func parsePHPIniSections(raw string) PHPIniSections {
	values := utils.ParseIniValues(raw)
	get := func(key string) *string {
		if v, ok := values[key]; ok {
			cp := v
			return &cp
		}
		return nil
	}
	var sections PHPIniSections
	sections.Upload.UploadMaxFilesize = get("upload_max_filesize")
	sections.Upload.PostMaxSize = get("post_max_size")
	sections.Timeout.MaxExecutionTime = get("max_execution_time")
	sections.Timeout.MaxInputTime = get("max_input_time")
	sections.Timeout.DefaultSocketTimeout = get("default_socket_timeout")
	sections.Performance.MemoryLimit = get("memory_limit")
	sections.Performance.OpcacheEnable = get("opcache.enable")
	sections.Performance.OpcacheMemoryConsumption = get("opcache.memory_consumption")
	sections.Performance.OpcacheInternedStringsBuffer = get("opcache.interned_strings_buffer")
	sections.Performance.OpcacheMaxAcceleratedFiles = get("opcache.max_accelerated_files")
	sections.Session.SaveHandler = get("session.save_handler")
	sections.Session.SavePath = get("session.save_path")
	sections.Session.GcMaxLifetime = get("session.gc_maxlifetime")
	sections.DisableFunctions = []string{}
	if v, ok := values["disable_functions"]; ok {
		sections.DisableFunctions = splitCSV(v)
	}
	return sections
}

// splitCSV 逗号拆分并去掉每项首尾空白与空项。
func splitCSV(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
