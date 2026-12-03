package handler

import "testing"

func TestCountableIP(t *testing.T) {
	tests := map[string]string{
		"203.0.113.7":    "203.0.113.7",
		" 198.51.100.4 ": "198.51.100.4",
		"2001:db8::1":    "2001:db8::1",
		"127.0.0.1":      "",
		"0.0.0.0":        "",
		"::1":            "",
		"10.1.2.3":       "",
		"172.16.0.9":     "",
		"192.168.1.5":    "",
		"":               "",
		"not-an-ip":      "",
	}

	for input, want := range tests {
		if got := countableIP(input); got != want {
			t.Errorf("countableIP(%q) = %q, want %q", input, got, want)
		}
	}
}
