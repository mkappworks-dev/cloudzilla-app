package service

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/beevik/etree"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
)

var (
	spEncKey    = sync.OnceValue(func() *rsa.PrivateKey { return mustRSAKey(2048) })
	otherEncKey = sync.OnceValue(func() *rsa.PrivateKey { return mustRSAKey(2048) })
	samlTestBox = sync.OnceValue(func() *secretbox.Box {
		box, err := secretbox.New([]byte(strings.Repeat("k", secretbox.MinKeyLen)))
		if err != nil {
			panic(err)
		}
		return box
	})
)

func mustRSAKey(bits int) *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		panic(err)
	}
	return k
}

// saveEncryptedSAML saves SAML with encryption in mode and spEncKey as its
// keypair, sealed as SaveSettings would, without generating a key per test.
func saveEncryptedSAML(t *testing.T, svc *SSOService, mode string) {
	t.Helper()
	svc.WithSecrets(samlTestBox())
	pkcs8, err := x509.MarshalPKCS8PrivateKey(spEncKey())
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := samlTestBox().Seal(samlEncryptionPurpose, pkcs8)
	if err != nil {
		t.Fatal(err)
	}
	saveSAMLWith(t, svc, idpSigner(), map[string]string{
		model.SAMLKeyEncryption: mode,
		model.SAMLKeyEncCert:    "MIIB",
		model.SAMLKeyEncKey:     base64.StdEncoding.EncodeToString(sealed),
	})
}

type encOpts struct {
	dataAlg, keyAlg string
	digest, mgf     string // URIs; empty leaves the element out
	to              *rsa.PublicKey
	// keyBeside puts the EncryptedKey beside EncryptedData instead of in its KeyInfo.
	keyBeside bool
	// tamper flips a byte of the data ciphertext.
	tamper bool
}

var gcmOAEP = encOpts{dataAlg: xmlencAES256GCM, keyAlg: xmlencOAEPMGF1P}

var testHashes = map[string]crypto.Hash{
	"": crypto.SHA1, xmldsigNS + "sha1": crypto.SHA1, "http://www.w3.org/2001/04/xmlenc#sha256": crypto.SHA256,
	xmlenc11NS + "mgf1sha256": crypto.SHA256,
}

// encryptSAMLElement returns the EncryptedAssertion an IdP would send for el,
// serialized without the namespace declarations its ancestors make.
func encryptSAMLElement(t *testing.T, el *etree.Element, o encOpts) *etree.Element {
	t.Helper()
	if o.to == nil {
		o.to = &spEncKey().PublicKey
	}
	doc := etree.NewDocument()
	doc.SetRoot(el.Copy())
	plain, err := doc.WriteToBytes()
	if err != nil {
		t.Fatal(err)
	}

	keyLen := 32
	if strings.Contains(o.dataAlg, "128") {
		keyLen = 16
	}
	cek := make([]byte, keyLen)
	_, _ = rand.Read(cek)
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	if strings.HasSuffix(o.dataAlg, "-gcm") {
		aead, _ := cipher.NewGCM(block)
		iv := make([]byte, aead.NonceSize())
		_, _ = rand.Read(iv)
		data = aead.Seal(iv, iv, plain, nil)
	} else {
		pad := aes.BlockSize - len(plain)%aes.BlockSize
		plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
		data = make([]byte, aes.BlockSize+len(plain))
		_, _ = rand.Read(data[:aes.BlockSize])
		cipher.NewCBCEncrypter(block, data[:aes.BlockSize]).CryptBlocks(data[aes.BlockSize:], plain)
	}
	if o.tamper {
		data[len(data)-1] ^= 1
	}

	mgf := testHashes[o.mgf]
	if o.keyAlg == xmlencOAEPMGF1P {
		mgf = crypto.SHA1
	}
	wrapped, err := rsa.EncryptOAEPWithOptions(rand.Reader, o.to, cek, &rsa.OAEPOptions{Hash: testHashes[o.digest], MGFHash: mgf})
	if err != nil {
		t.Fatal(err)
	}

	var ek strings.Builder
	fmt.Fprintf(&ek, `<xenc:EncryptedKey xmlns:xenc="%s"><xenc:EncryptionMethod Algorithm="%s">`, xmlencNS, o.keyAlg)
	if o.digest != "" {
		fmt.Fprintf(&ek, `<ds:DigestMethod xmlns:ds="%s" Algorithm="%s"/>`, xmldsigNS, o.digest)
	}
	if o.mgf != "" {
		fmt.Fprintf(&ek, `<xenc11:MGF xmlns:xenc11="%s" Algorithm="%s"/>`, xmlenc11NS, o.mgf)
	}
	fmt.Fprintf(&ek, `</xenc:EncryptionMethod><xenc:CipherData><xenc:CipherValue>%s</xenc:CipherValue></xenc:CipherData></xenc:EncryptedKey>`, base64.StdEncoding.EncodeToString(wrapped))

	keyInfo, beside := `<ds:KeyInfo xmlns:ds="`+xmldsigNS+`">`+ek.String()+`</ds:KeyInfo>`, ""
	if o.keyBeside {
		keyInfo, beside = "", ek.String()
	}
	x := fmt.Sprintf(`<saml:EncryptedAssertion><xenc:EncryptedData xmlns:xenc="%s" Type="%sElement"><xenc:EncryptionMethod Algorithm="%s"/>%s<xenc:CipherData><xenc:CipherValue>%s</xenc:CipherValue></xenc:CipherData></xenc:EncryptedData>%s</saml:EncryptedAssertion>`,
		xmlencNS, xmlencNS, o.dataAlg, keyInfo, base64.StdEncoding.EncodeToString(data), beside)
	out := etree.NewDocument()
	if err := out.ReadFromString(x); err != nil {
		t.Fatal(err)
	}
	return out.Root()
}

