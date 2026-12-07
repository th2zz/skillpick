# Contributing to `skillpick`

## Design Principles

1. **Zero external runtime dependencies**: Keep `go.mod` free of third-party dependencies so `skillpick` builds into one fast static binary.
2. **Orthogonal packages**: Keep parsing (`skill`), discovery (`store`), stack detection (`context`), retrieval (`index`), orchestration (`router`), transport (`mcp`, `hook`), and evaluation (`eval`) cleanly separated.
3. **No query-specific hacks**: Retrieval improvements must be grounded in general tokenization, BM25F, trigram, context-gating, or abstention logic validated by both synthetic and real-world ablations.

## Local Development

```bash
gofmt -l .
go vet ./...
go test -race ./...
prek run --all-files
```
