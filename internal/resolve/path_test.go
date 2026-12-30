package resolve

import "testing"

func TestNormalizeRepoPath(t *testing.T) {
	cases := map[string]string{
		"/ci/danger-review.yml": "ci/danger-review.yml",
		"./ci/a.yml":            "ci/a.yml",
		"ci/../ci/b.yml":        "ci/b.yml",
		"templates/go.yml":      "templates/go.yml",
		"":                      "",
		"/":                     "",
	}
	for in, want := range cases {
		if got := NormalizeRepoPath(in); got != want {
			t.Fatalf("NormalizeRepoPath(%q)=%q want %q", in, got, want)
		}
	}
}

func TestEncodeFilePathNoLeadingSlash(t *testing.T) {
	enc := EncodeFilePath("/ci/danger-review.yml")
	if enc == "" || enc[0] == '%' && len(enc) >= 3 && enc[:3] == "%2F" {
		t.Fatalf("leading slash encoded as %%2F: %q", enc)
	}
	if enc != "ci%2Fdanger-review.yml" {
		t.Fatalf("got %q", enc)
	}
}

func TestParseCIConfigPath(t *testing.T) {
	at := ParseCIConfigPath("tech-docs/ci-translation/gitlab-operator.yml@gitlab-com/localization/ci-translation-overlays")
	if !at.IsCrossProject || at.OtherProject != "gitlab-com/localization/ci-translation-overlays" {
		t.Fatalf("%+v", at)
	}
	if at.OtherPath != "tech-docs/ci-translation/gitlab-operator.yml" {
		t.Fatalf("path %q", at.OtherPath)
	}
	withRef := ParseCIConfigPath("file.yml@group/proj:v1.2.0")
	if !withRef.IsCrossProject || withRef.OtherRef != "v1.2.0" {
		t.Fatalf("%+v", withRef)
	}
	url := ParseCIConfigPath("https://gitlab.com/acme/tpl/-/raw/main/ci/base.yml")
	if !url.IsCrossProject || url.OtherProject != "acme/tpl" || url.OtherRef != "main" || url.OtherPath != "ci/base.yml" {
		t.Fatalf("%+v", url)
	}
	plain := ParseCIConfigPath("/ci/pipeline.yml")
	if plain.IsCrossProject || plain.LocalPath != "ci/pipeline.yml" {
		t.Fatalf("%+v", plain)
	}
}

func TestLooksLikeSemverTag(t *testing.T) {
	for _, ok := range []string{"v1.2.0", "1.4.0", "v2.0.0-rc1"} {
		if !LooksLikeSemverTag(ok) {
			t.Fatalf("%s should be semver-like", ok)
		}
	}
	for _, no := range []string{"main", "master", "feature/x", ""} {
		if LooksLikeSemverTag(no) {
			t.Fatalf("%s should not be semver-like", no)
		}
	}
}
