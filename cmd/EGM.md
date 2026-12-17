# cmd

## Overview

The repository's two command-line programs. Commands that need a config read
`mentat.yaml` from the working directory by default. Both programs are exempt from the
repository's per-package coverage floor. A passing coverage gate shows that their tests
pass, not how much of them is covered.

## Subdirectories & Boundaries

- mentat: [EGM.md](./mentat/EGM.md) - runs feature suites, prints the step reference
  and statically checks feature files. `run` goes through the public `mentat.Run`.
- mentatctl: [EGM.md](./mentatctl/EGM.md) - drives a single target, and inspects,
  replays and compares stored runs. It builds the store, correlator and engine itself
  through `internal/engine`, not through `mentat.Run`.

The two programs parse arguments and assign exit codes differently; check the child
contract before scripting either one.
