package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAdmissionAndSettlement(t *testing.T) {
	cases := []struct {
		name     string
		config   config
		admitted int
		spent    int64
	}{
		{"ten slots", config{1000, 100, 30, 50, 3}, 10, 300},
		{"partial remainder", config{999, 100, 70, 50, 1}, 9, 630},
		{"empty budget", config{0, 100, 30, 10, 1}, 0, 0},
		{"all admitted", config{1000, 50, 50, 4, 1}, 4, 200},
		{"zero usage", config{55, 10, 0, 10, 1}, 5, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := burst(tc.config)
			if err != nil {
				t.Fatal(err)
			}
			if r.admitted != tc.admitted || r.rejected != tc.config.clients-tc.admitted || r.final.Spent != tc.spent || r.final.Reserved != 0 || r.peak.Reserved != int64(tc.admitted)*tc.config.hold {
				t.Fatalf("unexpected result: %+v", r)
			}
		})
	}
}

func TestThreeIndependentRounds(t *testing.T) {
	var out bytes.Buffer
	if err := run(&out, config{1000, 100, 30, 50, 3}); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(rows) != 4 {
		t.Fatalf("unexpected output: %s", out.String())
	}
	for _, line := range rows[1:] {
		fields := strings.Fields(line)
		if len(fields) != 7 || strings.Join(fields[1:], " ") != "50 10 40 1000 300 700" {
			t.Fatalf("unexpected row: %s", line)
		}
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, c := range []config{
		{-1, 1, 1, 1, 1}, {10, 0, 0, 1, 1}, {10, 1, -1, 1, 1},
		{10, 1, 2, 1, 1}, {10, 1, 1, 0, 1}, {10, 1, 1, 1, 0},
		{10, 1, 1, 100001, 1}, {10, 1, 1, 1, 10001},
	} {
		if _, err := burst(c); err == nil {
			t.Fatalf("invalid configuration accepted: %+v", c)
		}
	}
}
