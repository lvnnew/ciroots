package snapshot

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
)

// DemoJSON is set by embed_demo.go when the generated file exists.
var demoJSON []byte

// LoadDemo returns the embedded demo snapshot.
func LoadDemo() (*Snapshot, error) {
	if len(demoJSON) == 0 {
		return nil, fmt.Errorf("demo snapshot not embedded; run: go run ./scripts/gen-demo")
	}
	data := demoJSON
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		data, err = io.ReadAll(gr)
		closeErr := gr.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// DemoPath is the examples path for the demo snapshot.
func DemoPath() string { return "examples/demo.json" }
