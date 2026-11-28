package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

type Config struct {
	ListenAddress   string
	Kubeconfig      string
	Context         string
	WebRoot         string
	Namespaces      []string
	RefreshInterval time.Duration
	LogLevel        slog.Level
	// Actions turns on changes from the dashboard. It needs the OIDC settings.
	Actions bool
	OIDC    OIDC
}

// OIDC is the sign in setup for dashboard actions. Secrets come from files,
// so they are not visible in the pod spec or the process list.
type OIDC struct {
	Issuer           string
	ClientID         string
	ClientSecretFile string
	RedirectURL      string
	UsernameClaim    string
	GroupsClaim      string
	Prefix           string
	AllowedGroups    []string
	SessionKeyFile   string
}

// ErrHelp is returned when the user asks for -h or --help.
var ErrHelp = flag.ErrHelp

type rawFlags struct {
	namespaces, refresh, logLevel, allowedGroups string
}

func define(cfg *Config, raw *rawFlags) *flag.FlagSet {
	flags := flag.NewFlagSet("rotaseer server", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&cfg.ListenAddress, "listen", "127.0.0.1:8080", "HTTP listen address")
	flags.StringVar(&cfg.Kubeconfig, "kubeconfig", "", "kubeconfig path; defaults to in-cluster or the user's kubeconfig")
	flags.StringVar(&cfg.Context, "context", "", "kubeconfig context to use; defaults to the current context")
	flags.StringVar(&cfg.WebRoot, "web-root", "", "directory containing the built dashboard; empty disables static files")
	flags.StringVar(&raw.namespaces, "namespaces", "default", "comma-separated namespaces to inspect")
	flags.StringVar(&raw.refresh, "refresh-interval", "30s", "minimum 10s, maximum 1h")
	flags.StringVar(&raw.logLevel, "log-level", "info", "debug, info, warn, or error")
	flags.BoolVar(&cfg.Actions, "actions", false, "let signed in people sync and restart from the dashboard, as themselves; needs the --oidc flags")
	flags.StringVar(&cfg.OIDC.Issuer, "oidc-issuer", "", "OIDC issuer URL")
	flags.StringVar(&cfg.OIDC.ClientID, "oidc-client-id", "", "OIDC client id")
	flags.StringVar(&cfg.OIDC.ClientSecretFile, "oidc-client-secret-file", "", "file holding the OIDC client secret")
	flags.StringVar(&cfg.OIDC.RedirectURL, "oidc-redirect-url", "", "public URL of /auth/callback, for example https://rotaseer.example.com/auth/callback")
	flags.StringVar(&cfg.OIDC.UsernameClaim, "oidc-username-claim", "email", "ID token claim used as the Kubernetes user")
	flags.StringVar(&cfg.OIDC.GroupsClaim, "oidc-groups-claim", "groups", "ID token claim listing the groups; empty for none")
	flags.StringVar(&cfg.OIDC.Prefix, "oidc-prefix", "", "prefix for the user and every group, like the API server --oidc-username-prefix")
	flags.StringVar(&raw.allowedGroups, "oidc-allowed-groups", "", "comma-separated groups, after the prefix, the server may impersonate; other groups are dropped")
	flags.StringVar(&cfg.OIDC.SessionKeyFile, "session-key-file", "", "file holding 32 random bytes that seal the session cookie")
	return flags
}

// Usage writes the command line help.
func Usage(w io.Writer) {
	flags := define(&Config{}, &rawFlags{})
	fmt.Fprintln(w, "Usage: rotaseer server [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Rotaseer reads ESO, workload and event objects in the given namespaces and serves the API. With --actions, signed in people can also sync and restart, as themselves.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Flags:")
	flags.SetOutput(w)
	flags.PrintDefaults()
}

func Parse(args []string) (Config, error) {
	var cfg Config
	var raw rawFlags
	flags := define(&cfg, &raw)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return Config{}, ErrHelp
		}
		return Config{}, fmt.Errorf("invalid command line: %w", err)
	}
	namespaceList, refresh, logLevel := raw.namespaces, raw.refresh, raw.logLevel
	if flags.NArg() != 0 {
		return Config{}, errors.New("unexpected positional arguments")
	}

	cfg.Namespaces = parseNamespaces(namespaceList)
	if len(cfg.Namespaces) == 0 {
		return Config{}, errors.New("at least one namespace is required")
	}
	for _, namespace := range cfg.Namespaces {
		if problems := validation.IsDNS1123Label(namespace); len(problems) > 0 {
			return Config{}, errors.New("namespace must be a valid Kubernetes namespace name")
		}
	}
	if cfg.ListenAddress == "" {
		return Config{}, errors.New("listen address is required")
	}
	interval, err := time.ParseDuration(refresh)
	if err != nil || interval < 10*time.Second || interval > time.Hour {
		return Config{}, errors.New("refresh interval must be between 10s and 1h")
	}
	cfg.RefreshInterval = interval
	switch strings.ToLower(logLevel) {
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "info":
		cfg.LogLevel = slog.LevelInfo
	case "warn", "warning":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		return Config{}, errors.New("log level must be debug, info, warn, or error")
	}
	cfg.OIDC.AllowedGroups = parseNamespaces(raw.allowedGroups)
	if cfg.Actions {
		o := cfg.OIDC
		if o.Issuer == "" || o.ClientID == "" || o.RedirectURL == "" || o.SessionKeyFile == "" {
			return Config{}, errors.New("--actions needs --oidc-issuer, --oidc-client-id, --oidc-redirect-url and --session-key-file")
		}
	}
	return cfg, nil
}

func parseNamespaces(value string) []string {
	seen := make(map[string]struct{})
	var namespaces []string
	for _, item := range strings.Split(value, ",") {
		name := strings.TrimSpace(item)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		namespaces = append(namespaces, name)
	}
	return namespaces
}
