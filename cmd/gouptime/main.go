// Command gouptime — точка входу сервісу GoUptime (REQ-F-001, REQ-F-015,
// REQ-NF-001, REQ-NF-005, REQ-NF-006; TASK-019, TASK-029, TASK-030).
//
// Послідовність запуску:
// logger → Fail-Fast config.LoadFile → in-memory store → HTTP listener →
// scheduler + HTTP REST API (/api/v1) → очікування SIGINT/SIGTERM →
// скасування контексту перевірок → HTTP Server Shutdown → scheduler.Wait() →
// закриття лог-файлу.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Roma363/gouptime-pis/internal/api"
	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
	"github.com/Roma363/gouptime-pis/internal/probe"
	"github.com/Roma363/gouptime-pis/internal/reporter"
	"github.com/Roma363/gouptime-pis/internal/scheduler"
	"github.com/Roma363/gouptime-pis/internal/store"
)

const (
	defaultAddr           = "127.0.0.1:8080"
	envAddrKey            = "GOUPTIME_ADDR"
	httpReadHeaderTimeout = 5 * time.Second
	httpShutdownTimeout   = 5 * time.Second
)

// storingReporter оновлює LastResult у пам'яті та передає результат у JSONL-репортер stdout.
type storingReporter struct {
	store    store.ResourceStore
	reporter reporter.Reporter
}

func (r *storingReporter) Report(res domain.CheckResult) error {
	r.store.SaveResult(res)
	return r.reporter.Report(res)
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	addrDefault := strings.TrimSpace(os.Getenv(envAddrKey))
	if addrDefault == "" {
		addrDefault = defaultAddr
	}

	fs := flag.NewFlagSet("gouptime", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	cfgPath := fs.String("config", config.DefaultPath, "path to local config.json")
	addr := fs.String("addr", addrDefault, "HTTP server listen address (overrides GOUPTIME_ADDR)")
	logFile := fs.String("log-file", "", "optional path to structured JSON system log file")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	log, closeLog, err := logger.New(logger.Config{
		Stderr:   os.Stderr,
		FilePath: *logFile,
		Level:    slog.LevelInfo,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "gouptime: failed to initialize logger: %v\n", err)
		return 1
	}
	defer func() {
		if cerr := closeLog(); cerr != nil {
			fmt.Fprintf(os.Stderr, "gouptime: failed to close log file: %v\n", cerr)
		}
	}()

	// 1. Fail-Fast завантаження й валідація локального config.json до будь-яких HTTP-запитів.
	logger.Event(log, slog.LevelInfo, logger.ComponentConfig, logger.EventConfigLoadStart,
		"path", *cfgPath,
	)
	resources, err := config.LoadFile(*cfgPath)
	if err != nil {
		logger.Event(log, slog.LevelError, logger.ComponentConfig, logger.EventConfigLoadFailed,
			"path", *cfgPath,
			"error", err.Error(),
		)
		return 1
	}
	logger.Event(log, slog.LevelInfo, logger.ComponentConfig, logger.EventConfigLoadSuccess,
		"path", *cfgPath,
		"resources_count", len(resources),
	)

	// 2. Ініціалізація in-memory сховища (REQ-NF-005).
	st := store.NewMemory(store.WithLogger(log))
	for _, r := range resources {
		if err := st.Create(r); err != nil {
			logger.Event(log, slog.LevelError, logger.ComponentConfig, logger.EventConfigLoadFailed,
				"path", *cfgPath,
				"id", r.ID,
				"error", err.Error(),
			)
			return 1
		}
	}

	// 3. Відкриття TCP-слухача HTTP REST API до старту періодичних перевірок.
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		logger.Event(log, slog.LevelError, logger.ComponentLifecycle, logger.EventLifecycleListenFailed,
			"addr", *addr,
			"error", err.Error(),
		)
		return 1
	}
	defer func() { _ = ln.Close() }()

	// 4. Збірка компонентів: prober, stdout JSONL-репортер, scheduler і REST API.
	prober := probe.New(probe.WithLogger(log))
	stdoutRep := reporter.NewStdout()
	sched := scheduler.New(
		prober,
		&storingReporter{store: st, reporter: stdoutRep},
		scheduler.WithLogger(log),
	)

	handler := api.NewHandler(st, sched, prober, stdoutRep, log)
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
	}

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	sched.Start(runCtx, resources)

	srvErrCh := make(chan error, 1)
	go func() {
		if serveErr := httpSrv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			srvErrCh <- serveErr
		}
		close(srvErrCh)
	}()

	logger.Event(log, slog.LevelInfo, logger.ComponentLifecycle, logger.EventLifecycleStartup,
		"addr", ln.Addr().String(),
		"config_path", *cfgPath,
		"resources_count", len(resources),
	)

	exitCode := 0
	select {
	case sig := <-sigCh:
		logger.Event(log, slog.LevelInfo, logger.ComponentLifecycle, logger.EventLifecycleSignalReceived,
			"signal", sig.String(),
		)
	case serveErr := <-srvErrCh:
		if serveErr != nil {
			logger.Event(log, slog.LevelError, logger.ComponentLifecycle, logger.EventLifecycleServerFailed,
				"error", serveErr.Error(),
			)
			exitCode = 1
		}
	}

	// 5. Координований graceful shutdown: скасування перевірок + зупинка HTTP-сервера + очікування воркерів.
	cancelRun()

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), httpShutdownTimeout)
	defer cancelShutdown()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Event(log, slog.LevelError, logger.ComponentLifecycle, logger.EventLifecycleHTTPShutdownFailed,
			"error", err.Error(),
		)
		exitCode = 1
	}

	sched.Wait()

	logger.Event(log, slog.LevelInfo, logger.ComponentLifecycle, logger.EventLifecycleShutdownDone,
		"exit_code", exitCode,
	)
	return exitCode
}
