package uplink

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialsAccountAndOldFiles(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		json    string
		account string
		bad     bool
	}{
		"v1":          {`{"username":"u","password":"p"}`, "", false},
		"old user id": {`{"username":"u","password":"p","user_id":7}`, "7", false},
		"key":         {`{"username":"u","password":"p","mqtt_key":"k3m9x2q7rwtz"}`, "k3m9x2q7rwtz", false},
		"key wins":    {`{"username":"u","password":"p","mqtt_key":"k3m9x2q7rwtz","user_id":7}`, "k3m9x2q7rwtz", false},
		"bad key":     {`{"username":"u","password":"p","mqtt_key":"ABC"}`, "", true},
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(c.json), 0o600); err != nil {
			t.Fatal(err)
		}
		cred, err := LoadCredentials(path)
		if c.bad {
			if !errors.Is(err, ErrCredentials) {
				t.Errorf("%s: want ErrCredentials, got %v", name, err)
			}
			continue
		}
		if err != nil || cred.Account() != c.account {
			t.Errorf("%s: account %q, err %v; want %q", name, cred.Account(), err, c.account)
		}
	}
}
