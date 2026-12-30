# report

```bash
ciroots report -s snapshot.json
ciroots report -s snapshot.json -o report.html
ciroots demo --report report.html
```

`-o report.html` writes a **single self-contained** file: overview cards, interactive SVG include graph, searchable template/project tables, audit findings, light/dark theme. No CDN required at view time.

Search filters the lists and graph edges; lists show at most 500 rows and the graph 160 edges. Focusing a graph node highlights its direct edges and neighbors.
