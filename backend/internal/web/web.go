// Package web 内嵌前端静态资源:部署脚本构建前把 frontend/dist 拷贝到本包 dist/,
// 编译后前端随二进制分发;仓库内 dist/ 只有占位文件(不影响纯后端构建)。
package web

import (
	"embed"
	"io/fs"
	"os"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Available 内嵌资源是否为真实前端产物(存在 dist/index.html;占位仓库态为 false)。
func Available() bool {
	_, err := fs.Stat(distFS, "dist/index.html")
	return err == nil
}

// Extract 把内嵌前端写到 dir(已存在的同名文件覆盖),返回写入的文件数。
// 启动时 cfg.Dist 未命中磁盘目录且内嵌可用,则释放到 <DataDir>/web-dist 供静态托管复用。
func Extract(dir string) (int, error) {
	const prefix = "dist/"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	count := 0
	err := fs.WalkDir(distFS, "dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !strings.HasPrefix(p, prefix) { // 根条目 "dist" 自身
			return nil
		}
		target := dir + "/" + p[len(prefix):]
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := distFS.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}
