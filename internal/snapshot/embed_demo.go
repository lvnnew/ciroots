package snapshot

import _ "embed"

//go:embed embed/demo.json
var embeddedDemo []byte

func init() {
	demoJSON = embeddedDemo
}
