package modemmanager

import "strings"

// networks names the US operators by MCC and MNC. An IoT SIM makes the modem
// report the SIM provider as the operator name, so the code is the only thing
// that says which network is in use.
var networks = map[string]string{
	"310160": "T-Mobile", "310200": "T-Mobile", "310210": "T-Mobile", "310220": "T-Mobile",
	"310230": "T-Mobile", "310240": "T-Mobile", "310250": "T-Mobile", "310260": "T-Mobile",
	"310270": "T-Mobile", "310310": "T-Mobile", "310490": "T-Mobile", "310660": "T-Mobile",
	"310800": "T-Mobile",
	"310150": "AT&T", "310170": "AT&T", "310280": "AT&T", "310380": "AT&T",
	"310410": "AT&T", "311180": "AT&T", "313100": "FirstNet",
	"310004": "Verizon", "310012": "Verizon", "311480": "Verizon",
}

// carrierName returns "Network (SIM provider)" when the two differ.
func carrierName(mccmnc, operator string) string {
	network := networks[mccmnc]
	switch {
	case network == "":
		return operator
	case operator == "":
		return network
	case strings.Contains(plain(operator), plain(network)):
		return operator
	}
	return network + " (" + operator + ")"
}

// plain drops case and punctuation so "T-Mobile" matches "TMobile USA".
func plain(s string) string {
	return strings.NewReplacer("-", "", " ", "", "&", "").Replace(strings.ToLower(s))
}
