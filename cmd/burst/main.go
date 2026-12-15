package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sync"
	"text/tabwriter"

	quota "github.com/kaing615/quota-limiter-lab"
)

type config struct {
	budget  int64
	hold    int64
	used    int64
	clients int
	rounds  int
}

func (c config) validate() error {
	switch {
	case c.budget < 0:
		return errors.New("budget must be nonnegative")
	case c.hold <= 0:
		return errors.New("hold must be positive")
	case c.used < 0 || c.used > c.hold:
		return errors.New("used must be between zero and hold")
	case c.clients < 1 || c.clients > 100000:
		return errors.New("clients must be between 1 and 100000")
	case c.rounds < 1 || c.rounds > 10000:
		return errors.New("rounds must be between 1 and 10000")
	}
	return nil
}

type decision struct {
	ticket quota.Reservation
	err    error
}

type result struct {
	admitted int
	rejected int
	peak     quota.Snapshot
	final    quota.Snapshot
}

func burst(c config) (result, error) {
	if err := c.validate(); err != nil {
		return result{}, err
	}
	budget, err := quota.New(c.budget)
	if err != nil {
		return result{}, err
	}

	start := make(chan struct{})
	decisions := make(chan decision, c.clients)
	var ready sync.WaitGroup
	ready.Add(c.clients)
	for range c.clients {
		go func() {
			ready.Done()
			<-start
			ticket, err := budget.Reserve(c.hold)
			decisions <- decision{ticket: ticket, err: err}
		}()
	}
	ready.Wait()
	close(start)

	holds := make([]quota.Reservation, 0, c.clients)
	var r result
	for range c.clients {
		d := <-decisions
		switch {
		case d.err == nil:
			holds = append(holds, d.ticket)
		case errors.Is(d.err, quota.ErrExhausted):
			r.rejected++
		default:
			return result{}, d.err
		}
	}
	r.admitted = len(holds)
	r.peak = budget.Snapshot()
	expected := min(int64(c.clients), c.budget/c.hold)
	if int64(r.admitted) != expected || r.rejected != c.clients-r.admitted ||
		r.peak.Reserved != expected*c.hold || r.peak.Available != c.budget-expected*c.hold || r.peak.Spent != 0 {
		return result{}, fmt.Errorf("admission check failed: %+v", r)
	}

	for _, ticket := range holds {
		if err := ticket.Settle(c.used); err != nil {
			return result{}, err
		}
	}
	r.final = budget.Snapshot()
	if r.final.Reserved != 0 || r.final.Spent != expected*c.used || r.final.Available != c.budget-expected*c.used {
		return result{}, fmt.Errorf("settlement check failed: %+v", r)
	}
	return r, nil
}

func run(out io.Writer, c config) error {
	if err := c.validate(); err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "round\tclients\tadmitted\trejected\tpeak held\tspent\tavailable")
	for i := 1; i <= c.rounds; i++ {
		r, err := burst(c)
		if err != nil {
			return err
		}
		fmt.Fprintf(table, "%d\t%d\t%d\t%d\t%d\t%d\t%d\n", i, c.clients, r.admitted, r.rejected, r.peak.Reserved, r.final.Spent, r.final.Available)
	}
	return table.Flush()
}

func main() {
	var c config
	flag.Int64Var(&c.budget, "budget", 1000, "tokens available at the start of each round")
	flag.Int64Var(&c.hold, "hold", 100, "tokens reserved per request")
	flag.Int64Var(&c.used, "used", 30, "tokens consumed per accepted request")
	flag.IntVar(&c.clients, "clients", 50, "simultaneous requests per round")
	flag.IntVar(&c.rounds, "rounds", 3, "number of independent rounds")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(os.Stdout, c); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
