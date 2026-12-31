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

`--example-job` pins `CIROOTS_VERSION` from a published release binary (semver without a leading `v`). Snapshots, git-describe, and `-dev` builds resolve GitHub `releases/latest` at job runtime and verify checksums with an exact filename match (so SBOM lines in the checksums file do not fail the job). Override with `--pin-version 0.1.1` when you want a fixed download.

Default output is markdown. Use `--format table|json|csv` for other formats. When the snapshot has unresolved `$variables` in includes, the markdown/MR note warns that consumers may be hidden.

Consumers that use a template through `component:` or `remote:` are recorded in the snapshot but not matched by `impact`.

`impact` does not validate consumer pipelines against the new template version.

## MR comment

`--comment-mr <iid>` creates one note on the merge request and updates it on later runs (own note only, marked `<!-- ciroots-impact -->`).

| Input | Source |
|-------|--------|
| GitLab URL | `--url`, `CIROOTS_URL`, `CI_API_V4_URL` |
| Project of the MR | `--project` (default); `--mr-project` when the MR lives elsewhere (path or numeric ID) |
| Token | `--token`, `CIROOTS_TOKEN` — `api` scope |

`CI_JOB_TOKEN` cannot write MR notes. Notes authored by another user with the same marker are left alone.

## Token scopes

| Action | Scope |
|--------|-------|
| `scan`, `impact --base/--head` | `read_api` |
| `impact --comment-mr` | `api` |

## CI job

`ciroots impact --example-job` prints two jobs for the templates project:

- `ciroots-snapshot` scans on default-branch pipelines (add a pipeline schedule to keep it fresh) and stores `snapshot.json` as an artifact;
- `ciroots-impact` runs on merge requests, downloads that artifact and comments on the MR, without rescanning the group.

Both download a release binary (arch from `uname -m`, SHA-256 verified) into Alpine (`stage: test`) — pinned for release builds, or resolved from `releases/latest` otherwise. GitLab does not create a pipeline whose only jobs are in `.pre` or `.post`, so a snapshot-only schedule or an impact-only MR pipeline would never run. If the project defines a custom `stages` list, change `stage: test` to one of those stages.

- If the default-branch snapshot artifact is missing or expired, `ciroots-impact` falls back to a fresh `scan`.
- A partial scan (exit `3`) fails the snapshot job; the MR job then rescans or keeps the last successful artifact.
- Override `CIROOTS_DOWNLOAD_BASE` to point at a local build mirror.
- Least privilege: `CIROOTS_TOKEN` (`api`) for the templates project; optional `CIROOTS_SCAN_TOKEN` (`read_api`) for consumers.
- `snapshot.json` lists consumer project paths; anyone who can download the templates project's artifacts can see them.
