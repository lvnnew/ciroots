# Security

## Reporting

Please open a private GitHub security advisory on [lvnnew/ciroots](https://github.com/lvnnew/ciroots) for vulnerabilities.

## Design notes

- Snapshots intentionally omit CI `variables` **values** so secrets are not persisted.
- `remote:` includes are recorded but not fetched unless `--fetch-remote` is set.
- Tokens (`CIROOTS_TOKEN`) are only used for GitLab API calls: `scan` and ref compare (`read_api`), and `impact --comment-mr` (`api`; creates or updates one MR note).
- An `api` token available to merge request pipelines can be read by anyone able to edit that pipeline. Prefer a project access token for the templates project and a separate protected `read_api` token for scanning.
