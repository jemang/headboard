// Package webauthntest is a software passkey for tests: it answers the
// options Headboard sends with the JSON a browser would post back, signed by a
// real ES256 key. go-webauthn ships no virtual authenticator, and the server
// side can only be tested end to end with one.
//
// Every field is public so a test can break one thing at a time: the origin,
// the relying party, the user-verified flag or the signature counter.
package webauthntest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

// Authenticator is one passkey on one pretend device.
type Authenticator struct {
	// Origin is what the pretend browser reports, e.g. https://headboard.example.com.
	Origin string
	// RPID overrides the relying party the authenticator signs for. Empty
	// means the one in the options.
	RPID string

	// UserVerified sets the UV flag: a fingerprint or device PIN was checked.
	UserVerified bool
	// BackupEligible and BackupState mark a synced passkey.
	BackupEligible, BackupState bool
	// SignCount is the counter sent with the next assertion. A synced
	// passkey keeps it at zero; a device key increments it.
	SignCount uint32
	// Increment adds one to SignCount before every assertion.
	Increment bool

	CredentialID []byte
	UserHandle   []byte

	key *ecdsa.PrivateKey
}

// New returns a verified, device-bound passkey for origin.
func New(origin string) *Authenticator {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}

	id := make([]byte, 32)
	_, _ = rand.Read(id)

	return &Authenticator{Origin: origin, UserVerified: true, CredentialID: id, key: key, Increment: true}
}

const (
	flagUP = 0x01
	flagUV = 0x04
	flagBE = 0x08
	flagBS = 0x10
	flagAT = 0x40
)

var b64 = base64.RawURLEncoding

type options struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
		RPID      string `json:"rpId"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	} `json:"publicKey"`
}

func parse(raw []byte) (options, error) {
	var o options
	if err := json.Unmarshal(raw, &o); err != nil {
		return o, err
	}
	if o.PublicKey.Challenge == "" {
		return o, errors.New("webauthntest: options carry no challenge")
	}

	return o, nil
}

func (a *Authenticator) flags(attested bool) byte {
	f := byte(flagUP)
	if a.UserVerified {
		f |= flagUV
	}
	if a.BackupEligible {
		f |= flagBE
	}
	if a.BackupState {
		f |= flagBS
	}
	if attested {
		f |= flagAT
	}

	return f
}

func (a *Authenticator) rpID(fromOptions string) string {
	if a.RPID != "" {
		return a.RPID
	}

	return fromOptions
}

func (a *Authenticator) clientData(kind, challenge string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": a.Origin, "crossOrigin": false})

	return raw
}

func authData(rpID string, flags byte, counter uint32, attested []byte) []byte {
	hash := sha256.Sum256([]byte(rpID))
	out := append([]byte{}, hash[:]...)
	out = append(out, flags)
	out = binary.BigEndian.AppendUint32(out, counter)

	return append(out, attested...)
}

// Register answers navigator.credentials.create options (the JSON Headboard
// returns from register/begin) with the credential JSON to post back.
func (a *Authenticator) Register(optionsJSON []byte) ([]byte, error) {
	o, err := parse(optionsJSON)
	if err != nil {
		return nil, err
	}

	if a.UserHandle, err = b64.DecodeString(o.PublicKey.User.ID); err != nil {
		return nil, fmt.Errorf("webauthntest: user id: %w", err)
	}

	coseKey, err := cbor.Marshal(map[int]any{
		1: 2, 3: -7, -1: 1, // EC2, ES256, P-256
		-2: pad32(a.key.X.Bytes()), -3: pad32(a.key.Y.Bytes()),
	})
	if err != nil {
		return nil, err
	}

	attested := make([]byte, 16) // AAGUID: all zero, like a "none" attestation
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(a.CredentialID)))
	attested = append(attested, a.CredentialID...)
	attested = append(attested, coseKey...)

	data := authData(a.rpID(o.PublicKey.RP.ID), a.flags(true), a.SignCount, attested)

	object, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})
	if err != nil {
		return nil, err
	}

	return json.Marshal(map[string]any{
		"id": b64.EncodeToString(a.CredentialID), "rawId": b64.EncodeToString(a.CredentialID), "type": "public-key",
		"authenticatorAttachment": "platform",
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(a.clientData("webauthn.create", o.PublicKey.Challenge)),
			"attestationObject": b64.EncodeToString(object),
			"transports":        []string{"internal", "hybrid"},
		},
	})
}

// Login answers navigator.credentials.get options (the JSON Headboard
// returns from login/begin) with the assertion JSON to post back.
func (a *Authenticator) Login(optionsJSON []byte) ([]byte, error) {
	o, err := parse(optionsJSON)
	if err != nil {
		return nil, err
	}

	if a.Increment {
		a.SignCount++
	}

	data := authData(a.rpID(o.PublicKey.RPID), a.flags(false), a.SignCount, nil)
	client := a.clientData("webauthn.get", o.PublicKey.Challenge)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, data...), clientHash[:]...))

	sig, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		return nil, err
	}

	return json.Marshal(map[string]any{
		"id": b64.EncodeToString(a.CredentialID), "rawId": b64.EncodeToString(a.CredentialID), "type": "public-key",
		"authenticatorAttachment": "platform",
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(client),
			"authenticatorData": b64.EncodeToString(data),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(a.UserHandle),
		},
	})
}

func pad32(b []byte) []byte {
	if len(b) >= 32 {
		return b
	}

	return append(make([]byte, 32-len(b)), b...)
}
