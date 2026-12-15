Quota Limiter Lab
=================

An API can check your token budget before a request starts, but it may only know the cost once the request finishes. This Go demo reserves the maximum cost up front, then charges for actual usage and returns the rest.

Run a burst
-----------

All you need is Go 1.22 or newer. The demo uses the standard library and runs entirely in memory.

```sh
git clone https://github.com/kaing615/quota-limiter-lab.git
cd quota-limiter-lab
go run ./cmd/burst
```

```text
round  clients  admitted  rejected  peak held  spent  available
1      50       10        40        1000       300    700
2      50       10        40        1000       300    700
3      50       10        40        1000       300    700
```

Why reject 40 requests if 700 tokens are still available?
----------------------------------------------------------

The last column shows the balance **after** the requests finish. When the limiter rejects those 40 requests, all 1,000 tokens are still on hold.

Each round starts with 1,000 tokens. The [CLI](cmd/burst/main.go) releases 50 goroutines at once, each asking to reserve 100 tokens. Ten reservations fill the budget. Each of those ten requests ends up using just 30 tokens, so together they spend 300 and release 700.

| Point in the round | Spent | Reserved | Available |
| --- | ---: | ---: | ---: |
| Before the burst | 0 | 0 | 1,000 |
| After all 50 attempts, before settlement | 0 | 1,000 | 0 |
| After the ten requests finish | 300 | 0 | 700 |

The CLI waits for all 50 reservation attempts before it settles any request. Otherwise, two requests could finish early and free 140 tokens, enough for an eleventh to start. The scheduler decides which ten get through, but the count stays the same.

Reproduce the 10-of-50 quota check
----------------------------------

For a budget of 5,370 tokens with 537 reserved per request, run this command from the repository root.

```sh
go run ./cmd/burst -clients 50 -budget 5370 -hold 537 -used 150 -rounds 3
```

```text
round  clients  admitted  rejected  peak held  spent  available
1      50       10        40        5370       1500   3870
2      50       10        40        5370       1500   3870
3      50       10        40        5370       1500   3870
```

Each of the ten accepted requests spends 150 tokens and releases 387. This standalone Go program checks the reservation counts and final balance in memory. It runs without an HTTP gateway, so it cannot reproduce HTTP 429 responses, provider integrations, or end-to-end latency measurements.

Try a budget that leaves a remainder
------------------------------------

```sh
go run ./cmd/burst -clients 16 -budget 975 -hold 100 -used 25 -rounds 1
```

Nine reservations leave 75 tokens, too few for another hold of 100. The other seven requests fail. At 25 tokens each, the nine accepted requests spend 225 in total and leave 750 available.

| Flag | Default | Meaning |
| --- | ---: | --- |
| `-clients` | 50 | Goroutines competing for the same budget |
| `-budget` | 1,000 | Tokens available at the start of each round |
| `-hold` | 100 | Tokens each request must reserve before it starts |
| `-used` | 30 | Tokens charged per accepted request, from zero to the amount held |
| `-rounds` | 3 | Number of runs, each with a fresh budget |

How the budget works
--------------------

[Budget](budget.go) uses one mutex to check the balance and record a reservation in the same critical section. It releases the lock before the caller does any work. At every step, `spent + reserved + available = limit`.

| Call | What happens |
| --- | --- |
| `Reserve(n)` | Holds `n` tokens. Returns `ErrInvalidAmount` for zero or negative amounts and `ErrExhausted` if the balance is too low. |
| `Settle(used)` | Charges the actual cost and releases the difference. If `used` is negative or exceeds the hold, the call returns `ErrInvalidAmount` and leaves the reservation open. |
| `Cancel()` | Releases the entire hold without charging the caller. |
| `Snapshot()` | Reads all three balances and the limit under the same lock. |

A copy of a reservation still points to the same state. If one goroutine calls `Settle` while another calls `Cancel` on a copy, only one can succeed. The other gets `ErrClosed`.

This is a token budget for one process. It doesn't refill on a timer, and a restart clears the state. If a caller forgets to settle or cancel, the tokens stay on hold. A service running on several servers would need shared storage with atomic updates and a way to recover abandoned reservations.

Tests and benchmarks
--------------------

From the repository root, run the checks and benchmarks together on Linux, macOS, or WSL. You'll need Bash, a C compiler, and support for Go's race detector.

```sh
bash scripts/bench.sh
```

To run one check at a time, use these commands in Bash or PowerShell.

```sh
go vet ./...
go test ./...
go test -race -count=1 ./...
go test -run '^$' -bench . -benchmem -count=3 -cpu=1,4 .
```

The [budget tests](budget_test.go) include a race between 64 copies of one reservation, a check at the `int64` limit, and a balance check under contention. The [CLI tests](cmd/burst/main_test.go) cover empty budgets, partial remainders, and independent rounds. The CLI also exits with an error if the counts or balances differ from what the inputs predict.

`BenchmarkReserveSettle` times a successful reservation and settlement. `BenchmarkRejectWhenFull` times a failed attempt while another request holds the entire budget. Go runs each benchmark with one and four logical processors and reports time and allocations per operation. These timings cover the in-memory operations only. They exclude HTTP, database calls, and model inference.
