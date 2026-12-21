// Command weft is a single-binary web UI to administer users and groups in an
// external LDAP server (OpenBSD ldapd or OpenLDAP). It serves the embedded SPA
// and a JSON API; authentication is passthrough bind against the directory.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"weft/internal/applog"
	"weft/internal/config"
	"weft/internal/directory"
	"weft/internal/directory/fake"
	"weft/internal/directory/ldapclient"
	"weft/internal/privsep"
	"weft/internal/sandbox"
	"weft/internal/server"
	"weft/web"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "weft:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath  = flag.String("config", "", "path to the configuration file (weft.conf)")
		listenAddr  = flag.String("listen", "", "override listen address")
		insecure    = flag.Bool("insecure", false, "do not verify the LDAP server's TLS certificate")
		dev         = flag.Bool("dev", false, "run against an in-memory fake directory (no LDAP)")
		devRootpw   = flag.String("dev-rootpw", "rootpw", "admin password in -dev mode")
		logLevel    = flag.String("log-level", "", "log level: debug, info, warn, error")
		showVersion = flag.Bool("version", false, "print version and exit")
		checkOnly   = flag.Bool("n", false, "check the configuration and exit")
		genKey      = flag.Bool("genkey", false, "print a new activation secret as a file for weft.conf to include, and exit")
		genKeyRaw   = flag.Bool("genkey-raw", false, "print a new activation secret as the bare value, and exit")
		convert     = flag.String("convert", "", "convert the given weft.toml to weft.conf on standard output, and exit")
		convSecrets = flag.String("convert-secrets", "", "with -convert: write the activation secret to this new file and include it")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println("weft", version)
		return nil
	}

	if *genKey || *genKeyRaw {
		secret, err := config.NewActivationSecret()
		if err != nil {
			return err
		}
		if *genKeyRaw {
			fmt.Println(secret)
		} else {
			fmt.Print(config.ActivationSecretConf(secret))
		}
		return nil
	}

	if *convert != "" {
		return runConvert(*convert, *convSecrets)
	}
	if *convSecrets != "" {
		return fmt.Errorf("-convert-secrets needs -convert")
	}

	cfg, warnings, err := config.LoadWithWarnings(*configPath)
	if err != nil {
		return err
	}
	if *listenAddr != "" {
		cfg.ListenAddr = *listenAddr
	}
	if *insecure {
		cfg.InsecureSkipVerify = true
	}
	if *logLevel != "" {
		cfg.LogLevel = *logLevel
	}
	// Set the threshold before anything logs. The privsep worker is re-exec'd
	// with the same argv and environment, so it resolves the same level here.
	lvl, err := applog.ParseLevel(cfg.LogLevel)
	if err != nil {
		return err
	}
	applog.SetLevel(lvl)

	if *checkOnly {
		for _, w := range warnings {
			fmt.Fprintln(os.Stderr, "weft: warning:", w)
		}
		if !*dev {
			if err := cfg.Validate(); err != nil {
				return err
			}
		}
		fmt.Println("configuration OK")
		return nil
	}
	// The worker reads the same file again; one process reporting is enough.
	if !privsep.IsWorker() {
		for _, w := range warnings {
			applog.Warnf("config: %s", w)
		}
	}

	assets, err := web.Assets()
	if err != nil {
		return fmt.Errorf("loading embedded frontend: %w", err)
	}

	switch {
	case privsep.IsWorker():
		return runWorker(cfg, assets)
	case !*dev && privsep.Supported:
		// privsep (monitor/worker) is the model for every non-dev run on Unix. As
		// root the worker also chroots and drops privileges; without root those
		// steps are skipped but the process split and pledge/unveil still apply.
		return runMonitor(cfg)
	default:
		// -dev (in-memory fake), or a non-Unix platform (no OS sandbox).
		return runSingle(cfg, *dev, *devRootpw, assets)
	}
}

