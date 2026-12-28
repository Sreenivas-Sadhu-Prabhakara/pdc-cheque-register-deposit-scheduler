package pdc

import "testing"

func TestParseAmountAcceptsBothGroupingsAndDecimals(t *testing.T) {
	cases := map[string]Minor{
		"100000":       10000000,
		"1,00,000":     10000000,
		"100,000":      10000000,
		"12,34,567.5":  123456750,
		"1,234,567.05": 123456705,
		"₹ 2,500":      250000,
		"0.75":         75,
		"1,000":        100000,
	}
	for in, want := range cases {
		got, err := ParseAmount(in, false)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: stripping commas turned 1,00,00 into 10,000 and 80,50 into 8,050.
func TestParseAmountRefusesWhatItWouldHaveToGuess(t *testing.T) {
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1.234,50", "12,3456", ",100", "100,", "1,0000", "1.005", "12.", "abc", "", "-500", "1e5", "1 000"} {
		if got, err := ParseAmount(in, false); err == nil {
			t.Errorf("ParseAmount(%q) = %d, want a refusal", in, got)
		}
	}
	if got, err := ParseAmount("-12,500", true); err != nil || got != -1250000 {
		t.Errorf("a signed balance -12,500 read as %d, %v", got, err)
	}
}

func TestFormatGroupsByCurrency(t *testing.T) {
	if got := Format(1234567800, INR); got != "₹1,23,45,678.00" {
		t.Errorf("INR: %s", got)
	}
	if got := Format(1234567805, PHP); got != "₱12,345,678.05" {
		t.Errorf("PHP: %s", got)
	}
	if got := Format(-5, INR); got != "-₹0.05" {
		t.Errorf("negative: %s", got)
	}
	if got := Plain(-123405); got != "-1234.05" {
		t.Errorf("plain: %s", got)
	}
}
