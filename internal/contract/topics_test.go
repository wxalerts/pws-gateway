package contract_test

import (
	"errors"
	"testing"

	"github.com/wxalerts/pws-gateway/internal/contract"
)

func TestTopics(t *testing.T) {
	if got := contract.Topic("d_8f3a", contract.KindObs); got != "pws/d_8f3a/obs" {
		t.Errorf("Topic = %q", got)
	}
	if got := contract.CommandTopic("d_8f3a", contract.CmdConfig); got != "pws/d_8f3a/cmd/config" {
		t.Errorf("CommandTopic = %q", got)
	}
	if got := contract.CommandFilter("d_8f3a"); got != "pws/d_8f3a/cmd/#" {
		t.Errorf("CommandFilter = %q", got)
	}
	if got := contract.AckTopic("d_8f3a", "c_01"); got != "pws/d_8f3a/ack/c_01" {
		t.Errorf("AckTopic = %q", got)
	}
}

func TestParseTopic(t *testing.T) {
	good := map[string]contract.ParsedTopic{
		"pws/d_8f3a/status":     {DeviceID: "d_8f3a", Kind: contract.KindStatus},
		"pws/d_8f3a/obs":        {DeviceID: "d_8f3a", Kind: contract.KindObs},
		"pws/d_8f3a/cmd/reboot": {DeviceID: "d_8f3a", Kind: contract.KindCmd, Suffix: "reboot"},
		"pws/d_8f3a/ack/c_01":   {DeviceID: "d_8f3a", Kind: contract.KindAck, Suffix: "c_01"},
	}
	for topic, want := range good {
		got, err := contract.ParseTopic(topic)
		if err != nil {
			t.Errorf("%s: %v", topic, err)
			continue
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", topic, got, want)
		}
	}
	for _, topic := range []string{
		"", "pws", "pws/d_8f3a", "pws//obs", "other/d_8f3a/obs", "pws/d_8f3a/obs/extra",
		"pws/d_8f3a/cmd", "pws/d_8f3a/cmd/", "pws/d_8f3a/cmd/a/b", "pws/d_8f3a/nope",
	} {
		if _, err := contract.ParseTopic(topic); !errors.Is(err, contract.ErrBadTopic) {
			t.Errorf("%q: want ErrBadTopic, got %v", topic, err)
		}
	}
}

func TestScopeV2Topics(t *testing.T) {
	s := contract.Scope{DeviceID: "d_8f3a", Account: "42"}
	for got, want := range map[string]string{
		s.Topic(contract.KindObs):                               "V2/42/PWS/d_8f3a/obs",
		s.Topic(contract.KindObs2):                              "V2/42/PWS/d_8f3a/obs",
		s.Topic(contract.KindStatus):                            "V2/42/PWS/d_8f3a/status",
		s.CommandTopic("reboot"):                                "V2/42/PWS/d_8f3a/cmd/reboot",
		s.CommandFilter():                                       "V2/42/PWS/d_8f3a/cmd/#",
		s.AckTopic("c_01"):                                      "V2/42/PWS/d_8f3a/ack/c_01",
		(contract.Scope{DeviceID: "d"}).Topic(contract.KindTel): "pws/d/tel",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if !s.V2() || (contract.Scope{DeviceID: "d"}).V2() {
		t.Error("V2() must follow Account")
	}
}

func TestParseTopicV2(t *testing.T) {
	good := map[string]contract.ParsedTopic{
		"V2/42/PWS/d_8f3a/obs":        {DeviceID: "d_8f3a", Account: "42", Kind: contract.KindObs},
		"V2/42/PWS/d_8f3a/cmd/reboot": {DeviceID: "d_8f3a", Account: "42", Kind: contract.KindCmd, Suffix: "reboot"},
		"V2/7/PWS/d/ack/c_01":         {DeviceID: "d", Account: "7", Kind: contract.KindAck, Suffix: "c_01"},
		"V2/k3m9x2q7rwtz/PWS/d/obs":   {DeviceID: "d", Account: "k3m9x2q7rwtz", Kind: contract.KindObs},
	}
	for topic, want := range good {
		got, err := contract.ParseTopic(topic)
		if err != nil || got != want || !got.V2() {
			t.Errorf("%s: got %+v, %v; want %+v", topic, got, err, want)
		}
	}
	for _, topic := range []string{
		"V2/42/PWS", "V2/42/PWS/d", "V2//PWS/d/obs", "V2/abc/PWS/d/obs", "V2/0/PWS/d/obs",
		"V2/-1/PWS/d/obs", "V2/007/PWS/d/obs", "V2/+7/PWS/d/obs", "V2/42/pws/d/obs",
		"V2/42/PWS//obs", "V2/42/PWS/d/obs/x", "V2/42/PWS/d/cmd", "V2/42/PWS/d/nope",
		"v2/42/PWS/d/obs",
		"V2/k3m9x2q7rwt/PWS/d/obs", "V2/k3m9x2q7rwtzz/PWS/d/obs", "V2/K3M9X2Q7RWTZ/PWS/d/obs",
		"V2/k3m9x2q7rwtl/PWS/d/obs", "V2/k3m9x2q7rwt0/PWS/d/obs", "V2/k3m9x2q7rwto/PWS/d/obs",
		"V2/k3m9x2q7rwt1/PWS/d/obs",
	} {
		if _, err := contract.ParseTopic(topic); !errors.Is(err, contract.ErrBadTopic) {
			t.Errorf("%q: want ErrBadTopic, got %v", topic, err)
		}
	}
}

func TestScopeV2KeyTopics(t *testing.T) {
	s := contract.Scope{DeviceID: "d_8f3a", Account: "k3m9x2q7rwtz"}
	if got := s.Topic(contract.KindObs); got != "V2/k3m9x2q7rwtz/PWS/d_8f3a/obs" {
		t.Errorf("got %q", got)
	}
	if !s.V2() {
		t.Error("a key scope must be V2")
	}
}

func TestAccountFor(t *testing.T) {
	const key = "k3m9x2q7rwtz"
	for _, c := range []struct {
		key  string
		uid  int64
		want string
	}{
		{key, 42, key}, {key, 0, key}, {"", 42, "42"}, {"bad", 42, "42"},
		{"", 0, ""}, {"bad", 0, ""}, {"", -3, ""},
	} {
		if got := contract.AccountFor(c.key, c.uid); got != c.want {
			t.Errorf("AccountFor(%q, %d) = %q, want %q", c.key, c.uid, got, c.want)
		}
	}
}
