package cli

// pinLabel formats the PIN column for who-uses / impact tables.
func pinLabel(pinned, moving bool, refKind, edgeKind string) string {
	if pinned {
		return "pinned"
	}
	if moving {
		return "moving"
	}
	if edgeKind == "local" || edgeKind == "template" || refKind == "n/a" || refKind == "template" {
		if edgeKind == "template" || refKind == "template" {
			return "template"
		}
		return "local"
	}
	if refKind != "" {
		return refKind
	}
	return "local"
}
