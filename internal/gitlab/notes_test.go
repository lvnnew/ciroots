package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestUpsertMRNote(t *testing.T) {
	const marker = "<!-- m -->"
	const notes = "/api/v4/projects/acme%2Ftpl/merge_requests/7/notes"
	own := map[string]any{"id": 5, "body": marker + "\nold", "author": map[string]any{"id": 42}}
	otherAuthor := map[string]any{"id": 9, "body": marker + "\nother", "author": map[string]any{"id": 99}}
	human := map[string]any{"id": 3, "body": "## ciroots impact\nhuman", "author": map[string]any{"id": 7}}

	for _, tc := range []struct {
		name      string
		page1     []map[string]any
		page2     []map[string]any
		putStatus int
		updated   bool
		writes    []string
	}{
		{
			name:   "creates when only other authors match marker",
			page1:  []map[string]any{otherAuthor, human},
			writes: []string{"POST " + notes},
		},
		{
			name:    "updates own note from second page",
			page1:   []map[string]any{otherAuthor},
			page2:   []map[string]any{own},
			updated: true,
			writes:  []string{"PUT " + notes + "/5"},
		},
		{
			name:      "recreates when own note not editable",
			page1:     []map[string]any{own},
			putStatus: http.StatusForbidden,
			writes:    []string{"PUT " + notes + "/5", "POST " + notes},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v4/user" {
					_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "username": "bot"})
					return
				}
				if r.Method == http.MethodGet {
					if r.URL.Query().Get("page") == "1" {
						if len(tc.page2) > 0 {
							w.Header().Set("X-Next-Page", "2")
						}
						page := tc.page1
						if page == nil {
							page = []map[string]any{human}
						}
						_ = json.NewEncoder(w).Encode(page)
						return
					}
					_ = json.NewEncoder(w).Encode(tc.page2)
					return
				}
				writes = append(writes, r.Method+" "+r.URL.EscapedPath())
				var in map[string]string
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in["body"] != marker+"\nnew" {
					t.Errorf("body %v %v", in, err)
				}
				if r.Method == http.MethodPut && tc.putStatus != 0 {
					w.WriteHeader(tc.putStatus)
				}
			}))
			defer srv.Close()

			updated, err := New(srv.URL, "tok").UpsertMRNote(context.Background(), "acme/tpl", 7, marker, marker+"\nnew")
			if err != nil {
				t.Fatal(err)
			}
			if updated != tc.updated || !slices.Equal(writes, tc.writes) {
				t.Fatalf("updated=%v writes=%v want updated=%v writes=%v", updated, writes, tc.updated, tc.writes)
			}
		})
	}
}
