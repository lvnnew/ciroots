# Security

## Reporting

Please open a private GitHub security advisory on [lvnnew/ciroots](https://github.com/lvnnew/ciroots) for vulnerabilities.

## Design notes

- Snapshots intentionally omit CI `variables` **values** so secrets are not persisted.
- `remote:` includes are recorded but not fetched unless `--fetch-remote` is set.
- Tokens (`CIROOTS_TOKEN`) are only used for live `scan` / `impact --lint` / compare APIs.
