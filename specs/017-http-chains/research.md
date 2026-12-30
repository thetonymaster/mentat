# 017 HTTP chains: research and verification log

Each mutation proof is logged as `VERIFY: Ran <test> — Result: FAIL|PASS`, under a
heading for its ticket.

## Ticket #66: engine slot refactor

- VERIFY: Ran `go test ./internal/engine/ -race -count=1` before the refactor — Result: PASS
- VERIFY: Ran `go test ./internal/engine/ -race -count=1` after the refactor, no test changed — Result: PASS
- No committed test covered a run-budget timeout while waiting for a slot. A throwaway
  probe ran against the old and new `engine.go` (30ms budget with the slot full, 1ns
  budget with the slot free, 20 iterations each). Both gave the same error,
  `engine: drive "sut": run timeout after 30ms (phase: drive): context deadline exceeded`,
  and held no slot afterwards. Ticket #67 adds a permanent test.
