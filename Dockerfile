# Used by GoReleaser — the ciroots binary is injected into the build context.
FROM gcr.io/distroless/static-debian12:nonroot
COPY ciroots /ciroots
USER nonroot:nonroot
ENTRYPOINT ["/ciroots"]
CMD ["--help"]
