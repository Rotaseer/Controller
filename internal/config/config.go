package config

import (
	"errors"
	"flag"
	"log/slog"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

type Config struct {
	ListenAddress   string
	Kubeconfig      string
	WebRoot         string
	Namespaces      []string
	RefreshInterval time.Duration
	LogLevel        slog.Level
}

func Parse(args []string) (Config, error) {
	flags := flag.NewFlagSet("credential-rotation-readiness", flag.ContinueOnError)
	flags.SetOutput(new(discardWriter))
	var cfg Config
	var namespaceList string
	var refresh string
	var logLevel string
	flags.StringVar(&cfg.ListenAddress, "listen", "127.0.0.1:8080", "HTTP listen address")
	flags.StringVar(&cfg.Kubeconfig, "kubeconfig", "", "kubeconfig path; defaults to in-cluster or the user's kubeconfig")
	flags.StringVar(&cfg.WebRoot, "web-root", "", "directory containing the built dashboard; empty disables static files")
	flags.StringVar(&namespaceList, "namespaces", "default", "comma-separated namespaces to inspect")
	flags.StringVar(&refresh, "refresh-interval", "30s", "minimum 10s, maximum 1h")
	flags.StringVar(&logLevel, "log-level", "info", "debug, info, warn, or error")
	if err := flags.Parse(args); err != nil {
		return Config{}, errors.New("invalid command line")
	}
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

type discardWriter struct{}

func (*discardWriter) Write(p []byte) (int, error) { return len(p), nil }
