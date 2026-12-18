package security

import "testing"

func TestValidE164PhoneAndMaskPhone(t *testing.T) {
	valid := map[string]string{
		"+573001234567": "+57 3** *** **67",
		"+14155552671":  "+1 4** *** **71",
		"+34612345678":  "+34 6** *** *78",
		"+593991234567": "+593 9** *** *67",
	}
	for raw, wantMasked := range valid {
		if !ValidE164Phone(raw) {
			t.Errorf("ValidE164Phone(%q) = false, want true", raw)
		}
		if got := MaskPhone(raw); got != wantMasked {
			t.Errorf("MaskPhone(%q) = %q, want %q", raw, got, wantMasked)
		}
	}

	invalid := []string{
		"",
		"3001234567",
		"573001234567",
		"+0573001234567",
		"+57 300 123 4567",
		"+57-300-123-4567",
		"+1234567",
		"+1234567890123456",
		"tel:+573001234567",
	}
	for _, bad := range invalid {
		if ValidE164Phone(bad) {
			t.Errorf("ValidE164Phone(%q) = true, want false", bad)
		}
		if got := MaskPhone(bad); got != "***" {
			t.Errorf("MaskPhone(%q) = %q, want ***", bad, got)
		}
	}
}
