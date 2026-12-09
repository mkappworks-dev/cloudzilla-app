package service

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// SAMLRequestTTL is how long a user has to finish signing in at the IdP.
const SAMLRequestTTL = 15 * time.Minute

var errSAMLRequestID = errors.New("saml response does not answer a request from this instance")

// An AuthnRequest ID carries its own expiry and MAC, so InResponseTo can be checked
// without storing pending requests. The leading "_" keeps it a valid XML ID.
func newSAMLRequestID(secret string, expires time.Time) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	body := "_" + hex.EncodeToString(nonce) + "." + strconv.FormatInt(expires.Unix(), 10)
	return body + "." + samlRequestMAC(secret, body), nil
}

func parseSAMLRequestID(secret, id string, now time.Time) (time.Time, error) {
	i := strings.LastIndexByte(id, '.')
	if i < 0 || !hmac.Equal([]byte(id[i+1:]), []byte(samlRequestMAC(secret, id[:i]))) {
		return time.Time{}, errSAMLRequestID
	}
	_, unix, _ := strings.Cut(id[:i], ".")
	sec, err := strconv.ParseInt(unix, 10, 64)
	if err != nil || now.After(time.Unix(sec, 0)) {
		return time.Time{}, errSAMLRequestID
	}
	return time.Unix(sec, 0), nil
}

func samlRequestMAC(secret, body string) string {
	key := hmac.New(sha256.New, []byte(secret))
	key.Write([]byte("cloudzilla:saml-request:v1"))
	mac := hmac.New(sha256.New, key.Sum(nil))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}
