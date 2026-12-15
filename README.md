Quota Limiter Lab
=================

A small Go implementation of a token budget for concurrent requests. It uses only the standard library. The default experiment starts 50 goroutines with enough tokens for 10 simultaneous reservations.

**What happens when 50 requests arrive together?** Ten reserve tokens, 40 are rejected, and no request spends tokens another request has already reserved. Each accepted request consumes 30 tokens and returns the unused 70.

Run the experiment
------------------

Install Go 1.22 or newer. No database, API key, or external service is required.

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

The CLI starts each round with a fresh budget. A start barrier releases the workers together. The coordinator waits for **every admission decision** before settling any reservation. This prevents early completions from freeing tokens while other workers are still trying to reserve them. Worker order can vary. The totals must stay the same.

| Phase | Spent | Reserved | Available |
| --- | ---: | ---: | ---: |
| Start | 0 | 0 | 1,000 |
| Ten holds of 100 tokens | 0 | 1,000 | 0 |
| Forty further attempts rejected | 0 | 1,000 | 0 |
| Ten settlements of 30 tokens | 300 | 0 | 700 |

Every row must satisfy `spent + reserved + available = limit`. The CLI exits with an error if the counts or balances differ from the expected values.

Try a different budget
----------------------

```sh
go run ./cmd/burst -clients 16 -budget 975 -hold 100 -used 25 -rounds 1
```

Nine reservations fit. The remaining 75 tokens cannot fund a tenth. Seven requests are rejected. After settlement the budget holds 225 spent tokens and 750 available tokens.

| Flag | Default | Meaning |
| --- | ---: | --- |
| `-clients` | 50 | Workers released at the start of each round |
| `-budget` | 1,000 | Token limit for one round |
| `-hold` | 100 | Maximum cost reserved before work begins |
| `-used` | 30 | Actual cost per accepted request, from zero through the hold amount |
| `-rounds` | 3 | Independent repetitions |

Reservation lifecycle
---------------------

[The budget](budget.go) protects admission and settlement with one mutex. Callers release the lock before performing any external work. A reservation handle refers to shared state, so copying the handle cannot create a second charge.

| Operation | Effect |
| --- | --- |
| `Reserve(n)` | Atomically checks the available balance and holds `n` tokens. Returns `ErrExhausted` if the hold cannot fit. |
| `Settle(used)` | Charges actual usage and releases the unused portion. Invalid usage leaves the hold open for correction. |
| `Cancel()` | Returns the full hold without charging any tokens. |
| `Snapshot()` | Reads all balances under the same lock. |

Only one settlement or cancellation can succeed for a reservation. Later calls return `ErrClosed`. The balance check subtracts existing obligations from the limit before comparison, avoiding overflow at the upper bound of `int64`.

Tests and benchmarks
--------------------

Run the full check from the repository root on Linux, macOS, or WSL with Bash, a C compiler, and Go's race detector available.

```sh
bash scripts/bench.sh
```

To run individual checks, including from PowerShell, use the Go commands directly.

```sh
go vet ./...
go test ./...
go test -race -count=1 ./...
go test -run '^$' -bench . -benchmem -count=3 -cpu=1,4 .
```

[Budget tests](budget_test.go) cover partial refunds, cancellation, competing finalizers, invalid amounts, integer limits, and accounting under contention. [Burst tests](cmd/burst/main_test.go) verify independent rounds, an empty budget, leftover tokens, and full admission.

The two parallel benchmarks measure a reserve-and-settle cycle and an unsuccessful reservation against a full budget. Go reports wall time per operation, bytes per operation, and allocations per operation. The `-cpu` option repeats each benchmark with one and four logical processors. These measurements cover the in-memory budget only. HTTP, storage, and upstream inference are outside the timed path.

Scope
-----

This is a single-process experiment. It enforces a finite token balance without a time window. Every accepted request must eventually settle or cancel its reservation. State disappears on restart. A multi-instance service would also need shared atomic storage, durable request identifiers, and a recovery policy for abandoned reservations.
