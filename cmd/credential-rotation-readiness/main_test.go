package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		_, code, ok := parseArgs([]string{flag}, &stdout, &stderr)
		if ok || code != 0 || !strings.Contains(stdout.String(), "Usage:") || stderr.Len() != 0 {
			t.Errorf("%s: ok=%v code=%d stdout=%q stderr=%q", flag, ok, code, stdout.String(), stderr.String())
		}
	}

	var stdout, stderr bytes.Buffer
	_, code, ok := parseArgs([]string{"--refresh-interval=1s"}, &stdout, &stderr)
	if ok || code != 2 || !strings.Contains(stderr.String(), "refresh interval") || !strings.Contains(stderr.String(), "--help") {
		t.Errorf("bad flag: ok=%v code=%d stderr=%q", ok, code, stderr.String())
	}

	cfg, _, ok := parseArgs([]string{"--context=k3d-trial", "--namespaces=billing,checkout"}, &stdout, &stderr)
	if !ok || cfg.Context != "k3d-trial" || len(cfg.Namespaces) != 2 {
		t.Errorf("valid flags: ok=%v cfg=%#v", ok, cfg)
	}
}
