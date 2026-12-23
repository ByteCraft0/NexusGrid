package buildinfo

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunVersion(t *testing.T) {
	for _, component := range []string{"controller", "worker", "nexus"} {
		t.Run(component, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			code := Run(component, []string{"--version"}, &stdout, &stderr)

			if code != 0 {
				t.Fatalf("expected exit code 0, got %d", code)
			}

			expected := "NexusGrid " + component + " " + Version + "\n"

			if stdout.String() != expected {
				t.Fatalf("unexpected output: %q", stdout.String())
			}

			if stderr.Len() != 0 {
				t.Fatal("unexpected stderr output")
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run("nexus", []string{"--help"}, &stdout, &stderr)

	if code != 0 || !strings.Contains(stdout.String(), "Usage:") {
		t.Fatal("help command failed")
	}
}

func TestRuntimeUnavailable(t *testing.T) {
	for _, args := range [][]string{nil, {"--unknown"}} {
		var stdout, stderr bytes.Buffer

		code := Run("controller", args, &stdout, &stderr)

		if code != 2 {
			t.Fatalf("expected exit code 2, got %d", code)
		}

		if !strings.Contains(stderr.String(), "runtime not implemented") {
			t.Fatal("missing runtime status")
		}
	}
}
