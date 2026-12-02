// Command server is the entry point of the DDNS by DNSPod server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	// The scratch runtime has no /usr/share/zoneinfo; TZ needs compiled-in data.
	_ "time/tzdata"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/acme"
	"ddns-by-dnspod/internal/api"
	"ddns-by-dnspod/internal/api/middleware"
	"ddns-by-dnspod/internal/auth"
	"ddns-by-dnspod/internal/backup"
	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/ddns"
	"ddns-by-dnspod/internal/frontend"
	"ddns-by-dnspod/internal/ipdetect"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/store"
)

// loadIPPool builds the address pool from the ip_pool table, falling back to
// the defaults file for a family the table has no enabled source for.
//
// A broken read leaves the detector with only the fallback rather than
// stopping the server, so the page that repairs it stays reachable.
func loadIPPool(st *store.Store, defaults []ipdetect.DefaultSource) ipdetect.Pool {
	var rows []model.IPSource
	if err := st.DB().Order("position, id").Find(&rows).Error; err != nil {
		slog.Error("could not read the IP sources, detection starts empty", "error", err)
		return ipdetect.FillDefaults(ipdetect.Pool{}, defaults)
	}
	return ipdetect.FillDefaults(ipdetect.PoolFromSources(rows), defaults)
}

// logLevel falls back to info on an unknown name instead of refusing to start.
func logLevel(name string) (slog.Level, bool) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.ToLower(strings.TrimSpace(name)))); err != nil {
		return slog.LevelInfo, false
	}
	return level, true
}

// setupLogging writes both formats to stderr, one record per line.
func setupLogging(format string, level slog.Level) {
	opts := &slog.HandlerOptions{Level: level}
	if format == "json" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, opts)))
		return
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, opts)))
}

// idpOrigins are the CSP origins the browser needs for its provider.
func idpOrigins(cfg *config.Config) []string {
	if cfg.OIDC.Disabled || cfg.OIDC.Issuer == "" {
		return nil
	}
	u, err := url.Parse(cfg.OIDC.Issuer)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil
	}
	return []string{u.Scheme + "://" + u.Host}
}

// fatal logs the reason to the same collector as the rest of the process.
func fatal(msg string, err error) {
	slog.Error(msg, "error", err)
	os.Exit(1)
}

// healthcheck answers the container probe over loopback; Docker reads the exit code.
// /api/health is liveness: /api/ready also checks the IdP.
func healthcheck(configPath, override string) int {
	url := override
	if url == "" {
		cfg, err := config.Load(configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "healthcheck: load config:", err)
			return 1
		}
		url = probeURL(cfg.Server.Listen)
	}

	// Shorter than the container's --timeout=5s.
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "healthcheck: %s answered %s\n", url, resp.Status)
		return 1
	}
	return 0
}

// probeURL replaces a wildcard listen with 127.0.0.1.
func probeURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil || port == "" {
		return "http://127.0.0.1:8080/api/health"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/health"
}

