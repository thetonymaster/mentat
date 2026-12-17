# examples

## Overview

Example extensions built against Mentat's public API. The directory contains one
example, which is a separate Go module, so the root `go test ./...` does not cover it.
`make example`, part of `make ci`, does. That target also fails if any Go file under
`examples/` contains `mentat/internal`.

## Subdirectories & Boundaries

- kafkaecho: [EGM.md](./kafkaecho/EGM.md) - a custom driver and trace store that share
  an in-memory bus and run a feature without network access.

`make example` names `examples/kafkaecho` explicitly for formatting, build and tests. A
new example gets only the import check until it is added to that target.
