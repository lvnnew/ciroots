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
	own := map[string]any{"id": 5, "body": marker + "\nold"}
	other := map[string]any{"id": 9, "body": "## ciroots impact\nhuman note"}

	for _, tc := range []struct {
		name      string
		page2     []map[string]any
		putStatus int
		updated   bool
		writes    []string
	}{
		{name: "creates", writes: []string{"POST " + notes}},
		{name: "updates from second page", page2: []map[string]any{own}, updated: true, writes: []string{"PUT " + notes + "/5"}},
		{name: "recreates when not editable", page2: []map[string]any{own}, putStatus: http.StatusForbidden,
			writes: []string{"PUT " + notes + "/5", "POST " + notes}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					if r.URL.Query().Get("page") == "1" {
						w.Header().Set("X-Next-Page", "2")
						_ = json.NewEncoder(w).Encode([]map[string]any{other})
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
				t.Fatalf("updated=%v writes=%v", updated, writes)
			}
		})
	}
}
