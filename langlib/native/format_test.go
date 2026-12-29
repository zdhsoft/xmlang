package native

import "testing"

func TestFormatValue(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, "nil"},
		{"hello", "hello"},
		{true, "true"},
		{false, "false"},
		{42, "42"},
		{int64(-7), "-7"},
		{3.5, "3.5"},
		{Char('A'), "A"},
		{Char('中'), "中"},
	}
	for _, tc := range cases {
		if got := FormatValue(tc.in); got != tc.want {
			t.Fatalf("FormatValue(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestJoinValuesConcatenatesWithoutSpaces(t *testing.T) {
	got := JoinValues("sum=", 1+2, "!")
	if got != "sum=3!" {
		t.Fatalf("JoinValues = %q, want %q", got, "sum=3!")
	}
	if JoinValues() != "" {
		t.Fatalf("empty JoinValues should be empty")
	}
}

type named struct{}

func (named) String() string { return "Point(1,2)" }

func TestFormatStringer(t *testing.T) {
	if got := FormatValue(named{}); got != "Point(1,2)" {
		t.Fatalf("Stringer format = %q", got)
	}
}
