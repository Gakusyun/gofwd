package main

import (
	"context"
	"fmt"
	"gofwd/cache"
	"gofwd/config"
	"gofwd/proxy"
	"gofwd/utils"
	"net/http"
	"os"
	"time"
)

const (
	configFile = "./config.yaml"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		printHelp()
		return
	}

	switch args[0] {
	case "serve":
		isDaemon := len(args) > 1 && args[1] == "--daemon"
		startServer(isDaemon)
	case "start":
		startDaemon()
	case "stop":
		stopServer()
	case "restart":
		restartServer()
	case "config":
		generateConfig()
	default:
		printHelp()
	}
}

func printHelp() {
	help := `GitHub API Reverse Proxy Tool

Usage:
  fwd <command> [arguments]

Commands:
  serve     Start server in foreground (logs to console)
  start     Start server in background (logs to file)
  stop      Stop background server
  restart   Restart background server
  config    Generate default config file (config.yaml)

Examples:
  fwd serve          # Run in foreground
  fwd start          # Run in background
  fwd stop           # Stop background server
  fwd config         # Generate config.yaml
`
	fmt.Print(help)
}

func startServer(isDaemon bool) {
	cfg, err := config.LoadConfig(configFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		os.Exit(1)
	}

	logger, err := utils.NewLogger(cfg.Log.LogFile, cfg.Log.LogLevel, isDaemon)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Close()

	cacheInstance, err := cache.NewCache(cfg.Cache.CacheDir, cfg.GetCacheTTL())
	if err != nil {
		logger.Error("Failed to initialize cache: %v", err)
		os.Exit(1)
	}

	proxyHandler, err := proxy.NewProxy(cfg.Proxy.TargetURL, cacheInstance, logger)
	if err != nil {
		logger.Error("Failed to create proxy: %v", err)
		os.Exit(1)
	}

	server := &http.Server{
		Addr:         cfg.Server.ListenAddr,
		Handler:      proxyHandler,
		ReadTimeout:  cfg.GetReadTimeout(),
		WriteTimeout: cfg.GetWriteTimeout(),
		IdleTimeout:  cfg.GetIdleTimeout(),
	}

	stopChan := make(chan struct{})

	go startCleanupScheduler(cacheInstance, cfg.Cache.CleanupTime, logger, stopChan)

	logger.Info("Starting server on %s", cfg.Server.ListenAddr)
	logger.Info("Proxying to %s", cfg.Proxy.TargetURL)

	go func() {
		utils.WaitForShutdown(func() {
			logger.Info("Shutting down server...")
			close(stopChan)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := server.Shutdown(ctx); err != nil {
				logger.Error("Server shutdown error: %v", err)
			}
		})
	}()

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("Server error: %v", err)
		os.Exit(1)
	}

	logger.Info("Server stopped")
}

func startDaemon() {
	pid, err := utils.ReadPIDFile()
	if err == nil && utils.IsProcessRunning(pid) {
		fmt.Println("Server is already running")
		return
	}

	cfg, err := config.LoadConfig(configFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		os.Exit(1)
	}

	if err := utils.Daemonize(cfg.Log.LogFile); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start daemon: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Server started in background")
}

func stopServer() {
	pid, err := utils.ReadPIDFile()
	if err != nil {
		fmt.Println("Server is not running (no PID file found)")
		return
	}

	if !utils.IsProcessRunning(pid) {
		utils.RemovePIDFile()
		fmt.Println("Server is not running (stale PID file removed)")
		return
	}

	if err := utils.StopProcess(pid); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to stop server: %v\n", err)
		os.Exit(1)
	}

	utils.RemovePIDFile()
	fmt.Println("Server stopped")
}

func restartServer() {
	pid, err := utils.ReadPIDFile()
	if err == nil && utils.IsProcessRunning(pid) {
		if err := utils.StopProcess(pid); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to stop server: %v\n", err)
			os.Exit(1)
		}
		utils.RemovePIDFile()
		time.Sleep(1 * time.Second)
	}

	startDaemon()
}

func generateConfig() {
	if _, err := os.Stat(configFile); err == nil {
		fmt.Println("Config file already exists:", configFile)
		return
	}

	if err := config.GenerateConfig(configFile); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to generate config: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Config file generated:", configFile)
}

func startCleanupScheduler(c *cache.Cache, cleanupTime string, logger *utils.Logger, stopChan chan struct{}) {
	hour, minute, err := utils.ParseCleanupTime(cleanupTime)
	if err != nil {
		logger.Warn("Invalid cleanup time format, using default 00:00")
		hour, minute = 0, 0
	}

	for {
		duration := utils.CalculateNextCleanupDuration(hour, minute)
		logger.Debug("Next cache cleanup in %v", duration)

		select {
		case <-time.After(duration):
			logger.Info("Starting scheduled cache cleanup")
			c.CleanExpired()
			logger.Info("Cache cleanup completed")
		case <-stopChan:
			logger.Info("Cache cleanup scheduler stopped")
			return
		}
	}
}
