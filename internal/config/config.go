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
}

// ErrHelp is returned when the user asks for -h or --help.
var ErrHelp = flag.ErrHelp

type rawFlags struct {
	namespaces, refresh, logLevel string
}

func define(cfg *Config, raw *rawFlags) *flag.FlagSet {
	flags := flag.NewFlagSet("credential-rotation-readiness", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&cfg.ListenAddress, "listen", "127.0.0.1:8080", "HTTP listen address")
	flags.StringVar(&cfg.Kubeconfig, "kubeconfig", "", "kubeconfig path; defaults to in-cluster or the user's kubeconfig")
	flags.StringVar(&cfg.Context, "context", "", "kubeconfig context to use; defaults to the current context")
	flags.StringVar(&cfg.WebRoot, "web-root", "", "directory containing the built dashboard; empty disables static files")
	flags.StringVar(&raw.namespaces, "namespaces", "default", "comma-separated namespaces to inspect")
	flags.StringVar(&raw.refresh, "refresh-interval", "30s", "minimum 10s, maximum 1h")
	flags.StringVar(&raw.logLevel, "log-level", "info", "debug, info, warn, or error")
	return flags
}

// Usage writes the command line help.
func Usage(w io.Writer) {
	flags := define(&Config{}, &rawFlags{})
	fmt.Fprintln(w, "Usage: credential-rotation-readiness [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Rotaseer reads ESO, workload and event objects in the given namespaces and serves a read-only API.")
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
