package cwop

import "testing"

func TestAPRSProblems(t *testing.T) {
	ok := Config{Owner: "device", Station: "a", ID: "N0CALL-13", CredentialFile: "aprs.credential",
		PositionOptIn: true, Lat: 30, Lon: -87}
	if p := ok.APRSProblems(); len(p) != 0 {
		t.Errorf("callsign: %v", p)
	}
	cw := ok
	cw.ID = "CW1234"
	if len(cw.APRSProblems()) == 0 {
		t.Error("a CWOP ID was accepted")
	}
	server := ok
	server.Owner = "server"
	if len(server.APRSProblems()) == 0 {
		t.Error("owner server was accepted")
	}
}
