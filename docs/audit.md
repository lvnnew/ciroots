# audit

Static checks over a snapshot.

## Live example

```bash
ciroots audit -s snapshot.json
ciroots audit -s snapshot.json --fail-on high   # exit 2 for CI gates
ciroots audit -s snapshot.json --format json
```

## Rules

| Rule | Severity | Meaning |
|------|----------|---------|
| `broken-include` | high | Missing/unreadable include target |
| `invalid-config` | high | CI YAML with more than two documents (GitLab rejects) |
| `empty-glob` | high | `local:` glob matched no files |
| `unpinned-include` | medium | Project/component include on a moving branch |
| `no-access` | medium | CI file returned HTTP 403 |
| `version-spread` | medium | Same template included at multiple refs |
| `outdated-ref` | low | Multiple tags in use for one template |
| `unused-template-file` | low | Template-looking file with no consumers |
| `unused-hidden-job` | info | Hidden job never `extends` / `!reference`d |
| `no-ci` | info | Project has no CI config |

"Unused" means unused within the snapshot: projects the scan could not read are not counted.

`--fail-on critical|high|medium|low|info` fails the process (exit 2) when any finding meets the threshold.
