package scan

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// ParseVarFlags parses KEY=VALUE pairs from --var flags.
func ParseVarFlags(pairs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("invalid --var %q (want KEY=VALUE)", p)
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, nil
}

// LoadVarsFile loads KEY=VALUE lines (or KEY: VALUE YAML-ish) from a file.
// Values are used only for include-path expansion and are not written into the snapshot.
func LoadVarsFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var k, v string
		switch {
		case strings.Contains(line, "="):
			k, v, _ = strings.Cut(line, "=")
		case strings.Contains(line, ":"):
			k, v, _ = strings.Cut(line, ":")
		default:
			_ = f.Close()
			return nil, fmt.Errorf("%s: invalid line %q (want KEY=VALUE)", path, line)
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k == "" {
			continue
		}
		out[k] = v
	}
	err = sc.Err()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return out, err
}
