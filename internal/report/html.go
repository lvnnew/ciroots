package report

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
)

//go:embed template.html
var htmlTemplate []byte

const dataPlaceholder = "__CIROOTS_DATA__"

// WriteHTML writes a self-contained dashboard with data embedded as JSON.
func WriteHTML(w io.Writer, data *ReportData) error {
	if data == nil {
		return errors.New("report data is nil")
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// A literal "<" could close the surrounding <script> element.
	payload = bytes.ReplaceAll(payload, []byte("<"), []byte(`\u003c`))

	head, tail, ok := bytes.Cut(htmlTemplate, []byte(dataPlaceholder))
	if !ok {
		return errors.New("report template has no data placeholder")
	}
	for _, part := range [][]byte{head, payload, tail} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}
