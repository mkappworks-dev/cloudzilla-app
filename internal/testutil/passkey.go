package testutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"slices"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

// Authenticator plays the browser and the device in a passkey ceremony, signing with real keys. The Lie fields break
// one rule each.
type Authenticator struct {
	Origin string
	// Counts signatures like a security key; a synced passkey always reports zero.
	Counts bool
	Synced bool

	LieOrigin           string
	LieRPID             string
	LieChallenge        string
	LieHandle           []byte
	LieCounter          *uint32
	SkipUserVerified    bool
	NotDiscoverable     bool
	SignWithAnotherKey  bool
	IgnoreAllowedOnes   bool
	UnaskedExtensionKey string

	keys []*authenticatorKey
}

type authenticatorKey struct {
	id, handle []byte
	rpID       string
	key        *ecdsa.PrivateKey
	count      uint32
}

func NewAuthenticator(origin string) *Authenticator { return &Authenticator{Origin: origin} }

type credentialRef struct {
	ID string `json:"id"`
}

// Create answers navigator.credentials.create's options, given as the JSON the server sent.
func (a *Authenticator) Create(t *testing.T, options []byte) []byte {
	t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			RP        struct {
				ID string `json:"id"`
			} `json:"rp"`
			User struct {
				ID string `json:"id"`
			} `json:"user"`
			Exclude []credentialRef `json:"excludeCredentials"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &o); err != nil {
		t.Fatalf("creation options: %v", err)
	}
	for _, k := range a.keys {
		if slices.Contains(o.PublicKey.Exclude, credentialRef{b64(k.id)}) {
			t.Fatal("this authenticator already has an excluded passkey")
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k := &authenticatorKey{id: make([]byte, 32), handle: unb64(t, o.PublicKey.User.ID), rpID: o.PublicKey.RP.ID, key: key}
	if _, err := rand.Read(k.id); err != nil {
		t.Fatal(err)
	}
	a.keys = append(a.keys, k)

	point, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	cose := cbor(t, map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:65]})
	data := a.data(k, 0x40)
	data = append(data, make([]byte, 16)...)
	data = binary.BigEndian.AppendUint16(data, uint16(len(k.id)))
	data = append(append(data, k.id...), cose...)
	return a.answer(t, k, o.PublicKey.Challenge, "webauthn.create", map[string]any{"credProps": map[string]any{"rk": !a.NotDiscoverable}},
		func([]byte) map[string]any {
			return map[string]any{
				"attestationObject": b64(cbor(t, map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})),
				"transports":        []string{"internal", "made-up"},
			}
		})
}

// Get answers navigator.credentials.get's options with the newest passkey that fits them.
func (a *Authenticator) Get(t *testing.T, options []byte) []byte {
	t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string          `json:"challenge"`
			RPID      string          `json:"rpId"`
			Allow     []credentialRef `json:"allowCredentials"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &o); err != nil {
		t.Fatalf("request options: %v", err)
	}
	var k *authenticatorKey
	for _, c := range a.keys {
		if a.IgnoreAllowedOnes || c.rpID == o.PublicKey.RPID && (len(o.PublicKey.Allow) == 0 || slices.Contains(o.PublicKey.Allow, credentialRef{b64(c.id)})) {
			k = c
		}
	}
	if k == nil {
		t.Fatalf("no passkey for %s", options)
	}
	if a.Counts {
		k.count++
	}
	data := a.data(k, 0)
	return a.answer(t, k, o.PublicKey.Challenge, "webauthn.get", map[string]any{}, func(clientData []byte) map[string]any {
		signer := k.key
		if a.SignWithAnotherKey {
			signer, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		}
		hash := sha256.Sum256(clientData)
		digest := sha256.Sum256(append(slices.Clone(data), hash[:]...))
		sig, err := ecdsa.SignASN1(rand.Reader, signer, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		handle := k.handle
		if a.LieHandle != nil {
			handle = a.LieHandle
		}
		return map[string]any{"authenticatorData": b64(data), "signature": b64(sig), "userHandle": b64(handle)}
	})
}

func (a *Authenticator) data(k *authenticatorKey, flags byte) []byte {
	rpID := k.rpID
	if a.LieRPID != "" {
		rpID = a.LieRPID
	}
	flags |= 0x01
	if !a.SkipUserVerified {
		flags |= 0x04
	}
	if a.Synced {
		flags |= 0x08 | 0x10
	}
	count := k.count
	if a.LieCounter != nil {
		count = *a.LieCounter
	}
	hash := sha256.Sum256([]byte(rpID))
	return binary.BigEndian.AppendUint32(append(hash[:], flags), count)
}

func (a *Authenticator) answer(t *testing.T, k *authenticatorKey, challenge, kind string, extensions map[string]any, response func(clientData []byte) map[string]any) []byte {
	t.Helper()
	origin := a.Origin
	if a.LieOrigin != "" {
		origin = a.LieOrigin
	}
	if a.LieChallenge != "" {
		challenge = a.LieChallenge
	}
	if a.UnaskedExtensionKey != "" {
		extensions[a.UnaskedExtensionKey] = true
	}
	clientData, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin, "crossOrigin": false})
	if err != nil {
		t.Fatal(err)
	}
	body := response(clientData)
	body["clientDataJSON"] = b64(clientData)
	out, err := json.Marshal(map[string]any{
		"id": b64(k.id), "rawId": b64(k.id), "type": "public-key", "authenticatorAttachment": "platform",
		"clientExtensionResults": extensions, "response": body,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func unb64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return b
}

func cbor(t *testing.T, v any) []byte {
	t.Helper()
	b, err := webauthncbor.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