// runConvert writes the weft.conf for the weft.toml at path to standard
// output. With secretsPath, the activation secret goes into that file, which
// must not exist yet, and the weft.conf includes it.
func runConvert(path, secretsPath string) error {
	if secretsPath != "" {
		abs, err := filepath.Abs(secretsPath)
		if err != nil {
			return err
		}
		secretsPath = abs
	}
	res, err := config.ConvertTOML(path, secretsPath)
	if err != nil {
		return err
	}
	if res.Secret != "" && secretsPath != "" {
		// O_EXCL: never overwrite a secret that is already in use.
		f, err := os.OpenFile(secretsPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("convert: %w", err)
		}
		if _, err := f.WriteString(config.ActivationSecretConf(res.Secret)); err != nil {
			f.Close()
			return fmt.Errorf("convert: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("convert: %w", err)
		}
		fmt.Fprintf(os.Stderr, "weft: activation secret written to %s (mode 0600)\n", secretsPath)
	} else if secretsPath != "" {
		fmt.Fprintf(os.Stderr, "weft: %s has no activation_secret; %s was not written\n", path, secretsPath)
	}
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "weft: warning:", w)
	}
	fmt.Print(res.Conf)
	return nil
}

// runSingle runs weft as a single process. It is used only for -dev (the
// in-memory fake) and on non-Unix platforms; real Unix deployments use privsep.
func runSingle(cfg config.Config, dev bool, devRootpw string, assets fs.FS) error {
	_, closeLog := setupLogging(cfg, "single")
	defer closeLog()

	var dir directory.Directory
	if dev {
		cfg = devDefaults(cfg)
		// Validate is skipped in dev mode, but server.New relies on this one.
		if _, err := cfg.TrustedProxyPrefixes(); err != nil {
			return err
		}
		if err := cfg.ValidateActivation(); err != nil {
			return err
		}
		f := fake.New(devRootpw, cfg.UIDRange(), cfg.GIDRange())
		f.SetActivationMarker(cfg.ActivationMarkerEnabled())
		dir = f
		applog.Infof("DEV MODE: in-memory fake directory, admin uid=%q password=%q", cfg.AdminUID, devRootpw)
		logActivation(cfg)
	} else {
		if err := cfg.Validate(); err != nil {
			return err
		}
		d, err := ldapclient.New(cfg, nil) // default network dialer; reads CA/system roots now
		if err != nil {
			return err
		}
		dir = d
		logStartup(cfg)
	}

	srv := server.New(cfg, dir, assets)
	srv.SetVersion(version)
	defer srv.Close()

	ln, err := listen(cfg)
	if err != nil {
		return err
	}

	// runSingle is only reached for -dev (in-memory fake) and on non-Unix
	// platforms, where there is no OS sandbox to apply. Real Unix deployments go
	// through privsep (runMonitor/runWorker).
	return serveAndWait(newHTTPServer(srv), ln, cfg.ListenAddr, nil)
}

// runMonitor is the privileged side of privilege separation: it binds the
// listener, re-execs the worker, and serves LDAP dial requests.
func runMonitor(cfg config.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	logLine, closeLog := setupLogging(cfg, "monitor")
	defer closeLog()
	logStartup(cfg)

	network, address, err := cfg.DialTarget()
	if err != nil {
		return err
	}
	dial := func() (net.Conn, error) { return net.DialTimeout(network, address, 10*time.Second) }

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.ListenAddr, err)
	}
	tcpLn, ok := ln.(*net.TCPListener)
	if !ok {
		return fmt.Errorf("privsep: expected a TCP listener for %s", cfg.ListenAddr)
	}
	if os.Geteuid() == 0 {
		applog.Infof("privsep: monitor (pid %d) dialing LDAP for the worker; worker chroots to %q and drops to %q",
			os.Getpid(), cfg.Chroot, cfg.User)
	} else {
		applog.Infof("privsep: monitor (pid %d) dialing LDAP for the worker (not root: worker runs without chroot/privilege drop)",
			os.Getpid())
	}

	return privsep.RunMonitor(tcpLn, dial, func() error {
		return sandbox.ConfineMonitor(sandbox.Config{
			Enabled:    cfg.Sandbox,
			LDAPI:      cfg.IsLDAPI(),
			SocketPath: cfg.LDAPISocketPath(),
			NeedsDNS:   cfg.LDAPHostIsName(),
			Syslog:     cfg.Log == "syslog",
		})
	}, logLine)
}

