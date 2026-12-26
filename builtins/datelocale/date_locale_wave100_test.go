package datelocale

import "testing"

func BenchmarkDateLocaleInvalidOptions(b *testing.B) {
	bad := "invalid"
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parseWidth(&bad, "weekday"); err == nil {
			b.Fatal("expected error")
		}
		if _, err := parseDigits(&bad, "year"); err == nil {
			b.Fatal("expected error")
		}
		if _, err := parseStyle(&bad, "dateStyle"); err == nil {
			b.Fatal("expected error")
		}
	}
}

func TestDateLocaleErrorMessagesWave100(t *testing.T) {
	bad := "bogus"
	if _, err := parseWidth(&bad, "weekday"); err == nil || err.Error() != "RangeError: weekday must be \"narrow\", \"short\", or \"long\"" {
		t.Fatalf("unexpected width err: %v", err)
	}
	if _, err := parseDigits(&bad, "year"); err == nil || err.Error() != "RangeError: year must be \"2-digit\" or \"numeric\"" {
		t.Fatalf("unexpected digits err: %v", err)
	}
	if _, err := parseStyle(&bad, "dateStyle"); err == nil || err.Error() != "RangeError: dateStyle must be \"full\", \"long\", \"medium\", or \"short\"" {
		t.Fatalf("unexpected style err: %v", err)
	}
}