func main() {
	var configPath string
	var backupPath string
	var showVersion bool
	var runHealthcheck bool
	var healthcheckURL string
	var rekey bool
	var rotateKey bool
	flag.StringVar(&configPath, "c", "", "path to the config file (built-in defaults plus env vars are used when empty)")
	flag.StringVar(&backupPath, "backup", "", "write a consistent snapshot of the database at database.path to this path and exit (needs the same -c config as the server)")
	flag.BoolVar(&rotateKey, "rotate-key", false, "add a new key to the key file, make it the current one, and exit; the old key stays, so nothing stops decrypting")
	flag.BoolVar(&rekey, "rekey", false, "re-encrypt every stored secret with the current key and exit; run after -rotate-key to finish a rotation")
	flag.BoolVar(&showVersion, "version", false, "print the version and exit")
	flag.BoolVar(&runHealthcheck, "healthcheck", false, "probe the running server's /api/health and exit 0 when it answers 200")
	flag.StringVar(&healthcheckURL, "healthcheck-url", "", "URL the -healthcheck probe requests (default: derived from server.listen)")
	flag.Parse()

	if showVersion {
		fmt.Println("ddns-server", config.Version)
		return
	}
	if runHealthcheck {
		os.Exit(healthcheck(configPath, healthcheckURL))
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		fatal("failed to load config", err)
	}
	level, knownLevel := logLevel(cfg.Server.LogLevel)
	setupLogging(cfg.Server.LogFormat, level)

	slog.Info("configuration loaded",
		"version", config.Version,
		"listen", cfg.Server.Listen,
		"mode", cfg.Server.Mode,
		"log_format", cfg.Server.LogFormat,
		"log_level", level.String(),
		"hsts", cfg.Server.HSTS,
		"metrics", cfg.Metrics.Enabled,
		"trusted_proxies", cfg.Server.TrustedProxies,
		"auth_disabled", cfg.OIDC.Disabled,
	)
	if !knownLevel {
		slog.Warn("unknown server.log_level, falling back to info", "value", cfg.Server.LogLevel)
	}

	// Rotate the key: a key file operation only, no database involved. The new
	// key becomes current and the old one stays, so every stored value keeps
	// decrypting; -rekey then moves them onto the new key, and only a key
	// nothing is encrypted under is free to be removed from the file.
	if rotateKey {
		if _, err := store.RotateKeyFile(cfg.Crypto.KeyFile); err != nil {
			fatal("failed to rotate the key", err)
		}
		slog.Info("run -rekey to move the stored secrets onto the new key")
		return
	}

	// Backup mode: snapshot and leave. sqlite runs WAL, so copying the file of a
	// live database loses whatever has not been checkpointed - VACUUM INTO is
	// what makes the copy consistent.
	if backupPath != "" {
		db, err := store.OpenForBackup(cfg.Database.Path)
		if err != nil {
			fatal("failed to open the database for backup", err)
		}
		if err := store.Backup(context.Background(), db, backupPath); err != nil {
			_ = db.Close()
			fatal("failed to write the backup", err)
		}
		if err := db.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		slog.Info("backup written", "path", backupPath)
		return
	}

	// A loopback listen is where developing without a provider stays safe. On
	// any other address AUTH_DISABLED turns this into a DNS console for the
	// whole network, and for that a warning is not enough.
	if cfg.OIDC.Disabled && !config.ListensOnLoopback(cfg.Server.Listen) {
		slog.Error("oidc.disabled serves every record to whoever can reach this port",
			"listen", cfg.Server.Listen,
		)
		os.Exit(1)
	}

	st, err := store.New(cfg)
	if err != nil {
		fatal("failed to open the database", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
	}()

	// The database remembers which build last migrated it. A build older than
	// the one that did so refuses to run, rather than writing to a schema it
	// does not know.
	if err := st.CheckAppVersion(context.Background(), config.Version); err != nil {
		fatal("this build is too old for the database", err)
	}

	// Rekey mode: move every stored secret onto the current key and leave.
	// It runs after the version guard, so a build too old for the database
	// refuses before it rewrites anything in it.
	if rekey {
		rewritten, err := store.Rekey(st)
		if err != nil {
			fatal("failed to rekey the stored secrets", err)
		}
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		slog.Info("rekey complete", "rewritten", rewritten)
		return
	}

	// Import credentials from env vars on first run
	bootstrap(st)

	// The pool lives in the database, with the defaults file under an empty
	// family; the warning pass below still runs on the rest of the configuration.
	pool := loadIPPool(st, cfg.IPDetect.Defaults)
	// An empty family after the fallback is a deployment with nothing to
	// detect with. Saying so at startup beats every task failing later with no
	// hint of why.
	if len(pool.V4) == 0 {
		slog.Warn("no enabled IPv4 detection source: every A record task will fail to detect the public address",
			"where", "Settings -> IP pool")
	}
	if len(pool.V6) == 0 {
		slog.Warn("no enabled IPv6 detection source: every AAAA record task will fail to detect the public address",
			"where", "Settings -> IP pool")
	}
	if len(cfg.IPDetect.Defaults) > 0 {
		slog.Info("the default IP pool file is loaded",
			"file", cfg.IPDetect.DefaultsFile,
			"sources", len(cfg.IPDetect.Defaults),
		)
	}
	// Surface likely misconfigurations before they turn into silent 403s
	for _, w := range cfg.Validate() {
		slog.Warn("configuration warning", "detail", w)
	}

	detector := ipdetect.NewFromPool(pool, cfg.IPDetect.Timeout)
	// Every real probe records its outcome on the source row, which is what
	// lets the IP pool page say a source has been broken for three days rather
	// than just quietly skipped.
	detector.OnResult = func(id uint, err error) {
		if recErr := st.RecordIPSourceResult(id, err); recErr != nil {
			slog.Error("could not record the IP source result", "source", id, "error", recErr)
		}
	}
	sender := notifier.New(st.Encryptor(), notifier.Config{AllowPrivate: cfg.Notifier.AllowPrivate})
	// The browser signs in on its own and sends a bearer token with every call.
	verifier := auth.New(cfg.OIDC)
	executor := ddns.NewExecutor(st, detector, sender, cfg.DNSPod, cfg.Scheduler, cfg.Cache)
	scheduler := ddns.NewScheduler(st, executor, cfg.Scheduler.Enabled)
	// The certificate manager answers ACME challenges through the same DNSPod
	// accounts and announces the outcome through the same channels.
	certManager := acme.NewManager(st, cfg.ACME, cfg.DNSPod, sender)
	// Certificates used to carry an on/off switch for renewal; the rows that had
	// it on get the schedule it stood for, so upgrading does not quietly turn
	// automatic renewal into a manual one.
	if err := certManager.AdoptLegacyAutoRenew(); err != nil {
		// Starting without it would leave every upgraded certificate renewing by
		// hand, with nothing on the surface to say so.
		slog.Error("could not adopt the legacy auto_renew switch", "error", err)
		// os.Exit skips deferred cleanup, so the store is closed here explicitly,
		// the way the two scheduler starts below do it.
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		os.Exit(1)
	}
	certScheduler := acme.NewScheduler(certManager)
	// The snapshots go to the configured directory; the store is passed only
	// for the failure announcements to read the default bindings through.
	backupScheduler := backup.New(st, sender, cfg.Database.Path, cfg.Backup)
	// How long shutdown gives a run in flight before it stops waiting for it.
	const issuanceShutdownWait = 10 * time.Second

	gin.SetMode(cfg.Server.Mode)

	// One normalized list goes to both parsers - gin's and the middleware's -
	// so the address in the log and the address gin reports cannot drift apart.
	if err := middleware.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		fatal("invalid server.trusted_proxies", err)
	}

	// The rejection budget is the floor that holds when no proxy rate-limits,
	// so it is applied whatever the trusted-proxy list says.
	middleware.SetRejectBudgetPerMinute(cfg.Server.RejectBudgetPerMinute)

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		fatal("failed to set trusted proxies", err)
	}
	r.Use(
		middleware.RequestID(),
		middleware.SecureHeaders(idpOrigins(cfg)...),
		middleware.HSTS(cfg.Server.HSTS),
		middleware.Metrics(),
		middleware.RequestLog(),
		// A cap on every request body, so one oversized JSON is a 413 rather than
		// an OOM. The reader is lazy, so a request rejected by Bearer below never
		// has its body pulled in.
		middleware.MaxBody(middleware.DefaultMaxBody),
		// The bundled recovery answers with a bare 500 and an empty body, so a
		// panic would be the one failure without the error envelope and without
		// the request id that leads to its log line.
		gin.CustomRecovery(func(c *gin.Context, recovered any) {
			// The stack is what makes the panic fixable; gin's own recovery
			// prints it, so this one has to as well.
			slog.Error("panic while handling a request",
				"rid", middleware.RequestIDFrom(c),
				"panic", recovered,
				"stack", string(debug.Stack()),
			)
			middleware.WriteError(c, http.StatusInternalServerError, "internal server error")
		}),
	)

	srv := api.NewServer(cfg, st, scheduler, detector, sender, verifier, certManager)
	srv.RegisterRoutes(r, *cfg)

	// Static assets and the SPA fallback must be registered last
	frontend.Register(r)

	httpSrv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	if err := scheduler.Start(); err != nil {
		slog.Error("failed to start the scheduler", "error", err)
		// os.Exit skips deferred cleanup, so the store is closed here
		// explicitly. The HTTP server never started, so there is nothing to
		// shut down.
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		os.Exit(1)
	}
	if err := certScheduler.Start(); err != nil {
		// Same reasoning as above, and the DDNS schedule is stopped first so
		// the process does not leave one of the two running behind it.
		slog.Error("failed to start the certificate renewal check", "error", err)
		scheduler.Stop()
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		os.Exit(1)
	}
	if err := backupScheduler.Start(); err != nil {
		// The schedule is refused rather than skipped when its expression is
		// unparseable: a backup that silently never runs is the failure this
		// feature exists to prevent.
		slog.Error("failed to start the backup schedule", "error", err)
		scheduler.Stop()
		certScheduler.Stop()
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		os.Exit(1)
	}

	// The serve error is reported back to the main goroutine instead of being
	// logged in here: os.Exit from a goroutine would terminate the process
	// without running any of the main goroutine's cleanup.
	serveErr := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.Server.Listen)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	// Graceful shutdown: stop the scheduler first, then the HTTP server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serveErr:
		slog.Error("HTTP server stopped with an error", "error", err)
		// A listener that never came up is a failed start, and it must not exit
		// 0: an orchestrator that only restarts on failure would keep a process
		// that is perfectly happy and serves nothing. The store is closed here
		// because os.Exit skips the deferred Close.
		if err := st.Close(); err != nil {
			slog.Error("failed to close the database", "error", err)
		}
		os.Exit(1)
	case <-quit:
		slog.Info("shutdown signal received")
	}

	scheduler.Stop()
	certScheduler.Stop()
	backupScheduler.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := httpSrv.Shutdown(ctx); err != nil {
		slog.Error("HTTP server shutdown failed", "error", err)
		// Drop the requests still in flight, so the deferred Close of the store
		// does not pull the database out from under them.
		_ = httpSrv.Close()
	}
	// An issuance in flight gets a moment to take its challenge record back out
	// of DNS, which is the one thing an abandoned run leaves behind. It is not
	// waited out in full: an issuance can take minutes, and a service that will
	// not stop is worse than a leftover TXT record.
	//
	// After the server has drained, so that no request can start another run
	// while this is waiting for the ones already going.
	waitCtx, cancelWait := context.WithTimeout(context.Background(), issuanceShutdownWait)
	if !certManager.Wait(waitCtx) {
		// A leftover _acme-challenge record is the one thing an abandoned run
		// leaves behind, so it is named rather than described.
		slog.Warn("a certificate issuance is still running, shutting down anyway",
			"waited", issuanceShutdownWait.String(),
			"check_for", "_acme-challenge",
		)
	}
	cancelWait()

	// The store is closed by the deferred call, after the server has drained.
	slog.Info("stopped")
}
