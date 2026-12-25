package cwop

import "github.com/wxalerts/pws-gateway/internal/relay"

// APRSProblems validates the relay.aprs section: the same settings and packets
// as CWOP, sent to APRS-IS under the owner's own callsign.
func (c Config) APRSProblems() []relay.Problem {
	if c.CredentialFile == "" {
		c.CredentialFile = "aprs.credential" // the daemon's default
	}
	out := c.Problems()
	add := func(code, msg string) { out = append(out, relay.Problem{Code: code, Msg: msg}) }
	switch {
	case relay.Owner(c.Owner).ServerSends():
		add(relay.CodeBadOwner, "APRS is only sent by this Pi")
	case relay.Owner(c.Owner).PiSends() && ClassifyID(c.ID) == IDNonHam:
		add(relay.CodeBadID, "APRS needs an amateur callsign, CWOP IDs belong in the CWOP relay")
	}
	return out
}
