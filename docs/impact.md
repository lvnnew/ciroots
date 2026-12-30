# impact

Answer: if I change these template files (or this base…head range), which consumer projects/jobs are affected — and are they on a moving branch or a pinned tag/sha?

## Live example

```bash
ciroots impact --project northwind/ci-templates \
  --files templates/go-test.yml \
  -s snapshot.json

ciroots impact --project northwind/ci-templates \
  --base v1.2.0 --head HEAD \
  -s snapshot.json --token "$CIROOTS_TOKEN"

ciroots impact --example-job   # print a ready-to-paste .gitlab-ci.yml job
```

Markdown output is suitable for an MR comment. Optional `--lint` calls GitLab’s CI lint API on affected consumers.

Use `--format table|json|csv` when you need machine-readable output instead of markdown.
