// PHP 扩展注册表(phpize 在线编译安装,宝塔机制;仅 flavor=source 的 PHP 运行环境)。
// 新增扩展只需在本表追加条目,无需改安装流程代码。
package service

// 扩展安装方式。
const (
	phpExtKindPecl   = "pecl"   // pecl.php.net 源码包,phpize 编译安装
	phpExtKindCopy   = "copy"   // 官方二进制包内拷贝 so(如 ionCube Loader)
	phpExtKindConfig = "config" // PHP 自带扩展,仅需写 ini 启用(如 opcache)
)

// phpExtSysDeps 系统依赖清单(按包管理器键)。
type phpExtSysDeps struct {
	Apt []string `json:"apt,omitempty"`
	Dnf []string `json:"dnf,omitempty"`
}

// phpExtDef 注册表条目。
type phpExtDef struct {
	Name        string            // 扩展名(php -m 模块名;同时是默认 so 名)
	Type        string            // 展示分类(缓存器/调试器/...)
	Desc        string            // 一句话说明
	Kind        string            // pecl | copy | config
	PeclPkg     string            // pecl 包名(Kind=pecl;空 = 同 Name)
	ExtVersions map[string]string // PHP 主版本 → 扩展版本,如 "8.2":"6.3.0"(主版本键匹配 rt.Version 前缀)
	SysDeps     phpExtSysDeps     // 系统依赖(安装任务内幂等安装)
	Zend        bool              // true → 写 zend_extension,否则 extension
	SoName      string            // so 文件名(不含 .so;空 = 同 Name)
}

// soName so 文件名(不含 .so)。
func (d *phpExtDef) soName() string {
	if d.SoName != "" {
		return d.SoName
	}
	return d.Name
}

// peclPkg pecl 包名。
func (d *phpExtDef) peclPkg() string {
	if d.PeclPkg != "" {
		return d.PeclPkg
	}
	return d.Name
}

// phpExtRegistry 首批扩展注册表。
//
// pecl 扩展版本核对日期:2026-10-18,来源 https://pecl.php.net/rest/r/<pkg>/latest.txt:
// redis 6.3.0 / apcu 5.1.28 / xdebug 3.5.3 / mongodb 2.5.5 / memcached 3.4.0 / imagick 3.8.1。
// 各 PHP 主版本(8.2~8.5)暂取同一最新稳定版;若某主版本编译不兼容,任务日志可见,
// 更新方法:取该分支兼容的最新 release,改 ExtVersions 对应键即可。
// mcrypt 已停止维护且 PHP 7.2 起移除,不收录。
var phpExtRegistry = []phpExtDef{
	{
		Name: "redis", Type: "缓存器", Desc: "PHP Redis 客户端,连接与操作 Redis", Kind: phpExtKindPecl,
		ExtVersions: map[string]string{"8.2": "6.3.0", "8.3": "6.3.0", "8.4": "6.3.0", "8.5": "6.3.0"},
	},
	{
		Name: "apcu", Type: "缓存器", Desc: "用户态键值缓存(APCu)", Kind: phpExtKindPecl,
		ExtVersions: map[string]string{"8.2": "5.1.28", "8.3": "5.1.28", "8.4": "5.1.28", "8.5": "5.1.28"},
	},
	{
		Name: "xdebug", Type: "调试器", Desc: "调试与性能分析扩展", Kind: phpExtKindPecl, Zend: true,
		ExtVersions: map[string]string{"8.2": "3.5.3", "8.3": "3.5.3", "8.4": "3.5.3", "8.5": "3.5.3"},
	},
	{
		Name: "mongodb", Type: "数据库", Desc: "MongoDB 官方驱动", Kind: phpExtKindPecl,
		ExtVersions: map[string]string{"8.2": "2.5.5", "8.3": "2.5.5", "8.4": "2.5.5", "8.5": "2.5.5"},
	},
	{
		Name: "memcached", Type: "缓存器", Desc: "Memcached 客户端(基于 libmemcached)", Kind: phpExtKindPecl,
		ExtVersions: map[string]string{"8.2": "3.4.0", "8.3": "3.4.0", "8.4": "3.4.0", "8.5": "3.4.0"},
		SysDeps:     phpExtSysDeps{Apt: []string{"libmemcached-dev"}, Dnf: []string{"libmemcached-devel"}},
	},
	{
		Name: "imagick", Type: "图像处理", Desc: "ImageMagick 图像处理扩展", Kind: phpExtKindPecl,
		ExtVersions: map[string]string{"8.2": "3.8.1", "8.3": "3.8.1", "8.4": "3.8.1", "8.5": "3.8.1"},
		SysDeps:     phpExtSysDeps{Apt: []string{"libmagickwand-dev"}, Dnf: []string{"ImageMagick-devel"}},
	},
	{
		Name: "opcache", Type: "性能", Desc: "字节码缓存(PHP 内置,启用即用)", Kind: phpExtKindConfig, Zend: true,
	},
	{
		Name: "ioncube", Type: "加解密", Desc: "ionCube Loader(运行 ionCube 加密代码)", Kind: phpExtKindCopy, Zend: true,
	},
}

// phpExtDefByName 按名查注册表,不存在返回 nil。
func phpExtDefByName(name string) *phpExtDef {
	for i := range phpExtRegistry {
		if phpExtRegistry[i].Name == name {
			return &phpExtRegistry[i]
		}
	}
	return nil
}
