# testio

## Overview

Test support for capturing what code writes to the process's real stdout and stderr. It imports `testing` and is meant for `_test.go` files only; the engine, driver and correlate tests use it to prove those seams are silent by default.

## Interface

- `CaptureStdio(t *testing.T, fn func()) string` runs `fn` and returns everything written to `os.Stdout` and `os.Stderr`, combined.

## Invariants

- The original streams are restored even if `fn` panics or calls `t.Fatalf`.
- A failure to close or drain the pipe fails the test. Truncated output is never returned as a clean capture.
- Do not use it alongside parallel tests that write to or capture the same streams: it swaps process-wide variables without a lock.
- Only writes that go through `os.Stdout` or `os.Stderr` during `fn` are captured. Code that saved the old `*os.File` earlier bypasses it.

## Side Effects

- Replaces the global `os.Stdout` and `os.Stderr` while `fn` runs.
- Opens an OS pipe and starts one reader goroutine, which ends when the pipe closes.

## Verification

- Run: `go test ./internal/testio/...`
