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
