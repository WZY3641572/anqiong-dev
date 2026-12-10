package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"anqiong/internal/ai"
	"anqiong/internal/api"
	"anqiong/internal/autopilot"
	"anqiong/internal/competition"
	"anqiong/internal/config"
	"anqiong/internal/engine"
	"anqiong/internal/events"
	"anqiong/internal/lab"
	"anqiong/internal/store"
)

var (
	version   = "3.4.0"
	buildTime = "2026-12-10"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "autopilot" {
		runAutopilot(os.Args[2:])
		return
	}
	addr := flag.String("addr", "", "监听地址，例如 0.0.0.0:8787")
	dataDir := flag.String("data", "", "数据目录")
	showVersion := flag.Bool("version", false, "显示版本")
	flag.Parse()
	if *showVersion {
		fmt.Printf("anqiong %s (%s)\n", version, buildTime)
		return
	}
	if *addr != "" {
		os.Setenv("ANQIONG_BIND", *addr)
	}
	if *dataDir != "" {
		os.Setenv("ANQIONG_DATA_DIR", *dataDir)
	}
	cfg, err := config.Load(version, buildTime)
	if err != nil {
		log.Fatalf("初始化配置失败: %v", err)
	}
	st, err := store.Open(cfg.DataDir, cfg.DBPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	hub := events.NewHub()
	engine.Version = version
	eng := engine.NewManager(cfg, st, hub)
	aiRunner := ai.NewRunner(cfg, st, hub)
	eng.SetAI(aiRunner)
	eng.Recover()
	labMgr := lab.NewManager(cfg, st)
	if err := labMgr.Ensure(); err != nil {
		log.Printf("靶场编排初始化失败: %v", err)
	}
	srv := api.NewServer(cfg, st, hub, eng, labMgr, aiRunner)

	handler := srv.Handler()
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", cfg.Addr, err)
	}
	printBanner(cfg, st.CountUsers() == 0)
	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP 服务异常: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("正在关闭黯穹平台...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func runAutopilot(args []string) {
	fs := flag.NewFlagSet("autopilot", flag.ExitOnError)
	taskFile := fs.String("task-file", "", "无头任务 JSON（赛事、题目、VPN、预算）")
	dataDir := fs.String("data", "", "数据目录，默认 ANQIONG_DATA_DIR 或 data")
	showVersion := fs.Bool("version", false, "显示版本")
	_ = fs.Parse(args)
	if *showVersion {
		fmt.Printf("anqiong %s (%s)\n", version, buildTime)
		return
	}
	if strings.TrimSpace(*taskFile) == "" {
		log.Fatal("autopilot 需要 --task-file")
	}
	if *dataDir != "" {
		os.Setenv("ANQIONG_DATA_DIR", *dataDir)
	}
	cfg, err := config.Load(version, buildTime)
	if err != nil {
		log.Fatalf("初始化配置失败: %v", err)
	}
	st, err := store.Open(cfg.DataDir, cfg.DBPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()
	hub := events.NewHub()
	engine.Version = version
	eng := engine.NewManager(cfg, st, hub)
	aiRunner := ai.NewRunner(cfg, st, hub)
	eng.SetAI(aiRunner)
	comp := competition.NewManager(st, cfg.DataDir)
	st.ResetRunningVPNStatuses()
	aiRunner.SetFlagSubmitter(comp)
	eng.Recover()

	spec, err := autopilot.LoadSpec(*taskFile)
	if err != nil {
		log.Fatalf("读取任务文件失败: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	runner := autopilot.New(cfg, st, hub, eng, comp, aiRunner)
	if err := runner.Run(ctx, spec, func(format string, args ...any) {
		fmt.Printf(format+"\n", args...)
	}); err != nil {
		log.Fatalf("autopilot 失败: %v", err)
	}
}

func printBanner(cfg *config.Config, needsSetup bool) {
	shown := cfg.Addr
	if strings.HasPrefix(shown, "0.0.0.0:") {
		shown = "127.0.0.1:" + strings.TrimPrefix(shown, "0.0.0.0:")
	}
	fmt.Println()
	fmt.Println("  ███████╗██╗  ██╗██╗   ██╗██╗      ██████╗ ███╗   ██╗ ██████╗")
	fmt.Println("  ╚══███╔╝██║  ██║██║   ██║██║     ██╔═══██╗████╗  ██║██╔════╝")
	fmt.Println("    ███╔╝ ███████║██║   ██║██║     ██║   ██║██╔██╗ ██║██║  ███╗")
	fmt.Println("   ███╔╝  ██╔══██║██║   ██║██║     ██║   ██║██║╚██╗██║██║   ██║")
	fmt.Println("  ███████╗██║  ██║╚██████╔╝███████╗╚██████╔╝██║ ╚████║╚██████╔╝")
	fmt.Println("  ╚══════╝╚═╝  ╚═╝ ╚═════╝ ╚══════╝ ╚═════╝ ╚═╝  ╚═══╝ ╚═════╝")
	fmt.Printf("\n  黯穹 ANQIONG · 全链自动化渗透作战平台  v%s\n", cfg.Version)
	fmt.Printf("  访问地址: http://%s\n", shown)
	fmt.Printf("  数据目录: %s\n", cfg.DataDir)
	if needsSetup {
		fmt.Println()
		fmt.Println("  ┌──────────────────────────────────────────────────────────────┐")
		fmt.Println("  │ 首次启动，请使用以下初始化令牌创建管理员账号：              │")
		fmt.Printf("  │ %-60s │\n", cfg.SetupToken)
		fmt.Println("  └──────────────────────────────────────────────────────────────┘")
	}
	fmt.Println()
}
