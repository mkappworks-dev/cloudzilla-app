package service

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
)

const samlEncryptionPurpose = "saml-encryption-key"

// samlEncryptionKeyBits is the generated key's size. IdPs wrap a 16- or
// 32-byte AES key with it once per sign-in, so the cost of 3072 bits is small.
const samlEncryptionKeyBits = 3072

// ErrSSONoSecretKey refuses to turn on SAML encryption without security.secret_key,
// which seals the private key.
var ErrSSONoSecretKey = errors.New("saml encryption needs security.secret_key")

// ErrSSOInvalidSetting refuses a NameID format or encryption mode the service doesn't know.
var ErrSSOInvalidSetting = errors.New("unknown sso setting value")

// CanSealKeys reports whether security.secret_key is set, which SAML encryption needs.
func (s *SSOService) CanSealKeys() bool { return s.secrets != nil }

// prepareSAMLSettings checks config's choices and keeps the keypair saved in
// prev; when encryption is on and there is no usable keypair, it makes one.
func (s *SSOService) prepareSAMLSettings(config, prev map[string]string) error {
	switch config[model.SAMLKeyNameIDFormat] {
	case "", model.SAMLNameIDUnspecified, model.SAMLNameIDEmail, model.SAMLNameIDPersistent:
	default:
		return fmt.Errorf("%w: nameid_format %q", ErrSSOInvalidSetting, config[model.SAMLKeyNameIDFormat])
	}
	switch config[model.SAMLKeyEncryption] {
	case "", model.SAMLEncryptionOff, model.SAMLEncryptionOptional, model.SAMLEncryptionRequired:
	default:
		return fmt.Errorf("%w: encryption %q", ErrSSOInvalidSetting, config[model.SAMLKeyEncryption])
	}

	// The keypair survives turning encryption off, so turning it back on needs
	// no change at the IdP.
	config[model.SAMLKeyEncCert] = prev[model.SAMLKeyEncCert]
	config[model.SAMLKeyEncKey] = prev[model.SAMLKeyEncKey]
	if model.SAMLEncryptionMode(config) == model.SAMLEncryptionOff {
		return nil
	}
	if s.secrets == nil {
		return ErrSSONoSecretKey
	}
	if _, err := s.samlEncryptionKey(config); err == nil {
		return nil
	} else if !errors.Is(err, errNoSAMLKeypair) && !errors.Is(err, secretbox.ErrUndecryptable) {
		return err
	}
	// A key sealed under another security.secret_key is unusable, so it is replaced.
	cert, sealed, err := s.newSAMLKeypair(config[model.SAMLKeyEntityID])
	if err != nil {
		return err
	}
	config[model.SAMLKeyEncCert] = cert
	config[model.SAMLKeyEncKey] = sealed
	return nil
}

var errNoSAMLKeypair = errors.New("saml encryption keypair not generated")

// samlEncryptionKey opens the sealed private key in config.
func (s *SSOService) samlEncryptionKey(config map[string]string) (*rsa.PrivateKey, error) {
	sealedB64 := config[model.SAMLKeyEncKey]
	if sealedB64 == "" || config[model.SAMLKeyEncCert] == "" {
		return nil, errNoSAMLKeypair
	}
	sealed, err := base64.StdEncoding.DecodeString(sealedB64)
	if err != nil {
		return nil, secretbox.ErrUndecryptable
	}
	der, err := s.secrets.Open(samlEncryptionPurpose, sealed)
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("parse saml encryption key: %w", err)
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("saml encryption key is not RSA")
	}
	return rsaKey, nil
}

// newSAMLKeypair returns a self-signed certificate as base64 DER and its
// private key sealed and base64-encoded. IdPs use the certificate only for
// its public key, so it is not meant to chain anywhere.
func (s *SSOService) newSAMLKeypair(entityID string) (cert, sealedKey string, err error) {
	key, err := rsa.GenerateKey(rand.Reader, samlEncryptionKeyBits)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", "", err
	}
	cn := "Cloudzilla SAML encryption"
	if entityID != "" && len(entityID) <= 64 {
		cn = entityID
	}
	now := s.clock()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDataEncipherment,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	sealed, err := s.secrets.Seal(samlEncryptionPurpose, pkcs8)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(der), base64.StdEncoding.EncodeToString(sealed), nil
}
