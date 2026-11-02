// Package cli holds the local commands of the rotaseer binary: file
// encryption, ESO conversion and direct provider access.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// Stdin is read by put and by edit prompts. Tests replace it.
var Stdin io.Reader = os.Stdin

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

const usage = `Usage: rotaseer <command> [flags]

Cluster components:
  controller     Sync secrets from cloud stores into Kubernetes Secrets
  server         Serve the read-only API and the dashboard

Local files:
  keygen         Create an age identity and print its public recipient
  encrypt        Encrypt the values of a YAML, JSON or dotenv file
  decrypt        Decrypt a file and print it
  edit           Decrypt a file into your editor and encrypt it again

Migration:
  convert eso    Turn ESO manifests into rotaseer manifests

Remote stores:
  get-versions   List the versions of a remote key, without values
  put            Write a new version of a remote key

Run "rotaseer <command> --help" for the flags of a command.
`

type command struct {
	summary string
	run     func(ctx context.Context, env *env, args []string) int
}

var commands map[string]command

func init() {
	commands = map[string]command{
		"keygen":       {"Create an age identity", runKeygen},
		"encrypt":      {"Encrypt a file", runEncrypt},
		"decrypt":      {"Decrypt a file", runDecrypt},
		"edit":         {"Edit an encrypted file", runEdit},
		"convert":      {"Convert ESO manifests", runConvert},
		"get-versions": {"List versions of a remote key", runGetVersions},
		"put":          {"Write a remote key", runPut},
	}
}

type env struct {
	stdout, stderr io.Writer
}

func (e *env) errorf(format string, args ...any) int {
	fmt.Fprintf(e.stderr, "rotaseer: "+format+"\n", args...)
	return exitError
}

// Run runs one CLI command. args[0] is the command name. It returns the
// process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	e := &env{stdout: stdout, stderr: stderr}
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	name := args[0]
	switch name {
	case "help", "-h", "-help", "--help":
		if len(args) > 1 {
			if c, ok := commands[args[1]]; ok {
				return c.run(ctx, e, []string{"--help"})
			}
		}
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	c, ok := commands[name]
	if !ok {
		fmt.Fprintf(stderr, "rotaseer: unknown command %q\n\n%s", name, usage)
		return exitUsage
	}
	return c.run(ctx, e, args[1:])
}

// flagSet builds a flag set whose help goes to stdout and whose errors go to
// stderr, with the given usage header.
type flagSet struct {
	*flag.FlagSet
	header string
	e      *env
}

func newFlagSet(e *env, name, header string) *flagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return &flagSet{FlagSet: fs, header: header, e: e}
}

func (fs *flagSet) help() string {
	var b strings.Builder
	b.WriteString(fs.header)
	hasFlags := false
	fs.VisitAll(func(*flag.Flag) { hasFlags = true })
	if hasFlags {
		b.WriteString("\nFlags:\n")
		fs.SetOutput(&b)
		fs.PrintDefaults()
		fs.SetOutput(io.Discard)
	}
	return b.String()
}

// parse reads flags anywhere among the arguments and returns the positional
// ones. The second result is the exit code when parsing should stop.
func (fs *flagSet) parse(args []string) ([]string, int, bool) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(fs.e.stdout, fs.help())
				return nil, exitOK, false
			}
			fmt.Fprintf(fs.e.stderr, "rotaseer %s: %v\n\n%s", fs.Name(), err, fs.help())
			return nil, exitUsage, false
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, 0, true
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func (fs *flagSet) usageError(format string, args ...any) int {
	fmt.Fprintf(fs.e.stderr, "rotaseer %s: %s\n\n%s", fs.Name(), fmt.Sprintf(format, args...), fs.help())
	return exitUsage
}

// listFlag collects a repeatable flag. Commas also split values.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*l = append(*l, part)
		}
	}
	return nil
}
