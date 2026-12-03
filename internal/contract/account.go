package contract

import (
	"regexp"
	"strconv"
)

// accountKeyRE is the shape of an account MQTT key: 12 characters from lower
// case letters and digits without l, o, 0 and 1.
var accountKeyRE = regexp.MustCompile(`^[a-km-np-z2-9]{12}$`)

// ValidAccountKey reports whether s has the shape of an account MQTT key.
func ValidAccountKey(s string) bool { return accountKeyRE.MatchString(s) }

// ValidAccount reports whether s can be the account segment of a V2 topic: an
// account MQTT key, or a positive integer id in canonical decimal (accepted
// until the server stops using the integer id).
func ValidAccount(s string) bool {
	if ValidAccountKey(s) {
		return true
	}
	id, err := strconv.ParseInt(s, 10, 64)
	// Canonical decimal only: "007" and "+7" are different topics.
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

// AccountFor picks the account segment from what the server returned: the MQTT
// key when it is valid, else a positive user id in decimal, else "" (v1
// topics).
func AccountFor(mqttKey string, userID int64) string {
	switch {
	case ValidAccountKey(mqttKey):
		return mqttKey
	case userID > 0:
		return strconv.FormatInt(userID, 10)
	}
	return ""
}
