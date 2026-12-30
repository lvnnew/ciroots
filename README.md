# ciroots

Map shared CI templates across GitLab projects — who uses what, and what breaks if you change it.

[![CI](https://img.shields.io/github/actions/workflow/status/lvnnew/ciroots/ci.yml?branch=main)](https://github.com/lvnnew/ciroots/actions)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go)](https://go.dev/)

![Demo](assets/demo.png)

## Install

```bash
go install github.com/lvnnew/ciroots/cmd/ciroots@latest

# or build from source
git clone https://github.com/lvnnew/ciroots.git && cd ciroots
make build && ./bin/ciroots demo
```

## Quickstart

```bash
export CIROOTS_TOKEN=glpat-…          # read_api
export CIROOTS_URL=https://gitlab.com # or your self-managed URL

ciroots scan --group mygroup -o snapshot.json
ciroots who-uses ci-templates:templates/go.yml -s snapshot.json
ciroots impact --project mygroup/ci-templates --base v1.2.0 --head HEAD -s snapshot.json
ciroots report -s snapshot.json -o report.html
```

Try without GitLab: `ciroots demo` (embedded ~40-project dataset).

## Commands

| Command | Description |
|---------|-------------|
| `scan` | Fetch CI configs via API (or `--local` checkouts) → JSON snapshot |
| `who-uses TARGET` | Consumers of a template / `project:file[.job]` |
| `what-uses PROJECT` | Templates a project includes |
| `graph` | Mermaid (default) or DOT include graph |
| `impact` | Consumers affected by template ref/file changes (MR markdown) |
| `audit` | Unpinned, broken, unused, version-spread; `--fail-on` for CI |
| `report` | Summary; `-o report.html` self-contained dashboard |
| `demo` | Showcase on embedded dataset; `--report report.html` |
| `version` | Version / commit / date |

Persistent flags: `--snapshot/-s`, `--format auto\|compact\|table\|json\|csv\|markdown\|mermaid\|dot`, `--fail-on`, `--no-color` / `NO_COLOR`, `--wide`, `--verbose/-v`.

## Docs

- [Scan](docs/scan.md) · [Who / what / graph](docs/query.md) · [Impact](docs/impact.md) · [Audit](docs/audit.md)
- [Report](docs/report.md) · [Roadmap](docs/roadmap.md) · [FAQ](docs/faq.md) · [Changelog](CHANGELOG.md)

## License

Apache-2.0. **Not affiliated with GitLab.**
