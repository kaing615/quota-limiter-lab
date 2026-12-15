package quota

import (
	"errors"
	"sync"
)

var (
	ErrInvalidAmount = errors.New("amount is outside the allowed range")
	ErrExhausted     = errors.New("not enough tokens available")
	ErrClosed        = errors.New("reservation is already closed")
)

type Budget struct {
	mu       sync.Mutex
	limit    int64
	spent    int64
	reserved int64
}

type Snapshot struct {
	Limit     int64
	Spent     int64
	Reserved  int64
	Available int64
}

type Reservation struct {
	state *reservationState
}

type reservationState struct {
	budget *Budget
	amount int64
	closed bool
}

func New(limit int64) (*Budget, error) {
	if limit < 0 {
		return nil, ErrInvalidAmount
	}
	return &Budget{limit: limit}, nil
}

func (b *Budget) available() int64 {
	return b.limit - b.spent - b.reserved
}

func (b *Budget) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Snapshot{
		Limit:     b.limit,
		Spent:     b.spent,
		Reserved:  b.reserved,
		Available: b.available(),
	}
}

func (b *Budget) Reserve(amount int64) (Reservation, error) {
	if amount <= 0 {
		return Reservation{}, ErrInvalidAmount
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if amount > b.available() {
		return Reservation{}, ErrExhausted
	}
	b.reserved += amount
	return Reservation{state: &reservationState{budget: b, amount: amount}}, nil
}

func (r Reservation) Settle(used int64) error {
	s := r.state
	if s == nil {
		return ErrClosed
	}
	b := s.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if used < 0 || used > s.amount {
		return ErrInvalidAmount
	}
	b.reserved -= s.amount
	b.spent += used
	s.closed = true
	return nil
}

func (r Reservation) Cancel() error {
	return r.Settle(0)
}
