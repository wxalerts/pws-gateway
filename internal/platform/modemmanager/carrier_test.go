package modemmanager

import "testing"

func TestCarrierName(t *testing.T) {
	for _, c := range []struct{ code, operator, want string }{
		{"310260", "Webbing", "T-Mobile (Webbing)"},
		{"310260", "T-Mobile", "T-Mobile"},
		{"310260", "TMobile USA", "TMobile USA"},
		{"310410", "AT&T", "AT&T"},
		{"311480", "", "Verizon"},
		{"45435", "Webbing", "Webbing"},
		{"", "", ""},
	} {
		if got := carrierName(c.code, c.operator); got != c.want {
			t.Errorf("carrierName(%q, %q) = %q, want %q", c.code, c.operator, got, c.want)
		}
	}
}
