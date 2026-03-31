package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"httpoversip/appsupport"
	"httpoversip/hostbuilder"
)

func main() {
	configPath := flag.String("config", "", "bootstrap 配置文件路径；默认读取程序所在目录 bootstrap.json")
	logFile := flag.String("log-file", "", "日志文件路径；默认写入程序所在目录 logs/")
	flag.Parse()

	resolvedConfigPath, err := appsupport.ResolveConfigPath(*configPath, "bootstrap.json")
	if err != nil {
		log.Fatalf("resolve config: %v", err)
	}
	resolvedLogFile := *logFile
	if resolvedLogFile == "" {
		resolvedLogFile = appsupport.DefaultLogFile("httpoversip", appsupport.RoleTagFromPath(resolvedConfigPath))
	}
	writer, closer, err := appsupport.OpenTeeLogFile(resolvedLogFile, os.Stdout)
	if err != nil {
		log.Fatalf("open log file: %v", err)
	}
	defer closer.Close()
	log.SetOutput(writer)

	cfg, err := hostbuilder.LoadOptionsFromPath(resolvedConfigPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	logger := hostbuilder.NewLoggerWithWriter(cfg.LogLevel, writer)
	runtime, err := hostbuilder.NewBuilder(cfg).WithLogger(logger).Build()
	if err != nil {
		log.Fatalf("build runtime: %v", err)
	}

	runtimeCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := runtime.Start(runtimeCtx); err != nil {
		log.Fatalf("start runtime: %v", err)
	}
	runtime.Logger.Info("httpoversip bootstrap ready", "build_version", hostbuilder.BuildVersion, "config", resolvedConfigPath, "log_file", resolvedLogFile, "biz_api", cfg.BizAPIListen, "ops_api", cfg.OpsAPIListen, "channel_network", cfg.Channel.Network)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	shutdownReason := ""
	select {
	case sig := <-sigCh:
		shutdownReason = sig.String()
		runtime.Logger.Info("shutdown signal received", "signal", shutdownReason)
		cancel()
	case err, ok := <-runtime.Errors():
		if ok && err != nil {
			shutdownReason = "runtime_error"
			runtime.Logger.Error("runtime terminated by component failure", "error", err)
			cancel()
		}
	}
	grace := cfg.Runtime.ShutdownGracePeriod
	if grace <= 0 {
		grace = 5 * time.Second
	}
	runtime.Logger.Info("runtime graceful shutdown starting", "reason", shutdownReason, "grace_ms", grace.Milliseconds())
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), grace)
	defer shutdownCancel()
	if err := runtime.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("shutdown runtime: %v", err)
	}
	runtime.Logger.Info("runtime graceful shutdown completed", "reason", shutdownReason)
}
