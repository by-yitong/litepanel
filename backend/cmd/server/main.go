// LitePanel 轻量服务器管理面板后端入口。
package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"litepanel/internal/api"
	"litepanel/internal/cli"
	"litepanel/internal/config"
	"litepanel/internal/service"
	"litepanel/internal/web"
)

func main() {
	// 带子命令(site/app/docker/cron/apply/deploy/task/mcp/help 等)走 CLI/MCP,
	// 经 HTTP API 调面板;无参数保持原面板服务启动行为不变。
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
	}
	cfg := config.Load()
	// 磁盘未提供前端目录且二进制内嵌了前端时,释放到 <DataDir>/web-dist 并托管
	// (优先级:环境变量 LITEPANEL_DIST > 磁盘 ../frontend/dist > 内嵌)。
	if cfg.Dist == "" && web.Available() {
		dir := filepath.Join(cfg.DataDir, "web-dist")
		if n, err := web.Extract(dir); err != nil {
			log.Printf("[litepanel] 释放内嵌前端失败:%v", err)
		} else {
			cfg.Dist = dir
			log.Printf("[litepanel] 使用内嵌前端,已释放 %d 个文件到 %s", n, dir)
		}
	}
	db, err := service.OpenDB(cfg.DataDir + "/litepanel.db")
	if err != nil {
		log.Fatalf("[litepanel] 初始化数据库失败: %v", err)
	}
	panel := service.NewPanel(cfg, db)

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		log.Printf("[litepanel] 收到退出信号,停止本地应用进程 ...")
		panel.Shutdown()
		os.Exit(0)
	}()

	router := api.NewRouter(panel)
	addr := ":" + cfg.Port
	log.Printf("[litepanel] v%s 启动完成,数据目录 %s,监听 %s", config.Version, cfg.DataDir, addr)
	if err := http.ListenAndServe(addr, router); err != nil {
		log.Fatalf("[litepanel] 服务启动失败: %v", err)
	}
}
