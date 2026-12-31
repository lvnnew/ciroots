package version

import "testing"

func TestIsPublishedRelease(t *testing.T) {
	yes := []string{"0.1.0", "v0.1.1", "0.1.1-rc.1", "0.2.0-beta.1"}
	no := []string{
		"", "unknown", "1209080", "1209080-dirty",
		"0.1.0-2-g1209080", "v0.1.0-2-g1209080-dirty",
		"0.1.0-dev", "0.1.0-SNAPSHOT-784b478", "v0.1.0-SNAPSHOT-abc",
	}
	for _, v := range yes {
		if !IsPublishedRelease(v) {
			t.Fatalf("expected published: %q", v)
		}
	}
	for _, v := range no {
		if IsPublishedRelease(v) {
			t.Fatalf("expected not published: %q", v)
		}
	}
}

func TestPublishedPin(t *testing.T) {
	if p, ok := PublishedPin("0.1.0-SNAPSHOT-784b478"); ok || p != "" {
		t.Fatalf("snapshot must not pin: %q %v", p, ok)
	}
	if p, ok := PublishedPin("v0.1.0-2-gabc"); ok {
		t.Fatalf("git-describe must not pin: %q", p)
	}
	if p, ok := PublishedPin("v0.1.1"); !ok || p != "0.1.1" {
		t.Fatalf("got %q %v", p, ok)
	}
}

func TestReleasePinExplicit(t *testing.T) {
	if got := ReleasePin("v0.1.0"); got != "0.1.0" {
		t.Fatalf("got %q", got)
	}
	if got := ReleasePin("0.1.0-SNAPSHOT-x"); got != "0.1.0" {
		t.Fatalf("got %q", got)
	}
}