// runWorker is the unprivileged side: it serves HTTP and the JSON API, asking
// the monitor for LDAP connections. It chroots and drops privileges; in privsep
// mode the worker never touches the filesystem for LDAP, so a /var/empty chroot
// is safe even with a hostname or ldapi endpoint.
func runWorker(cfg config.Config, assets fs.FS) error {
	setupLogging(cfg, "worker")
	w, err := privsep.StartWorker()
	if err != nil {
		return err
	}
	dir, err := ldapclient.New(cfg, w.DialLDAP) // warms the TLS trust store in this process
	if err != nil {
		return err
	}

	srv := server.New(cfg, dir, assets)
	srv.SetVersion(version)
	defer srv.Close()

	ln, err := wrapTLS(cfg, w.Listener)
	if err != nil {
		return err
	}

	warmRuntime()
	if err := sandbox.ConfineWorker(sandbox.Config{
		Enabled: cfg.Sandbox,
		Chroot:  cfg.Chroot,
		User:    cfg.User,
		Group:   cfg.Group,
	}); err != nil {
		return fmt.Errorf("sandbox worker: %w", err)
	}
	applog.Infof("privsep: worker (pid %d) serving on %s", os.Getpid(), cfg.ListenAddr)

	return serveAndWait(newHTTPServer(srv), ln, cfg.ListenAddr, w.Done())
}

// --- helpers ---

// listen opens the TCP listener and wraps it in TLS if a keypair is configured.
func listen(cfg config.Config) (net.Listener, error) {
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", cfg.ListenAddr, err)
	}
	return wrapTLS(cfg, ln)
}

// wrapTLS wraps ln in a TLS listener when "tls certificate" and "tls key" are set,
// loading the keypair now (before any sandbox locks the filesystem).
func wrapTLS(cfg config.Config, ln net.Listener) (net.Listener, error) {
	if cfg.TLSCertFile == "" || cfg.TLSKeyFile == "" {
		return ln, nil
	}
	cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load tls keypair: %w", err)
	}
	return tls.NewListener(ln, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}), nil
}

// warmRuntime triggers every lazy, filesystem-backed initialisation before the
// sandbox locks the filesystem, so the worker can run under a tight pledge that
// promises no rpath:
//   - the net/http MIME table reads /etc/mime.types on the first .js/.css lookup
//   - the time package reads /etc/localtime on the first local-time format (logs)
//   - the CSPRNG (harmless on OpenBSD, which uses getentropy, but cheap insurance)
//
// If a syscall still trips pledge after this, the fix is to warm whatever opened
// a file here -- not to widen the promise.
func warmRuntime() {
	_ = mime.TypeByExtension(".html")
	_ = time.Now().Local().Format(time.RFC3339)
	var b [1]byte
	_, _ = rand.Read(b[:])
}

// setupLogging configures the log package for this process's role. In syslog
// mode the monitor and the single-process own the syslog connection; the worker
// keeps logging to stderr (it is chrooted and cannot reach /dev/log), and the
// monitor forwards those lines. Returns a line sink for the monitor to forward
// the worker's output (nil unless this is the monitor in syslog mode).
func setupLogging(cfg config.Config, role string) (logLine func(string), closeFn func()) {
	noop := func() {}
	if cfg.Log != "syslog" {
		return nil, noop
	}
	if role == "worker" {
		log.SetFlags(0) // syslog adds its own timestamp; the monitor forwards us
		return nil, noop
	}
	sink, err := applog.NewSyslog(cfg.SyslogTag)
	if err != nil {
		applog.Warnf("syslog unavailable (%v); logging to stderr", err)
		return nil, noop
	}
	log.SetOutput(sink)
	log.SetFlags(0)
	return sink.WriteLine, func() { sink.Close() }
}

