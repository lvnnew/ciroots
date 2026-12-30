package scan

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScanListingTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	for name, opts := range map[string]Options{
		"group":   {Group: "acme"},
		"project": {Projects: []string{"acme/app"}},
	} {
		t.Run(name, func(t *testing.T) {
			opts.BaseURL = srv.URL
			opts.Token = "tok"
			opts.Timeout = 50 * time.Millisecond
			opts.Progress = func(string) {}
			snap, err := Run(context.Background(), opts)
			if snap != nil || !errors.Is(err, errListingTimeout) {
				t.Fatalf("snap=%v err=%v", snap, err)
			}
		})
	}
}
