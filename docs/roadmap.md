# Roadmap

v0.1 ships the core loop: scan → snapshot → who-uses / impact / audit / HTML report.

## Next

- Richer `spec:inputs` / include:rules evaluation with a declared variable context file
- Optional fetch+parse for `remote:` and CI components (with allowlist)
- Job-level impact (which concrete jobs inherit a changed hidden job)
- Watch mode / incremental rescan
- GitLab CI component catalog awareness
- Signed snapshot attestation

## Non-goals

- Replacing GitLab CI lint or the pipeline editor
- Writing or mutating CI configs
- Storing secret values from CI files