func newHTTPServer(srv *server.Server) *http.Server {
	return &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

// serveAndWait serves until an OS signal, a shutdown request on stopC (nil in
// single-process mode; the privsep monitor's shutdown channel otherwise), or a
// server error.
func serveAndWait(httpSrv *http.Server, ln net.Listener, addr string, stopC <-chan struct{}) error {
	errCh := make(chan error, 1)
	go func() {
		applog.Infof("weft %s listening on %s", version, addr)
		errCh <- httpSrv.Serve(ln)
	}()

	shutdown := func() error {
		applog.Infof("shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpSrv.Shutdown(ctx)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-stop:
		return shutdown()
	case <-stopC:
		return shutdown()
	}
}

// logStartup prints the LDAP target, the resolved admin bind DN, and TLS
// warnings (suppressed for the local ldapi socket).
func logStartup(cfg config.Config) {
	if cfg.IsLDAPI() {
		applog.Infof("LDAP server: %s (%s; local unix socket, secured by file permissions; tls mode and plain bind ignored), base %q",
			cfg.LDAPURL, cfg.Directory, cfg.BaseDN)
	} else {
		applog.Infof("LDAP server: %s (%s, tls %s, base %q)", cfg.LDAPURL, cfg.Directory, cfg.TLSMode, cfg.BaseDN)
	}
	if cfg.AllowAdmin {
		applog.Infof("admin login: ENABLED -- uid %q binds as %q (must equal the %s rootdn)",
			cfg.AdminUID, cfg.AdminBindDN(), cfg.Directory)
	} else {
		applog.Infof("admin login: DISABLED (no admin login) -- self-service only; rootdn %q still used out-of-band",
			cfg.AdminBindDN())
		applog.Warnf("the setup wizard runs inside an admin session, so with 'no admin login' it is unreachable -- create the base structure manually (or enable admin login once) before users can sign in")
	}
	logActivation(cfg)
	if !cfg.IsLDAPI() {
		if cfg.InsecureSkipVerify {
			applog.Warnf("'no tls verify' is set -- TLS certificates are not validated")
		}
		if cfg.TLSMode == config.TLSPlain {
			applog.Warnf("tls plain -- credentials are sent without TLS (dev only)")
		}
	}
}

// logActivation says whether users can be created with an activation link. The
// secret itself is never logged.
func logActivation(cfg config.Config) {
	if !cfg.ActivationEnabled() {
		applog.Infof("activation links: DISABLED (no activation secret) -- creating a user requires a password")
		return
	}
	applog.Infof("activation links: ENABLED -- users can be created without a password; links stay valid for %s",
		cfg.ActivationLinkTTL.D())
	if cfg.ActivationMarkerEnabled() {
		applog.Infof("pending activations: marked in %q -- users need write access to their own %s",
			cfg.ActivationMarkerAttr, cfg.ActivationMarkerAttr)
	} else {
		applog.Infof("pending activations: not marked (no activation marker attribute) -- the user list cannot show who has not activated yet")
	}
}

// devActivationSecret keys activation links in -dev mode when none is
// configured, so the flow can be tried without any setup. It is public, which
// is fine for a directory that lives in memory and is gone on restart -- and
// the reason it is never used outside -dev.
const devActivationSecret = "weft-dev-mode-activation-secret-not-for-production"

// devActivationMarkerAttr is the marker attribute -dev mode assumes when none
// is configured.
const devActivationMarkerAttr = "businessCategory"

// devDefaults fills the minimum config needed for -dev mode.
func devDefaults(cfg config.Config) config.Config {
	if cfg.BaseDN == "" {
		cfg.BaseDN = "dc=example,dc=org"
	}
	if cfg.ActivationSecret == "" {
		cfg.ActivationSecret = devActivationSecret
	}
	// The in-memory directory takes any attribute, so pending activations can
	// be shown without setup as well.
	if cfg.ActivationMarkerAttr == "" {
		cfg.ActivationMarkerAttr = devActivationMarkerAttr
	}
	cfg.CookieSecure = false // local http
	return cfg
}
