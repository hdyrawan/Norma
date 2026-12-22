# Portkey local patch over norma v0.4.4

This directory is the upstream `github.com/Autumn-27/norma` v0.4.4 module plus a
single concurrency fix required by Portkey's harness integration.

## Change

`harness/query.go` now guards `loop.toolCtx` with `sync.RWMutex` and exposes
`getToolCtx`/`setToolCtx`; `harness/tools.go` and `harness/streaming.go` read it
through `getToolCtx`. Previously `loop.toolCtx` was written when the run entered
settlement after a `MaxDuration` timeout while tool goroutines could still read
it, which is a Go data race under `-race`.

Files changed relative to upstream v0.4.4:

- `harness/query.go`
- `harness/tools.go`
- `harness/streaming.go`

The upstream `LICENSE` is preserved verbatim. Submit the same fix upstream if it
is not already present in a newer norma release.