func signedAssertion(t *testing.T, id string) *etree.Element {
	t.Helper()
	return signSAMLAssertion(t, idpSigner(), samlAssertionElement(t, validSAMLSpec(id)), nil)
}

// signedResponseOf signs a Response holding children, as an IdP that signs the whole response does.
func signedResponseOf(t *testing.T, signer *samlSigner, children ...*etree.Element) string {
	t.Helper()
	root := samlResponseRoot(samlSuccess)
	for _, c := range children {
		root.AddChild(c)
	}
	return serializeSAML(t, signSAMLElement(t, signer, root, nil))
}

func TestHandleSAMLCallback_DecryptsAssertions(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveEncryptedSAML(t, svc, model.SAMLEncryptionOptional)
	sha256URI := "http://www.w3.org/2001/04/xmlenc#sha256"

	for _, tc := range []struct {
		name string
		o    encOpts
	}{
		{"AES-256-GCM, rsa-oaep-mgf1p", gcmOAEP},
		{"AES-128-GCM, rsa-oaep-mgf1p with SHA-1 named", encOpts{dataAlg: xmlencAES128GCM, keyAlg: xmlencOAEPMGF1P, digest: xmldsigNS + "sha1"}},
		{"rsa-oaep-mgf1p with a SHA-256 digest", encOpts{dataAlg: xmlencAES256GCM, keyAlg: xmlencOAEPMGF1P, digest: sha256URI}},
		{"xmlenc11 rsa-oaep, defaults", encOpts{dataAlg: xmlencAES256GCM, keyAlg: xmlencOAEP}},
		{"xmlenc11 rsa-oaep, SHA-256 and MGF1-SHA-256", encOpts{dataAlg: xmlencAES128GCM, keyAlg: xmlencOAEP, digest: sha256URI, mgf: xmlenc11NS + "mgf1sha256"}},
		{"EncryptedKey beside EncryptedData", encOpts{dataAlg: xmlencAES256GCM, keyAlg: xmlencOAEPMGF1P, keyBeside: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "_dec_" + strings.NewReplacer(" ", "_", ",", "", "-", "_").Replace(tc.name)
			u, token, err := callback(svc, samlResponseOf(t, encryptSAMLElement(t, signedAssertion(t, id), tc.o)))
			if err != nil || u == nil || token == "" {
				t.Fatalf("user %v, err %v", u, err)
			}
			if u.Username != "ann" {
				t.Errorf("signed in as %q, want ann", u.Username)
			}
		})
	}
}

