package main

import (
	"embed"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"s5m-server/internal/app"
)

//go:embed web
var webFS embed.FS

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := app.LoadEnv()
	a, err := app.New(cfg)
	if err != nil {
		logger.Error("初始化失败", "err", err)
		os.Exit(1)
	}

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		logger.Error("静态资源加载失败", "err", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.Router(sub),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	shutdownCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- srv.ListenAndServe()
	}()
	logger.Info("S5M-Server 已启动", "addr", cfg.Addr)

	select {
	case err := <-serverErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常退出", "err", err)
			if closeErr := a.Close(); closeErr != nil {
				logger.Error("关闭主控端资源失败", "err", closeErr)
			}
			os.Exit(1)
		}
	case <-shutdownCtx.Done():
		logger.Info("收到停止信号，开始优雅关闭")
		// Hijacked WebSocket connections are not closed by http.Server.Shutdown.
		// Close them first so their handlers release Store access and Shutdown can finish.
		a.CloseWebSockets("Master is shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("HTTP 优雅关闭超时，强制关闭监听连接", "err", err)
			_ = srv.Close()
		}
		cancel()
		if err := a.Close(); err != nil {
			logger.Error("关闭主控端 PostgreSQL 连接池失败", "err", err)
		}
		logger.Info("S5M-Server 已完成关闭")
	}
}
