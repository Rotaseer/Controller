// Package controller is the sync engine. It reads remote values through the
// providers and writes Kubernetes Secrets. It is the only part of Rotaseer that
// sees secret values.
package controller

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

// Options configure the controller process.
type Options struct {
	Kubeconfig string
	Context    string
	// Namespaces are the only namespaces the controller watches and writes to.
	Namespaces []string
	// AuthNamespace holds the auth Secrets of ClusterSecretSources.
	AuthNamespace string
	// AllowRollout lets SyncedSecrets with rollout Auto restart workloads.
	AllowRollout bool
	// AllowHTTPVault accepts Vault servers on plain http.
	AllowHTTPVault bool
	// VaultAudience is the token audience for Vault Kubernetes auth.
	VaultAudience       string
	SourceCheckInterval time.Duration
	SyncTimeout         time.Duration
	MetricsAddress      string
	HealthAddress       string
	LeaderElection      bool
	LeaderElectionNS    string
	LogLevel            slog.Level
}

type rawOptions struct {
	namespaces, logLevel string
}

func defineFlags(opts *Options, raw *rawOptions) *flag.FlagSet {
	flags := flag.NewFlagSet("rotaseer controller", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.Kubeconfig, "kubeconfig", "", "kubeconfig path; defaults to in-cluster or the user's kubeconfig")
	flags.StringVar(&opts.Context, "context", "", "kubeconfig context to use; defaults to the current context")
	flags.StringVar(&raw.namespaces, "namespaces", "default", "comma-separated namespaces to watch and write Secrets in")
	flags.StringVar(&opts.AuthNamespace, "auth-namespace", os.Getenv("POD_NAMESPACE"), "namespace that holds ClusterSecretSource auth Secrets; defaults to POD_NAMESPACE")
	flags.BoolVar(&opts.AllowRollout, "allow-rollout", false, "let SyncedSecrets with rollout Auto restart workloads that read the Secret")
	flags.BoolVar(&opts.AllowHTTPVault, "allow-http-vault", false, "accept Vault servers on plain http; tokens then cross the network in clear text, so use it only for dev")
	flags.StringVar(&opts.VaultAudience, "vault-audience", "vault", "audience of ServiceAccount tokens sent to Vault; Vault roles must set the same audience")
	flags.DurationVar(&opts.SourceCheckInterval, "source-check-interval", 5*time.Minute, "how often to check that each source is reachable")
	flags.DurationVar(&opts.SyncTimeout, "sync-timeout", 30*time.Second, "time limit for the provider calls of one sync")
	flags.StringVar(&opts.MetricsAddress, "metrics-address", "0", "metrics listen address; 0 turns metrics off")
	flags.StringVar(&opts.HealthAddress, "health-address", ":8081", "health probe listen address; 0 turns probes off")
	flags.BoolVar(&opts.LeaderElection, "leader-elect", false, "use a Lease so only one replica syncs at a time")
	flags.StringVar(&opts.LeaderElectionNS, "leader-election-namespace", "", "namespace of the Lease; defaults to the auth namespace")
	flags.StringVar(&raw.logLevel, "log-level", "info", "debug, info, warn, or error")
	return flags
}

// ErrHelp is returned when the user asks for -h or --help.
var ErrHelp = flag.ErrHelp

// Usage writes the controller help.
func Usage(w io.Writer) {
	flags := defineFlags(&Options{}, &rawOptions{})
	fmt.Fprintln(w, "Usage: rotaseer controller [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Syncs SyncedSecrets from their SecretSource or ClusterSecretSource into Kubernetes Secrets.")
	fmt.Fprintf(w, "%s\n", `To sync one now: kubectl annotate syncedsecret NAME rotaseer.io/force-sync="$(date +%s)" --overwrite`)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Flags:")
	flags.SetOutput(w)
	flags.PrintDefaults()
}

// ParseOptions reads the controller flags.
func ParseOptions(args []string) (Options, error) {
	var opts Options
	var raw rawOptions
	flags := defineFlags(&opts, &raw)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return Options{}, ErrHelp
		}
		return Options{}, fmt.Errorf("invalid command line: %w", err)
	}
	if flags.NArg() != 0 {
		return Options{}, errors.New("unexpected positional arguments")
	}
	seen := map[string]bool{}
	for _, item := range strings.Split(raw.namespaces, ",") {
		name := strings.TrimSpace(item)
		if name == "" || seen[name] {
			continue
		}
		if len(validation.IsDNS1123Label(name)) > 0 {
			return Options{}, errors.New("namespace must be a valid Kubernetes namespace name")
		}
		seen[name] = true
		opts.Namespaces = append(opts.Namespaces, name)
	}
	if len(opts.Namespaces) == 0 {
		return Options{}, errors.New("at least one namespace is required")
	}
	if opts.AuthNamespace == "" {
		opts.AuthNamespace = "default"
	}
	if len(validation.IsDNS1123Label(opts.AuthNamespace)) > 0 {
		return Options{}, errors.New("auth namespace must be a valid Kubernetes namespace name")
	}
	if opts.LeaderElectionNS == "" {
		opts.LeaderElectionNS = opts.AuthNamespace
	}
	if opts.SourceCheckInterval < 10*time.Second {
		return Options{}, errors.New("source check interval must be at least 10s")
	}
	if opts.SyncTimeout < time.Second || opts.SyncTimeout > 5*time.Minute {
		return Options{}, errors.New("sync timeout must be between 1s and 5m")
	}
	switch strings.ToLower(raw.logLevel) {
	case "debug":
		opts.LogLevel = slog.LevelDebug
	case "info":
		opts.LogLevel = slog.LevelInfo
	case "warn", "warning":
		opts.LogLevel = slog.LevelWarn
	case "error":
		opts.LogLevel = slog.LevelError
	default:
		return Options{}, errors.New("log level must be debug, info, warn, or error")
	}
	return opts, nil
}
