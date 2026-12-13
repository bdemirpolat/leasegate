// Command leasegate runs the leasegate server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the time zone setting also works on a system without zones

	"go.opentelemetry.io/otel"

	"github.com/bdemirpolat/leasegate/internal/api"
	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/telemetry"
	"github.com/bdemirpolat/leasegate/web"
)

func main() {
	level := new(service.LogLevel) // info until the config or an admin says debug
	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
	}
	tel, telErr := telemetry.New(version)
	log := slog.New(api.NewLogHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level,
		// Times are written in the time zone an admin chose.
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Value.Kind() == slog.KindTime {
				a.Value = slog.TimeValue(a.Value.Time().In(level.Zone()))
			}
			return a
		}})))
	if telErr != nil {
		log.Error("server stopped", "error", telErr)
		os.Exit(1)
	}
	log = slog.New(tel.LogHandler(log.Handler()))
	tel.UseLogger(log)
	// The SDK's own problems are JSON lines too.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { log.Debug("OpenTelemetry problem", "error", err) }))
	err := run(log, level, tel)
	tel.Shutdown(context.Background())
	if err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, level *service.LogLevel, tel *telemetry.Telemetry) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Before the config: the check needs only the address, not the database.
	if strings.Join(os.Args[1:], " ") == "health" {
		return checkHealth(ctx, config.ListenAddr(os.Getenv))
	}

	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	level.Force(cfg.LogLevel)
	log.Debug("debug logging is on (LEASEGATE_LOG_LEVEL)")
	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("secret key: %w", err)
	}
	svc, err := service.New(ctx, cfg, box, log, tel)
	if err != nil {
		return err
	}
	svc.UseLogLevel(level)
	defer func() {
		if err := svc.Close(context.Background()); err != nil {
			log.Error("close metadata database", "error", err)
		}
	}()

	command := strings.Join(os.Args[1:], " ")
	if email, ok := strings.CutPrefix(command, "reset-login "); ok {
		invite, err := svc.ResetAdminLogin(ctx, email)
		if err != nil {
			return err
		}
		log.Warn("send this link to the admin. It sets a new password and authenticator app, "+
			"works once and ends in 72 hours.", "link", invite.Link)
		return nil
	}
	if email, ok := strings.CutPrefix(command, "set-owner "); ok {
		if err := svc.ResetOwner(ctx, email); err != nil {
			return err
		}
		log.Warn("the owner was changed: they now decide who sees the history")
		return nil
	}
	switch command {
	case "":
		return serve(ctx, cfg, box, svc, log)
	case "change-key":
		return changeKey(ctx, svc, log)
	case "repair-idp":
		token, err := svc.PrepareRepair(ctx)
		if err != nil {
			return err
		}
		log.Warn("open "+cfg.PublicURL+"/repair and enter this one-time token within 30 minutes. "+
			"It can only change the client ID and secret of an identity provider.", "repair_token", token)
		return nil
	default:
		return fmt.Errorf("unknown command %q; known: change-key, health, repair-idp, reset-login EMAIL, set-owner EMAIL, or no command to run the server", command)
	}
}

// checkHealth asks the running server if it is ready. It is Docker's
// HEALTHCHECK: the image has no shell or curl.
func checkHealth(ctx context.Context, listen string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+listen+"/readyz", nil)
	if err != nil {
		return err
	}
	// An empty Transport ignores HTTP_PROXY: this call stays on this machine.
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	if err := res.Body.Close(); err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %s", res.Status)
	}
	return nil
}

// changeKey seals all stored secrets again with LEASEGATE_NEW_SECRET_KEY. Stop
// the servers first.
func changeKey(ctx context.Context, svc *service.Service, log *slog.Logger) error {
	key, err := config.SecretKey(os.Getenv, "LEASEGATE_NEW_SECRET_KEY")
	if err != nil {
		return err
	}
	box, err := secret.New(key)
	if err != nil {
		return err
	}
	if err := svc.ChangeSecretKey(ctx, box); err != nil {
		return err
	}
	log.Info("all stored secrets now use the new key: start the servers with it as LEASEGATE_SECRET_KEY")
	return nil
}

func serve(ctx context.Context, cfg config.Config, box *secret.Box, svc *service.Service, log *slog.Logger) error {
	if err := svc.PreparePasswordLogin(ctx, cfg.PasswordLogin, cfg.AdminEmail, cfg.AdminPassword); err != nil {
		return err
	}
	token, err := svc.PrepareSetup(ctx)
	if err != nil {
		return err
	}
	if token != "" {
		log.Warn("setup is not finished: open the web app and enter this one-time setup token. "+
			"A new token is made on every start until setup is finished.", "setup_token", token)
	}

	go svc.RunJobs(ctx)

	webApp, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           api.NewRouter(svc, svc.Telemetry(), box, cfg, log, webApp),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		WriteTimeout:      5 * time.Minute, // query runs can be slow
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError), // panics too are JSON lines
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return err
	}
	// The monitoring port answers 404 until an admin turns it on. It has its own
	// listener, so it works when the login or the database is broken.
	monitorLn, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.MonitorListen)
	if err != nil {
		return err
	}
	monitor := &http.Server{Handler: api.NewMonitorHandler(svc), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: time.Minute, WriteTimeout: time.Minute, IdleTimeout: 2 * time.Minute, ErrorLog: srv.ErrorLog}
	defer func() { _ = monitor.Close() }() // nothing there is worth waiting for

	log.Info("listening", "addr", ln.Addr().String(), "monitoring", monitorLn.Addr().String())
	errc := make(chan error, 2)
	go func() { errc <- srv.Serve(ln) }()
	go func() { errc <- monitor.Serve(monitorLn) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
