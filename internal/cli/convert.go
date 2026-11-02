package cli

import (
	"context"
	"fmt"

	"github.com/riseagain-digital/rotaseer/internal/convert"
)

const convertHelp = `Usage: rotaseer convert eso [--strict] <file>

Turns External Secrets Operator manifests into rotaseer manifests:
SecretStore to SecretSource, ClusterSecretStore to ClusterSecretSource,
ExternalSecret to SyncedSecret, and ClusterExternalSecret to one SyncedSecret
per listed namespace. Other objects are copied as they are. The result goes
to stdout. Fields without a rotaseer equivalent are listed on stderr and left
out. Use - as the file to read stdin.
`

func runConvert(_ context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "convert", convertHelp)
	strict := fs.Bool("strict", false, "exit with code 1 when anything was not converted")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) == 0 {
		return fs.usageError("expected a source format, only eso is supported")
	}
	if pos[0] != "eso" {
		return fs.usageError("unknown source format %q, only eso is supported", pos[0])
	}
	if len(pos) != 2 {
		return fs.usageError("expected one file")
	}
	data, err := readInput(pos[1])
	if err != nil {
		return e.errorf("convert: %v", err)
	}
	res, err := convert.ESO(data)
	if err != nil {
		return e.errorf("convert %s: %v", pos[1], err)
	}
	_, _ = e.stdout.Write(res.YAML)
	for _, issue := range res.Issues {
		fmt.Fprintf(e.stderr, "Not converted: %s\n", issue)
	}
	fmt.Fprintf(e.stderr, "Converted %d objects, copied %d, skipped %d, %d issues.\n", res.Converted, res.Passed, res.Skipped, len(res.Issues))
	if *strict && (len(res.Issues) > 0 || res.Skipped > 0) {
		return exitError
	}
	return exitOK
}
