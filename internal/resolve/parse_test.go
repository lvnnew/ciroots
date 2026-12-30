package resolve

import (
	"strings"
	"testing"
)

func TestParseCIYAML_IncludesAndJobs(t *testing.T) {
	yaml := `
stages: [build, test]
include:
  - local: ci/*.yml
  - project: acme/ci-templates
    file: templates/go.yml
    ref: v1.2.0
  - template: Jobs/SAST.gitlab-ci.yml
  - component: gitlab.com/acme/comp/sast@1.0.0
    inputs:
      stage: test
  - remote: https://example.com/x.yml
  - project: acme/other
    file:
      - a.yml
      - b.yml
    ref: $CI_COMMIT_SHA

variables:
  SECRET_TOKEN: "should-never-appear-in-snapshot"
  DATABASE_URL: "postgres://user:pass@host/db"

.spec:
  script: ["true"]

build:
  stage: build
  extends: .spec
  script:
    - echo hi

.test-base:
  stage: test

unit:
  extends: [.test-base, .spec]
  variables:
    TOKEN: "secret-value"
`

	p, err := ParseCIYAML([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Stages) != 2 {
		t.Fatalf("stages: %v", p.Stages)
	}
	if len(p.Includes) < 6 {
		t.Fatalf("includes got %d: %+v", len(p.Includes), p.Includes)
	}
	kinds := map[string]int{}
	for _, in := range p.Includes {
		kinds[in.Kind]++
	}
	for _, want := range []string{"local", "project", "template", "component", "remote"} {
		if kinds[want] == 0 {
			t.Fatalf("missing include kind %s in %#v", want, kinds)
		}
	}
	// project with two files → two includes
	if kinds["project"] < 3 {
		t.Fatalf("expected >=3 project includes, got %d", kinds["project"])
	}

	var hidden, build bool
	for _, j := range p.Jobs {
		if j.Name == ".spec" && j.Hidden {
			hidden = true
		}
		if j.Name == "build" {
			build = true
			if len(j.Extends) != 1 || j.Extends[0] != ".spec" {
				t.Fatalf("build extends: %v", j.Extends)
			}
		}
		if j.Name == "unit" && len(j.Extends) != 2 {
			t.Fatalf("unit extends: %v", j.Extends)
		}
	}
	if !hidden || !build {
		t.Fatalf("jobs incomplete: %+v", p.Jobs)
	}
}

func TestParseCIYAML_ReferenceAndTrigger(t *testing.T) {
	yaml := `
.hidden:
  variables:
    X: 1

job:
  script:
    - !reference [.hidden, variables]
  trigger:
    include:
      - project: acme/child
        file: .gitlab-ci.yml
        ref: main
`
	p, err := ParseCIYAML([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	var foundRef, foundTrig bool
	for _, j := range p.Jobs {
		if j.Name == "job" {
			for _, r := range j.References {
				if strings.Contains(r, ".hidden") {
					foundRef = true
				}
			}
			if j.Trigger != nil && len(j.Trigger.Include) == 1 {
				foundTrig = true
			}
		}
	}
	if !foundRef {
		t.Fatalf("expected !reference capture, jobs=%+v", p.Jobs)
	}
	if !foundTrig {
		t.Fatalf("expected trigger include, jobs=%+v", p.Jobs)
	}
}

func TestExpandKnown(t *testing.T) {
	got, unresolved := ExpandKnown("proj/$CI_PROJECT_NAMESPACE/x", map[string]string{
		"CI_PROJECT_NAMESPACE": "acme",
	})
	if got != "proj/acme/x" {
		t.Fatalf("got %q", got)
	}
	if len(unresolved) != 0 {
		t.Fatalf("unresolved %v", unresolved)
	}
	got, unresolved = ExpandKnown("$UNKNOWN/file.yml", nil)
	if !strings.Contains(got, "$UNKNOWN") {
		t.Fatalf("should keep unresolved: %q", got)
	}
	if len(unresolved) != 1 || unresolved[0] != "UNKNOWN" {
		t.Fatalf("unresolved=%v", unresolved)
	}
}

func TestParse_DoesNotRequireSecretValues(t *testing.T) {
	// Ensure parser ignores variables mapping values (sanitization contract at scan layer)
	yaml := "variables:\n  A: secret\ninclude:\n  - local: a.yml\n"
	p, err := ParseCIYAML([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Includes) != 1 || p.Includes[0].Local != "a.yml" {
		t.Fatalf("%+v", p.Includes)
	}
}
