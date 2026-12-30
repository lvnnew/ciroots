package gitlab

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListGroupProjects_Pagination(t *testing.T) {
	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "tok" {
			t.Fatalf("missing token")
		}
		if !strings.Contains(r.URL.Path, "/groups/acme%2Fplatform/projects") &&
			!strings.Contains(r.URL.Path, "/groups/acme/platform/projects") {
			// PathEscape may encode slash
			if !strings.HasPrefix(r.URL.Path, "/api/v4/groups/") {
				t.Fatalf("path %s", r.URL.Path)
			}
		}
		page++
		if page == 1 {
			w.Header().Set("X-Next-Page", "2")
			_ = json.NewEncoder(w).Encode([]Project{{ID: 1, PathWithNamespace: "acme/a"}})
			return
		}
		w.Header().Set("X-Next-Page", "")
		_ = json.NewEncoder(w).Encode([]Project{{ID: 2, PathWithNamespace: "acme/b", Archived: true}})
	}))
	defer srv.Close()

	c := New(srv.URL, "tok")
	c.PerPage = 1
	projects, err := c.ListGroupProjects(context.Background(), "acme/platform", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 2 {
		t.Fatalf("got %d", len(projects))
	}
}

func TestFileContent_Base64(t *testing.T) {
	content := "include:\n  - local: x.yml\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content":  base64.StdEncoding.EncodeToString([]byte(content)),
			"encoding": "base64",
			"blob_id":  "abc123",
		})
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	got, sha, err := c.FileContent(context.Background(), "acme/p", ".gitlab-ci.yml", "main")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content || sha != "abc123" {
		t.Fatalf("%q %q", got, sha)
	}
}

func TestRateLimitRetry(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(Project{ID: 9, PathWithNamespace: "acme/p"})
	}))
	defer srv.Close()
	c := New(srv.URL, "t")
	c.MaxRetries = 2
	p, err := c.GetProject(context.Background(), "acme/p")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != 9 || n < 2 {
		t.Fatalf("id=%d n=%d", p.ID, n)
	}
}

func TestAPIErrorNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"message":"404"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "t")
	_, err := c.GetProject(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected error")
	}
	ae, ok := err.(*APIError)
	if !ok || !ae.NotFound() {
		t.Fatalf("%v", err)
	}
}
