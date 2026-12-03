package contract

import (
	"errors"
	"fmt"
	"strings"
)

// TopicPrefix is the first segment of every v1 topic in the contract.
const TopicPrefix = "pws"

// Topic tree of contract v2: V2/{account}/PWS/{device_id}/{leaf}. The leaves
// under the device are the same as in v1. {account} is the owner's MQTT key,
// returned by the claim flow (the integer account id is accepted until the
// server stops using it).
const (
	TopicPrefixV2 = "V2"
	topicPWSV2    = "PWS"
)

// ErrBadTopic is returned by ParseTopic for a topic outside the contract.
var ErrBadTopic = errors.New("contract: topic is not part of the PWS contract")

// Scope says which topic tree a device uses. A device that holds a user id
// (Account != "") uses the V2 tree; a device without one keeps the v1 tree, so
// a gateway on old firmware, or one claimed before the server returned an
// account, is unchanged.
type Scope struct {
	DeviceID string
	// Account is the owner's account segment: the MQTT key, or a decimal
	// account id. Empty means "none": v1 topics.
	Account string
}

// V2 reports whether the scope uses the V2 topic tree.
func (s Scope) V2() bool { return s.Account != "" }

// base is pws/{device} or V2/{user}/PWS/{device}.
func (s Scope) base() string {
	if s.V2() {
		return TopicPrefixV2 + "/" + s.Account + "/" + topicPWSV2 + "/" + s.DeviceID
	}
	return TopicPrefix + "/" + s.DeviceID
}

// Topic returns the topic of a single segment kind (status, obs, tel, event,
// update). KindObs2 maps to the obs leaf.
func (s Scope) Topic(kind Kind) string {
	if kind == KindObs2 {
		kind = KindObs
	}
	return s.base() + "/" + string(kind)
}

// CommandTopic returns .../cmd/{type}.
func (s Scope) CommandTopic(cmdType string) string { return s.Topic(KindCmd) + "/" + cmdType }

// CommandFilter returns the subscription filter .../cmd/# that a device
// subscribes to. The broker ACL allows nothing else.
func (s Scope) CommandFilter() string { return s.Topic(KindCmd) + "/#" }

// AckTopic returns .../ack/{cmdID}.
func (s Scope) AckTopic(cmdID string) string { return s.Topic(KindAck) + "/" + cmdID }

// Topic returns pws/{deviceID}/{kind} for the single segment kinds (status,
// obs, tel, event, update). Use CommandTopic and AckTopic for cmd and ack.
// It builds the v1 tree; use Scope for the V2 tree.
func Topic(deviceID string, kind Kind) string { return Scope{DeviceID: deviceID}.Topic(kind) }

// CommandTopic returns pws/{deviceID}/cmd/{type}.
func CommandTopic(deviceID, cmdType string) string {
	return Scope{DeviceID: deviceID}.CommandTopic(cmdType)
}

// CommandFilter returns the subscription filter pws/{deviceID}/cmd/#.
func CommandFilter(deviceID string) string { return Scope{DeviceID: deviceID}.CommandFilter() }

// AckTopic returns pws/{deviceID}/ack/{cmdID}.
func AckTopic(deviceID, cmdID string) string { return Scope{DeviceID: deviceID}.AckTopic(cmdID) }

// ParsedTopic is the result of ParseTopic.
type ParsedTopic struct {
	DeviceID string
	// Account is the account segment of a V2 topic, empty for a v1 topic.
	Account string
	Kind    Kind
	// Suffix is the command type for cmd topics and the command id for ack
	// topics. Empty for other kinds.
	Suffix string
}

// V2 reports whether the topic is in the V2 tree.
func (p ParsedTopic) V2() bool { return p.Account != "" }

// ParseTopic splits a topic from the contract into its parts. It accepts
// exactly pws/{device_id}/{kind} for the single segment kinds and
// pws/{device_id}/{cmd|ack}/{suffix} for the two segment kinds, and the same
// under V2/{account}/PWS/{device_id}/.
func ParseTopic(topic string) (ParsedTopic, error) {
	parts := strings.Split(topic, "/")
	var p ParsedTopic
	switch {
	case len(parts) >= 3 && parts[0] == TopicPrefix && parts[1] != "":
		p.DeviceID = parts[1]
		parts = parts[2:]
	case len(parts) >= 5 && parts[0] == TopicPrefixV2 && parts[2] == topicPWSV2 && parts[3] != "":
		if !ValidAccount(parts[1]) {
			return ParsedTopic{}, fmt.Errorf("%w: bad account in %q", ErrBadTopic, topic)
		}
		p.Account, p.DeviceID = parts[1], parts[3]
		parts = parts[4:]
	default:
		return ParsedTopic{}, fmt.Errorf("%w: %q", ErrBadTopic, topic)
	}
	p.Kind = Kind(parts[0])
	switch p.Kind {
	case KindStatus, KindObs, KindTel, KindEvent, KindUpdate:
		if len(parts) != 1 {
			return ParsedTopic{}, fmt.Errorf("%w: %q has extra segments", ErrBadTopic, topic)
		}
	case KindCmd, KindAck:
		if len(parts) != 2 || parts[1] == "" {
			return ParsedTopic{}, fmt.Errorf("%w: %q needs exactly one segment after %s", ErrBadTopic, topic, p.Kind)
		}
		p.Suffix = parts[1]
	default:
		return ParsedTopic{}, fmt.Errorf("%w: unknown kind %q in %q", ErrBadTopic, parts[0], topic)
	}
	return p, nil
}
