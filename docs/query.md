# who-uses · what-uses · graph

## who-uses

```bash
ciroots who-uses templates/go-test.yml -s snapshot.json
ciroots who-uses northwind/ci-templates:templates/go-test.yml -s snapshot.json
ciroots who-uses northwind/ci-templates:templates/go-test.yml.go-unit -s snapshot.json --format json
```

Shows consumer project, file, ref, pin (moving branch vs pinned tag/sha), include kind, and chain hop count.

A `.job` suffix labels the rows with that job; it does not narrow the list to consumers that actually use the job.

## what-uses

```bash
ciroots what-uses northwind/payments/payments-api -s snapshot.json
ciroots what-uses northwind/payments/payments-api -s snapshot.json --format markdown
```

## graph

```bash
ciroots graph -s snapshot.json --focus ci-templates
ciroots graph -s snapshot.json --format dot > graph.dot
```

Default format is Mermaid (`flowchart LR`). Paste into GitLab/GitHub markdown or any Mermaid renderer.
