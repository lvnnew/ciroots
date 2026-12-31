package impact

import (
	"strings"
	"testing"

	"github.com/lvnnew/ciroots/internal/version"
)

func TestExampleJobChecksumExactMatch(t *testing.T) {
	job := ExampleJob()
	if strings.Contains(job, `grep -F " ${ARCHIVE}"`) {
		t.Fatal("ExampleJob still uses substring grep that matches .sbom.json")
	}
	if !strings.Contains(job, `grep -E "  ${ARCHIVE}$"`) {
		t.Fatal("ExampleJob must match exact checksum filename with end anchor")
	}
	pin := ExamplePinVersion()
	if !strings.Contains(job, `CIROOTS_VERSION: "`+pin+`"`) {
		t.Fatalf("ExampleJob should pin CIROOTS_VERSION to running binary version %q", pin)
	}
}

func TestExamplePinVersionStripsDev(t *testing.T) {
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "0.1.1-dev"
	if got := ExamplePinVersion(); got != "0.1.1" {
		t.Fatalf("got %q", got)
	}
}

func TestExamplePinVersionStripsLeadingVAndGitDescribe(t *testing.T) {
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "v0.1.0-2-g1209080"
	got := ExamplePinVersion()
	if got != "0.1.0" {
		t.Fatalf("got %q", got)
	}
	job := ExampleJob()
	if strings.Contains(job, `CIROOTS_VERSION: "v0.1.0"`) {
		t.Fatal("must not pin leading v (download URL would be .../vv0.1.0/)")
	}
	if !strings.Contains(job, `CIROOTS_VERSION: "0.1.0"`) {
		t.Fatal("expected pin 0.1.0")
	}
}

func TestExampleJobWithPin(t *testing.T) {
	job := ExampleJobWithPin("v0.1.0")
	if !strings.Contains(job, `CIROOTS_VERSION: "0.1.0"`) {
		t.Fatal(job)
	}
}
