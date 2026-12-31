package impact

import (
	"strings"
	"testing"

	"github.com/lvnnew/ciroots/internal/version"
)

func TestExampleJobChecksumExactMatch(t *testing.T) {
	job := ExampleJobWithPin("0.1.0")
	if strings.Contains(job, `grep -F " ${ARCHIVE}"`) {
		t.Fatal("ExampleJob still uses substring grep that matches .sbom.json")
	}
	if !strings.Contains(job, `grep -E "  ${ARCHIVE}$"`) {
		t.Fatal("ExampleJob must match exact checksum filename with end anchor")
	}
	if !strings.Contains(job, `CIROOTS_VERSION: "0.1.0"`) {
		t.Fatal("expected pinned 0.1.0")
	}
}

func TestExampleJobSnapshotUsesLatest(t *testing.T) {
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "0.1.0-SNAPSHOT-784b478"
	job := ExampleJob()
	if strings.Contains(job, `CIROOTS_VERSION: "0.1.0-SNAPSHOT`) {
		t.Fatal("must not pin snapshot string")
	}
	if !strings.Contains(job, "releases/latest") {
		t.Fatal("snapshot build should resolve releases/latest at runtime")
	}
}

func TestExampleJobGitDescribeUsesLatest(t *testing.T) {
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "v0.1.0-2-g1209080"
	job := ExampleJob()
	if strings.Contains(job, `CIROOTS_VERSION: "0.1.0"`) && !strings.Contains(job, "releases/latest") {
		t.Fatal("git-describe must not hard-pin; use latest or --pin-version")
	}
	if !strings.Contains(job, "releases/latest") {
		t.Fatal("expected runtime latest resolution")
	}
}

func TestExampleJobReleasePins(t *testing.T) {
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "0.1.1"
	job := ExampleJob()
	if !strings.Contains(job, `CIROOTS_VERSION: "0.1.1"`) {
		t.Fatal(job)
	}
	if strings.Contains(job, "releases/latest") {
		t.Fatal("release build must not use latest redirect")
	}
}

func TestExampleJobWithPin(t *testing.T) {
	job := ExampleJobWithPin("v0.1.0")
	if !strings.Contains(job, `CIROOTS_VERSION: "0.1.0"`) {
		t.Fatal(job)
	}
	if strings.Contains(job, `CIROOTS_VERSION: "v0.1.0"`) {
		t.Fatal("must strip leading v")
	}
}
