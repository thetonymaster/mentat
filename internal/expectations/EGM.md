# expectations

## Overview

Loads named span-shape patterns from YAML files into validated `comparator.ShapeExpectation` clauses. The dependency is one-way: this package imports [comparator](../comparator/EGM.md), and the comparator never reads files.

## Interface

- `Load(dir string) (Patterns, error)` reads the `*.yaml` and `*.yml` files directly under `dir`.
- `Patterns`: `map[string][]comparator.ShapeExpectation`.
- `(Patterns).Get(name) ([]comparator.ShapeExpectation, bool)`

File format: one YAML document per file with `name`, optional `description`, and `clauses`. Each clause has exactly one of these keys with a non-empty value:

| Key | Modifiers |
| --- | --- |
| `exists` | optional `count` |
| `absent` | none |
| `child`, `descendant` | required `of` (the parent selector) |
| `fanout` | nested `parent`, `child`, `count`, all required |

Counts are `>=N` or `==N` with N >= 0. Selectors use `comparator.ParseSelector` syntax.

## Invariants

- A blank or nonexistent `dir` returns an empty, non-nil `Patterns` and no error. A reference to a pattern that was not loaded is caught later, in the step layer.
- Every other problem is an error naming the file: unknown YAML keys, a second document, a missing name, no clauses, a misplaced modifier, a bad selector or count, or a duplicate pattern name.
- A clause key or modifier with an empty or null value counts as absent, so an extra one loads without an error. `fanout` is the exception: only null counts as absent, and an extra `fanout: {}` or `fanout: ""` is an error.
- Subdirectories are not searched. Files load in sorted order, so duplicate-name errors are deterministic.
- `fanout` clauses cover direct children only.

## Side Effects

- Reads the directory and its YAML files. Writes nothing.

## Verification

- Run: `go test ./internal/expectations/...`
