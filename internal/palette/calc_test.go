package palette

import "testing"

func TestEvalMath(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"128 * 45", "5760", true},
		{"(3 + 5)^2 / 4", "16", true},
		{"sqrt(144) + 50%", "12.5", true},
		{"0xff + 1", "256", true},
		{"0b1010 + 5", "15", true},
		{"=42", "42", true},
		{"42", "", false},        // plain number shouldn't hijack app search
		{"1 / 0", "", false},     // divide by zero safely rejected
		{"notepad", "", false},   // app name rejected
		{"10 % 3", "1", true},    // modulo still works
	}
	for _, tc := range cases {
		got, ok := EvalMath(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("EvalMath(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
