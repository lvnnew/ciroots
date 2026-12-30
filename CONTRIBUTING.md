# Contributing

## Requirements

- Go **1.24+** (see `go.mod`)
- `make test` before opening a PR

## Workflow

```bash
git clone https://github.com/lvnnew/ciroots.git
cd ciroots
make build
make test
make gen-demo   # refresh embedded demo if fixtures change
```

## Guidelines

- Keep snapshots free of CI variable **values** / secrets
- Prefer invented names in fixtures (`northwind/*`)
- English UI and docs; short docs pages with a live example per command

## Optional e2e (self-managed GitLab)

Heavy; **not** in PR CI. See [`test/e2e/README.md`](test/e2e/README.md): Docker Compose GitLab CE → `seed.py` → `verify.py`.

## License

Contributions are licensed under [Apache-2.0](LICENSE).
