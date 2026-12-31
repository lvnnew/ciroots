# ciroots

Map shared CI templates across GitLab projects — who uses what, and what breaks if you change it.

**Site:** [lvnnew.github.io/ciroots](https://lvnnew.github.io/ciroots/)

[![CI](https://img.shields.io/github/actions/workflow/status/lvnnew/ciroots/ci.yml?branch=main)](https://github.com/lvnnew/ciroots/actions)
[![Release](https://img.shields.io/github/v/release/lvnnew/ciroots)](https://github.com/lvnnew/ciroots/releases)
[![Site](https://img.shields.io/badge/site-lvnnew.github.io-b8f524)](https://lvnnew.github.io/ciroots/)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go)](https://go.dev/)
[![Go Report Card](https://goreportcard.com/badge/github.com/lvnnew/ciroots)](https://goreportcard.com/report/github.com/lvnnew/ciroots)

![Demo](assets/demo.gif)

## Install

```bash
# Binary (Linux amd64) — VERSION resolves the latest GitHub release
VERSION=$(curl -sL -o /dev/null -w '%{url_effective}' https://github.com/lvnnew/ciroots/releases/latest | sed 's#.*/v##')
curl -fsSL "https://github.com/lvnnew/ciroots/releases/download/v${VERSION}/ciroots_${VERSION}_linux_amd64.tar.gz" | tar xz ciroots
sudo install ciroots /usr/local/bin/

# Docker
docker run --rm ghcr.io/lvnnew/ciroots:latest demo
docker run --rm ghcr.io/lvnnew/ciroots:0.1.1 version

# Go
go install github.com/lvnnew/ciroots/cmd/ciroots@latest
```

Also `linux_arm64`, `darwin_*`, Windows `.zip` on the [releases page](https://github.com/lvnnew/ciroots/releases). The container image is CLI-only (no shell), so GitLab `script:` jobs should download the binary into a shell image — see `ciroots impact --example-job`.

## Quickstart

```bash
export CIROOTS_TOKEN=glpat-…          # read_api (api only for impact --comment-mr)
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
| `impact` | Consumer projects affected by template ref/file changes; `--comment-mr` posts to the MR |
| `audit` | Unpinned, broken, unused, version-spread; `--fail-on` for CI |
| `report` | Summary; `-o report.html` self-contained dashboard |
| `demo` | Showcase on embedded dataset; `--report report.html` |
| `version` | Version / commit / date |

Persistent flags: `--snapshot/-s`, `--format auto\|compact\|table\|json\|csv\|markdown\|mermaid\|dot`, `--fail-on`, `--no-color` / `NO_COLOR`, `--wide`, `--verbose/-v`.

## Docs

- [Site](https://lvnnew.github.io/ciroots/) · [Scan](docs/scan.md) · [Who / what / graph](docs/query.md) · [Impact](docs/impact.md) · [Audit](docs/audit.md)
- [Report](docs/report.md) · [Roadmap](docs/roadmap.md) · [FAQ](docs/faq.md) · [Changelog](CHANGELOG.md)

## License

Apache-2.0. **Not affiliated with GitLab.**
