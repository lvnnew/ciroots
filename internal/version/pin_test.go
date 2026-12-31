package version

import "testing"

func TestReleasePin(t *testing.T) {
	cases := map[string]string{
		"":                        FallbackRelease,
		"unknown":                 FallbackRelease,
		"v0.1.0":                  "0.1.0",
		"0.1.0":                   "0.1.0",
		"v0.1.0-2-g1209080":       "0.1.0",
		"0.1.0-2-g1209080":        "0.1.0",
		"v0.1.0-2-g1209080-dirty": "0.1.0",
		"0.1.1-dev":               "0.1.1",
		"v0.1.1-dev":              "0.1.1",
		"0.1.1-rc.1":              "0.1.1-rc.1",
		"0.1.0+meta":              "0.1.0",
		"1209080":                 FallbackRelease,
		"1209080-dirty":           FallbackRelease,
	}
	for in, want := range cases {
		if got := ReleasePin(in); got != want {
			t.Fatalf("ReleasePin(%q)=%q want %q", in, got, want)
		}
	}
}
