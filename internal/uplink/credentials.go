package uplink

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/wxalerts/pws-gateway/internal/atomicfile"
	"github.com/wxalerts/pws-gateway/internal/contract"
)

// Credentials is the content of the credential file named by
// config.Uplink.CredentialFile. The password never lives in config.json and
// never appears in a log line or error message: the type redacts itself.
type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// MqttKey is the owner's account MQTT key from the claim response. When
	// present the uplink uses the V2 topics V2/{mqtt_key}/PWS/{device_id}/...
	MqttKey string `json:"mqtt_key,omitempty"`
	// UserID is the owner's numeric account id, sent by servers that predate
	// the MQTT key. It is the V2 account segment only when MqttKey is empty.
	// A credential file with neither (claimed before contract v2) keeps the
	// v1 topics.
	UserID int64 `json:"user_id,omitempty"`
	// ClientCertFile and ClientKeyFile are optional PEM paths for mutual TLS.
	// Both or neither.
	ClientCertFile string `json:"client_cert_file,omitempty"`
	ClientKeyFile  string `json:"client_key_file,omitempty"`
}

// Account returns the V2 topic account segment: the MQTT key, else the decimal
// user id, else "" (v1 topics).
func (c Credentials) Account() string { return contract.AccountFor(c.MqttKey, c.UserID) }

// LogValue implements slog.LogValuer so a Credentials passed to a logger by
// mistake prints no secret.
func (c Credentials) LogValue() slog.Value {
	return slog.GroupValue(slog.String("username", c.Username), slog.String("password", "[redacted]"))
}

// String redacts the password for fmt verbs.
func (c Credentials) String() string { return "uplink credentials for " + c.Username }

// GoString redacts the password for %#v.
func (c Credentials) GoString() string { return c.String() }

// ErrCredentials is wrapped by every credential file problem. The wrapped
// message never contains file content.
var ErrCredentials = errors.New("uplink: bad credential file")

// LoadCredentials reads and validates the credential file. Unknown keys are
// rejected so a typo does not silently drop the client certificate.
func LoadCredentials(path string) (Credentials, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Credentials{}, err
	}
	var c Credentials
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		// Do not wrap err: a JSON syntax error can quote a fragment.
		return Credentials{}, fmt.Errorf("%w: not valid JSON of the expected shape", ErrCredentials)
	}
	if c.Username == "" || c.Password == "" {
		return Credentials{}, fmt.Errorf("%w: username and password are required", ErrCredentials)
	}
	if c.UserID < 0 {
		return Credentials{}, fmt.Errorf("%w: user_id must be a positive account id", ErrCredentials)
	}
	if c.MqttKey != "" && !contract.ValidAccountKey(c.MqttKey) {
		return Credentials{}, fmt.Errorf("%w: mqtt_key is not a valid account key", ErrCredentials)
	}
	if (c.ClientCertFile == "") != (c.ClientKeyFile == "") {
		return Credentials{}, fmt.Errorf("%w: client_cert_file and client_key_file must be set together", ErrCredentials)
	}
	return c, nil
}

// SaveCredentials writes the credential file atomically with mode 0600. The
// whole struct is written, so the client certificate paths survive a user id
// refresh.
func SaveCredentials(path string, c Credentials) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(path, append(raw, '\n'), 0o600)
}

// TLSConfig builds the broker TLS configuration: the system roots plus the
// optional pinned CA file, TLS 1.2 or newer, and the client certificate when
// the credentials name one.
func TLSConfig(serverName string, cred Credentials, caFile string) (*tls.Config, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("uplink: read CA file: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("uplink: CA file %s holds no PEM certificate", caFile)
		}
	}
	cfg := &tls.Config{RootCAs: pool, ServerName: serverName, MinVersion: tls.VersionTLS12}
	if cred.ClientCertFile != "" {
		cert, err := tls.LoadX509KeyPair(cred.ClientCertFile, cred.ClientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("uplink: load client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}