// ADR 7: CBC only inside a Response whose own signature verifies.
func TestHandleSAMLCallback_CBCNeedsASignedResponse(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveEncryptedSAML(t, svc, model.SAMLEncryptionRequired)

	for _, alg := range []string{xmlencAES128CBC, xmlencAES256CBC} {
		cbc := encOpts{dataAlg: alg, keyAlg: xmlencOAEPMGF1P}
		ea := encryptSAMLElement(t, signedAssertion(t, "_cbc_unsigned"+alg[len(alg)-7:len(alg)-4]), cbc)
		if _, _, err := callback(svc, samlResponseOf(t, ea)); !errors.Is(err, errSAMLDecrypt) {
			t.Errorf("%s in an unsigned response: got %v, want errSAMLDecrypt", alg, err)
		}
		ea = encryptSAMLElement(t, signedAssertion(t, "_cbc_other"+alg[len(alg)-7:len(alg)-4]), cbc)
		if _, _, err := callback(svc, signedResponseOf(t, otherSigner(), ea)); !errors.Is(err, errSAMLDecrypt) {
			t.Errorf("%s in a response signed by another key: got %v, want errSAMLDecrypt", alg, err)
		}
		ea = encryptSAMLElement(t, signedAssertion(t, "_cbc_signed"+alg[len(alg)-7:len(alg)-4]), cbc)
		if u, _, err := callback(svc, signedResponseOf(t, idpSigner(), ea)); err != nil || u == nil {
			t.Errorf("%s in a signed response: user %v, err %v", alg, u, err)
		}
	}
}

