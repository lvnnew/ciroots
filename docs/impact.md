# impact

Answer: if I change these template files (or this base…head range), which consumer projects are affected — and are they on a moving branch or a pinned tag/sha?

The result is project/file level. Jobs are not analyzed: it does not tell you which consumer jobs inherit the change (see [roadmap](roadmap.md)).

## Live example

```bash
ciroots impact --project northwind/ci-templates \
  --files templates/go-test.yml \
  -s snapshot.json

ciroots impact --project northwind/ci-templates \
  --base v1.2.0 --head HEAD \
  -s snapshot.json --token "$CIROOTS_TOKEN"

ciroots impact --example-job   # print a ready-to-paste .gitlab-ci.yml
```

Default output is markdown. Use `--format table|json|csv` for other formats.

Consumers that use a template through `component:` or `remote:` are recorded in the snapshot but not matched by `impact`.

`impact` does not validate consumer pipelines against the new template version.

## MR comment

`--comment-mr <iid>` creates one note on the merge request and updates it on later runs (found by a hidden `<!-- ciroots-impact -->` marker).

| Input | Source |
|-------|--------|
| GitLab URL | `--url`, `CIROOTS_URL`, `CI_API_V4_URL` |
| Project of the MR | `CI_PROJECT_ID`, else `--project` |
| Token | `--token`, `CIROOTS_TOKEN` — `api` scope |

`CI_JOB_TOKEN` cannot write MR notes.

## Token scopes

| Action | Scope |
|--------|-------|
| `scan`, `impact --base/--head` | `read_api` |
| `impact --comment-mr` | `api` |

## CI job

`ciroots impact --example-job` prints two jobs for the templates project:

- `ciroots-snapshot` scans on default-branch pipelines (add a pipeline schedule to keep it fresh) and stores `snapshot.json` as an artifact;
- `ciroots-impact` runs on merge requests, downloads that artifact and comments on the MR, without rescanning the group.

Both download a pinned release binary into an Alpine image.

- The MR job fails with HTTP 404 until one default-branch pipeline with `ciroots-snapshot` has succeeded.
- A partial scan (exit `3`) fails the snapshot job, so the MR job keeps using the last successful snapshot.
- Least privilege: set `CIROOTS_TOKEN` to a project access token (`api`) for the templates project only, and `CIROOTS_SCAN_TOKEN` to a protected `read_api` token that can read the consumers.
- `snapshot.json` lists consumer project paths; anyone who can download the templates project's artifacts can see them.
