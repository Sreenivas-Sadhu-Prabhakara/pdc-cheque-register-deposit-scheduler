package pdc

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Minor is an amount in the smallest unit of its currency: paise for the
// rupee, centavos for the peso. No binary float ever touches money here.
type Minor int64

// Currency follows from the jurisdiction of the cheque. A rupee cheque and a
// peso cheque are never added together.
type Currency string

const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// maxMinor is a typing-error guard, not a legal limit: ten thousand crore
// rupees or ten billion pesos on one cheque is a slip of the finger.
const maxMinor Minor = 10_000_000_000_000

var (
	// The two thousands groupings people actually type. Anything else with a
	// comma in it is refused rather than having its commas stripped, because
	// stripping turned 1,00,00 into 10,000 and 80,50 into 8,050 elsewhere.
	indianGroups = regexp.MustCompile(`^[1-9][0-9]?(,[0-9]{2})*,[0-9]{3}$`)
	intlGroups   = regexp.MustCompile(`^[1-9][0-9]{0,2}(,[0-9]{3})+$`)
	plainDigits  = regexp.MustCompile(`^[0-9]+$`)
)

// ParseAmount reads a typed amount into minor units. It accepts plain digits,
// Indian grouping (1,00,000) or international grouping (100,000), a point and
// at most two decimals, and an optional leading minus when signed is true. It
// refuses a decimal comma, a misplaced group, more than two decimals and
// anything else, saying what was typed.
func ParseAmount(raw string, signed bool) (Minor, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "₹"), "₱")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("enter an amount")
	}
	negative := false
	if strings.HasPrefix(s, "-") {
		if !signed {
			return 0, fmt.Errorf("%q: a cheque amount cannot be negative", raw)
		}
		negative = true
		s = strings.TrimSpace(s[1:])
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if hasPoint && (len(frac) == 0 || len(frac) > 2 || !plainDigits.MatchString(frac)) {
		return 0, fmt.Errorf("%q: write at most two decimals after a point, like 1250.50", raw)
	}
	if strings.Contains(whole, ",") {
		if !indianGroups.MatchString(whole) && !intlGroups.MatchString(whole) {
			return 0, fmt.Errorf("%q is not a number this tool will guess at: use commas only as thousands separators (1,00,000 or 100,000) and a point for decimals", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !plainDigits.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount: use digits, thousands commas and a decimal point only", raw)
	}
	if len(whole) > 15 {
		return 0, fmt.Errorf("%q is too large to be a cheque amount; check it", raw)
	}
	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	var cents int64
	if hasPoint {
		if len(frac) == 1 {
			frac += "0"
		}
		cents, _ = strconv.ParseInt(frac, 10, 64)
	}
	m := Minor(units*100 + cents)
	if m > maxMinor {
		return 0, fmt.Errorf("%q is too large to be a cheque amount; check it", raw)
	}
	if negative {
		m = -m
	}
	return m, nil
}

// Format prints an amount with its currency symbol: Indian grouping for the
// rupee (₹1,00,000.00), international grouping for the peso (₱100,000.00).
func Format(m Minor, c Currency) string {
	sign := ""
	if m < 0 {
		sign = "-"
		m = -m
	}
	whole := strconv.FormatInt(int64(m/100), 10)
	cents := fmt.Sprintf("%02d", int64(m%100))
	symbol := "₱"
	if c == INR {
		symbol = "₹"
		whole = groupIndian(whole)
	} else {
		whole = groupEvery3(whole)
	}
	return sign + symbol + whole + "." + cents
}

// Plain is the amount as a decimal string with no symbol or grouping, for CSV.
func Plain(m Minor) string {
	sign := ""
	if m < 0 {
		sign = "-"
		m = -m
	}
	return fmt.Sprintf("%s%d.%02d", sign, int64(m/100), int64(m%100))
}

func groupEvery3(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func groupIndian(s string) string {
	if len(s) <= 3 {
		return s
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	for i := len(head) - 2; i > 0; i -= 2 {
		head = head[:i] + "," + head[i:]
	}
	return head + "," + tail
}