func TestHandleSAMLCallback_EncryptionRefusals(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveEncryptedSAML(t, svc, model.SAMLEncryptionRequired)

	for _, tc := range []struct {
		name string
		resp func(t *testing.T, id string) string
		want error // errSAMLDecrypt, or nil for any other refusal
	}{
		// Refused by name before any unwrapping, so the key inside needn't be RSA 1.5.
		{"RSA 1.5 key transport", func(t *testing.T, id string) string {
			ea := encryptSAMLElement(t, signedAssertion(t, id), gcmOAEP)
			ea.FindElement(".//EncryptedKey/EncryptionMethod").CreateAttr("Algorithm", xmlencNS+"rsa-1_5")
			return samlResponseOf(t, ea)
		}, errSAMLDecrypt},
		{"3DES data", func(t *testing.T, id string) string {
			ea := encryptSAMLElement(t, signedAssertion(t, id), gcmOAEP)
			ea.FindElement(".//EncryptedData/EncryptionMethod").CreateAttr("Algorithm", xmlencNS+"tripledes-cbc")
			return samlResponseOf(t, ea)
		}, errSAMLDecrypt},
		{"AES-192-GCM data", func(t *testing.T, id string) string {
			ea := encryptSAMLElement(t, signedAssertion(t, id), gcmOAEP)
			ea.FindElement(".//EncryptedData/EncryptionMethod").CreateAttr("Algorithm", xmlenc11NS+"aes192-gcm")
			return samlResponseOf(t, ea)
		}, errSAMLDecrypt},
		{"encrypted to another key", func(t *testing.T, id string) string {
			o := gcmOAEP
			o.to = &otherEncKey().PublicKey
			return samlResponseOf(t, encryptSAMLElement(t, signedAssertion(t, id), o))
		}, errSAMLDecrypt},
		{"ciphertext changed", func(t *testing.T, id string) string {
			o := gcmOAEP
			o.tamper = true
			return samlResponseOf(t, encryptSAMLElement(t, signedAssertion(t, id), o))
		}, errSAMLDecrypt},
		{"no EncryptedKey", func(t *testing.T, id string) string {
			ea := encryptSAMLElement(t, signedAssertion(t, id), gcmOAEP)
			ki := ea.FindElement(".//KeyInfo")
			ki.Parent().RemoveChild(ki)
			return samlResponseOf(t, ea)
		}, errSAMLDecrypt},
		{"plain assertion when required", func(t *testing.T, id string) string {
			return samlResponseOf(t, signedAssertion(t, id))
		}, nil},
		{"plain beside encrypted", func(t *testing.T, id string) string {
			return samlResponseOf(t, signedAssertion(t, id), encryptSAMLElement(t, signedAssertion(t, id+"_enc"), gcmOAEP))
		}, nil},
		{"two encrypted", func(t *testing.T, id string) string {
			return samlResponseOf(t, encryptSAMLElement(t, signedAssertion(t, id), gcmOAEP), encryptSAMLElement(t, signedAssertion(t, id+"_2"), gcmOAEP))
		}, nil},
		{"decrypted assertion unsigned", func(t *testing.T, id string) string {
			return samlResponseOf(t, encryptSAMLElement(t, samlAssertionElement(t, validSAMLSpec(id)), gcmOAEP))
		}, nil},
		{"decrypted assertion nests another", func(t *testing.T, id string) string {
			a := signedAssertion(t, id)
			a.CreateElement("saml:Advice").AddChild(samlAssertionElement(t, validSAMLSpec(id+"_inner")))
			return samlResponseOf(t, encryptSAMLElement(t, a, gcmOAEP))
		}, nil},
		{"decrypted element is not an assertion", func(t *testing.T, id string) string {
			return samlResponseOf(t, encryptSAMLElement(t, etree.NewElement("saml:Subject"), gcmOAEP))
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "_encrej_" + strings.ReplaceAll(tc.name, " ", "_")
			u, token, err := callback(svc, tc.resp(t, id))
			if err == nil || u != nil || token != "" {
				t.Fatalf("got user %v, err %v; want a refusal", u, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestHandleSAMLCallback_EncryptionModes(t *testing.T) {
	encrypted := func(t *testing.T, id string) string {
		return samlResponseOf(t, encryptSAMLElement(t, signedAssertion(t, id), gcmOAEP))
	}
	plain := func(t *testing.T, id string) string { return samlResponseOf(t, signedAssertion(t, id)) }

	for _, tc := range []struct {
		mode               string
		plainOK, encryptOK bool
	}{
		{model.SAMLEncryptionOff, true, false},
		{model.SAMLEncryptionOptional, true, true},
		{model.SAMLEncryptionRequired, false, true},
	} {
		svc, _ := newSSOTestService(t)
		saveEncryptedSAML(t, svc, tc.mode)
		if _, _, err := callback(svc, plain(t, "_mode_plain_"+tc.mode)); (err == nil) != tc.plainOK {
			t.Errorf("%s, plain assertion: err %v", tc.mode, err)
		}
		if _, _, err := callback(svc, encrypted(t, "_mode_enc_"+tc.mode)); (err == nil) != tc.encryptOK {
			t.Errorf("%s, encrypted assertion: err %v", tc.mode, err)
		}
	}
}

func TestSaveSettings_SAMLEncryptionKeypair(t *testing.T) {
	ctx := context.Background()
	svc, _ := newSSOTestService(t)
	settings := func(mode string) map[string]string {
		cfg := map[string]string{model.SAMLKeyEncryption: mode}
		for k, v := range readySAML {
			cfg[k] = v
		}
		return cfg
	}
	saved := func() map[string]string {
		cfg, err := svc.GetConfig(ctx, "saml")
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Config
	}

	if err := svc.SaveSettings(ctx, "saml", settings(model.SAMLEncryptionOptional)); !errors.Is(err, ErrSSONoSecretKey) {
		t.Fatalf("without security.secret_key: got %v, want ErrSSONoSecretKey", err)
	}
	if err := svc.SaveSettings(ctx, "saml", settings(model.SAMLEncryptionOff)); err != nil {
		t.Fatalf("off without security.secret_key: %v", err)
	}

	svc.WithSecrets(samlTestBox())
	if err := svc.SaveSettings(ctx, "saml", settings(model.SAMLEncryptionRequired)); err != nil {
		t.Fatal(err)
	}
	first := saved()
	certDER, err := base64.StdEncoding.DecodeString(first[model.SAMLKeyEncCert])
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}
	key, err := svc.samlEncryptionKey(first)
	if err != nil {
		t.Fatal(err)
	}
	if !key.PublicKey.Equal(cert.PublicKey) || key.N.BitLen() != samlEncryptionKeyBits {
		t.Errorf("stored key does not match the certificate, or is %d bits", key.N.BitLen())
	}
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(key)
	sealed, _ := base64.StdEncoding.DecodeString(first[model.SAMLKeyEncKey])
	if bytes.Contains(sealed, pkcs8[len(pkcs8)-64:]) {
		t.Error("private key stored in the clear")
	}

	meta, err := svc.SAMLMetadataXML(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `<md:KeyDescriptor use="encryption">`) || !strings.Contains(meta, first[model.SAMLKeyEncCert]) {
		t.Errorf("metadata lacks the encryption key:\n%s", meta)
	}
	if gcm, cbc := strings.Index(meta, "aes128-gcm"), strings.Index(meta, "aes128-cbc"); gcm < 0 || cbc < gcm {
		t.Errorf("metadata does not list GCM before CBC:\n%s", meta)
	}
	if strings.Contains(meta, "rsa-1_5") || strings.Contains(meta, "tripledes") {
		t.Errorf("metadata offers a refused algorithm:\n%s", meta)
	}

	// Off keeps the keypair but stops publishing it; on again reuses it.
	if err := svc.SaveSettings(ctx, "saml", settings(model.SAMLEncryptionOff)); err != nil {
		t.Fatal(err)
	}
	if saved()[model.SAMLKeyEncCert] != first[model.SAMLKeyEncCert] {
		t.Error("turning encryption off dropped the keypair")
	}
	if meta, _ := svc.SAMLMetadataXML(ctx); strings.Contains(meta, "KeyDescriptor") {
		t.Errorf("metadata publishes the key with encryption off:\n%s", meta)
	}
	if err := svc.SaveSettings(ctx, "saml", settings(model.SAMLEncryptionOptional)); err != nil {
		t.Fatal(err)
	}
	if saved()[model.SAMLKeyEncCert] != first[model.SAMLKeyEncCert] {
		t.Error("turning encryption on again made a new keypair")
	}

	// A form can't plant a keypair of its own.
	planted := settings(model.SAMLEncryptionOptional)
	planted[model.SAMLKeyEncCert], planted[model.SAMLKeyEncKey] = "planted", "planted"
	if err := svc.SaveSettings(ctx, "saml", planted); err != nil {
		t.Fatal(err)
	}
	if saved()[model.SAMLKeyEncCert] != first[model.SAMLKeyEncCert] {
		t.Error("the submitted keypair replaced the stored one")
	}

	// Under another security.secret_key the old key can't be opened, so a new one is made.
	other, err := secretbox.New([]byte(strings.Repeat("o", secretbox.MinKeyLen)))
	if err != nil {
		t.Fatal(err)
	}
	svc.WithSecrets(other)
	if err := svc.SaveSettings(ctx, "saml", settings(model.SAMLEncryptionOptional)); err != nil {
		t.Fatal(err)
	}
	if saved()[model.SAMLKeyEncCert] == first[model.SAMLKeyEncCert] {
		t.Error("kept a keypair sealed under another secret key")
	}
}

func TestDecryptSAMLAssertion_Padding(t *testing.T) {
	a := etree.NewElement("saml:Assertion")
	for _, o := range []encOpts{
		{dataAlg: xmlencAES128CBC, keyAlg: xmlencOAEPMGF1P},
		{dataAlg: xmlencAES256CBC, keyAlg: xmlencOAEP},
	} {
		ea := encryptSAMLElement(t, a, o)
		got, err := decryptSAMLAssertion(ea, spEncKey())
		if err != nil || got.Tag != "Assertion" {
			t.Errorf("%s: %v, %v", o.dataAlg, got, err)
		}
	}
}
