package quota_test

import (
	"math"
	"sync"
	"sync/atomic"
	"testing"

	quota "github.com/kaing615/quota-limiter-lab"
)

func budget(t testing.TB, limit int64) *quota.Budget {
	t.Helper()
	b, err := quota.New(limit)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustReserve(t testing.TB, b *quota.Budget, n int64) quota.Reservation {
	t.Helper()
	ticket, err := b.Reserve(n)
	if err != nil {
		t.Fatal(err)
	}
	return ticket
}

func check(t *testing.T, b *quota.Budget, spent, held, free int64) {
	t.Helper()
	s := b.Snapshot()
	if s.Spent != spent || s.Reserved != held || s.Available != free || s.Limit != spent+held+free {
		t.Fatalf("want spent=%d held=%d available=%d, got %+v", spent, held, free, s)
	}
}

func TestSettleReturnsUnusedTokens(t *testing.T) {
	b := budget(t, 100)
	a := mustReserve(t, b, 70)
	other := mustReserve(t, b, 30)
	if _, err := b.Reserve(1); err != quota.ErrExhausted {
		t.Fatalf("expected exhausted, got %v", err)
	}
	check(t, b, 0, 100, 0)
	if err := a.Settle(20); err != nil {
		t.Fatal(err)
	}
	check(t, b, 20, 30, 50)
	reused := mustReserve(t, b, 50)
	if err := other.Cancel(); err != nil {
		t.Fatal(err)
	}
	if err := reused.Settle(50); err != nil {
		t.Fatal(err)
	}
	check(t, b, 70, 0, 30)
}

func TestInvalidOperationsDoNotChangeTheBudget(t *testing.T) {
	if _, err := quota.New(-1); err != quota.ErrInvalidAmount {
		t.Fatal("negative budget accepted")
	}
	b := budget(t, 10)
	for _, n := range []int64{-1, 0} {
		if _, err := b.Reserve(n); err != quota.ErrInvalidAmount {
			t.Fatalf("Reserve(%d) returned %v", n, err)
		}
	}
	check(t, b, 0, 0, 10)
	r := mustReserve(t, b, 8)
	for _, n := range []int64{-1, 9} {
		if err := r.Settle(n); err != quota.ErrInvalidAmount {
			t.Fatalf("Settle(%d) returned %v", n, err)
		}
		check(t, b, 0, 8, 2)
	}
	if err := r.Settle(7); err != nil {
		t.Fatal(err)
	}
	check(t, b, 7, 0, 3)
	var empty quota.Reservation
	if empty.Cancel() != quota.ErrClosed || empty.Settle(1) != quota.ErrClosed {
		t.Fatal("zero-value reservation should be closed")
	}
}

func TestFullRangeDoesNotOverflow(t *testing.T) {
	b := budget(t, math.MaxInt64)
	a := mustReserve(t, b, math.MaxInt64-1)
	if _, err := b.Reserve(math.MaxInt64); err != quota.ErrExhausted {
		t.Fatalf("overflow bypassed the limit: %v", err)
	}
	if err := a.Settle(math.MaxInt64 - 1); err != nil {
		t.Fatal(err)
	}
	c := mustReserve(t, b, 1)
	if err := c.Settle(1); err != nil {
		t.Fatal(err)
	}
	check(t, b, math.MaxInt64, 0, 0)
}

func TestOnlyOneFinalizerWinsEvenWithCopiedHandles(t *testing.T) {
	b := budget(t, 100)
	ticket := mustReserve(t, b, 100)
	var wg sync.WaitGroup
	var winners atomic.Int32
	start := make(chan struct{})
	for i := range 64 {
		wg.Add(1)
		go func(copy quota.Reservation, cancel bool) {
			defer wg.Done()
			<-start
			var err error
			if cancel {
				err = copy.Cancel()
			} else {
				err = copy.Settle(42)
			}
			switch err {
			case nil:
				winners.Add(1)
			case quota.ErrClosed:
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(ticket, i%2 == 0)
	}
	close(start)
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("got %d successful finalizers", winners.Load())
	}
	s := b.Snapshot()
	if s.Spent != 0 && s.Spent != 42 {
		t.Fatalf("unexpected spend: %+v", s)
	}
	check(t, b, s.Spent, 0, 100-s.Spent)
	if ticket.Cancel() != quota.ErrClosed || ticket.Settle(42) != quota.ErrClosed {
		t.Fatal("finalized reservation was reopened")
	}
}

func TestConcurrentAccountingConservesTokens(t *testing.T) {
	b := budget(t, 1000)
	var spent atomic.Int64
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 250 {
				r, err := b.Reserve(7)
				if err == nil {
					n := int64((i + j) % 8)
					if e := r.Settle(n); e != nil {
						t.Errorf("settle: %v", e)
						return
					}
					spent.Add(n)
				} else if err != quota.ErrExhausted {
					t.Errorf("reserve: %v", err)
					return
				}
				s := b.Snapshot()
				if s.Available < 0 || s.Reserved < 0 || s.Spent < 0 || s.Available+s.Spent+s.Reserved != s.Limit {
					t.Errorf("inconsistent snapshot: %+v", s)
					return
				}
			}
		}()
	}
	wg.Wait()
	check(t, b, spent.Load(), 0, 1000-spent.Load())
}

func BenchmarkReserveSettle(b *testing.B) {
	ledger := budget(b, math.MaxInt64)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			ticket, err := ledger.Reserve(100)
			if err != nil {
				b.Error(err)
				return
			}
			if err := ticket.Settle(30); err != nil {
				b.Error(err)
				return
			}
		}
	})
	b.StopTimer()
	if s := ledger.Snapshot(); s.Reserved != 0 || s.Spent != int64(b.N)*30 {
		b.Fatalf("accounting mismatch: %+v", s)
	}
}

func BenchmarkRejectWhenFull(b *testing.B) {
	ledger := budget(b, 100)
	ticket := mustReserve(b, ledger, 100)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := ledger.Reserve(1); err != quota.ErrExhausted {
				b.Errorf("expected rejection, got %v", err)
				return
			}
		}
	})
	b.StopTimer()
	if err := ticket.Cancel(); err != nil {
		b.Fatal(err)
	}
}
