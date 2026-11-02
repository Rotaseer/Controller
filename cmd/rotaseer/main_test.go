package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/riseagain-digital/rotaseer/internal/config"
	"github.com/riseagain-digital/rotaseer/internal/controller"
)

func TestParseServerArgs(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		_, code, ok := parseServerArgs([]string{flag}, &stdout, &stderr)
		if ok || code != 0 || !strings.Contains(stdout.String(), "Usage:") || stderr.Len() != 0 {
			t.Errorf("%s: ok=%v code=%d stdout=%q stderr=%q", flag, ok, code, stdout.String(), stderr.String())
		}
	}

	var stdout, stderr bytes.Buffer
	_, code, ok := parseServerArgs([]string{"--refresh-interval=1s"}, &stdout, &stderr)
	if ok || code != 2 || !strings.Contains(stderr.String(), "refresh interval") || !strings.Contains(stderr.String(), "--help") {
		t.Errorf("bad flag: ok=%v code=%d stderr=%q", ok, code, stderr.String())
	}

	cfg, _, ok := parseServerArgs([]string{"--context=k3d-trial", "--namespaces=billing,checkout"}, &stdout, &stderr)
	if !ok || cfg.Context != "k3d-trial" || len(cfg.Namespaces) != 2 {
		t.Errorf("valid flags: ok=%v cfg=%#v", ok, cfg)
	}
}

func TestDispatch(t *testing.T) {
	var gotController controller.Options
	var gotServer config.Config
	startController = func(_ context.Context, opts controller.Options, _ *slog.Logger) error {
		gotController = opts
		return nil
	}
	startServer = func(_ context.Context, cfg config.Config, _ *slog.Logger) error {
		gotServer = cfg
		return errors.New("listen failed")
	}
	t.Cleanup(func() { startController, startServer = controller.Run, serve })

	cases := []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{[]string{"controller", "--help"}, 0, "Usage: rotaseer controller", ""},
		{[]string{"server", "--help"}, 0, "Usage: rotaseer server", ""},
		{[]string{"controller", "--sync-timeout=1h"}, 2, "", "sync timeout"},
		{[]string{"server", "--namespaces="}, 2, "", "namespace"},
		{[]string{"controller", "--namespaces=payments"}, 0, "", ""},
		{[]string{"server", "--namespaces=payments"}, 1, "", ""},
		{[]string{"--help"}, 0, "controller", ""},
		{[]string{"no-such-command"}, 2, "", "unknown command"},
	}
	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), tc.args, &stdout, &stderr)
		if code != tc.code || !strings.Contains(stdout.String(), tc.stdout) || !strings.Contains(stderr.String(), tc.stderr) {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tc.args, code, stdout.String(), stderr.String())
		}
	}
	if len(gotController.Namespaces) != 1 || gotController.Namespaces[0] != "payments" {
		t.Errorf("controller options: %+v", gotController)
	}
	if len(gotServer.Namespaces) != 1 || gotServer.Namespaces[0] != "payments" {
		t.Errorf("server config: %+v", gotServer)
	}
}
