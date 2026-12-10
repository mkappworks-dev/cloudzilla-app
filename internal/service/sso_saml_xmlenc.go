package service

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha1" // OAEP's default digest and MGF hash
	_ "crypto/sha256"
	_ "crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/beevik/etree"
)

const (
	xmlencNS   = "http://www.w3.org/2001/04/xmlenc#"
	xmlenc11NS = "http://www.w3.org/2009/xmlenc11#"
	xmldsigNS  = "http://www.w3.org/2000/09/xmldsig#"

	xmlencAES128GCM = xmlenc11NS + "aes128-gcm"
	xmlencAES256GCM = xmlenc11NS + "aes256-gcm"
	xmlencAES128CBC = xmlencNS + "aes128-cbc"
	xmlencAES256CBC = xmlencNS + "aes256-cbc"
	xmlencOAEPMGF1P = xmlencNS + "rsa-oaep-mgf1p"
	xmlencOAEP      = xmlenc11NS + "rsa-oaep"
	xmlencElement   = xmlencNS + "Element"
)

// samlDataCiphers are the block encryption algorithms accepted for the
// assertion, in the order SP metadata offers them. Anything else, 3DES among
// them, is refused.
var samlDataCiphers = []struct {
	alg    string
	keyLen int
	gcm    bool
}{
	{xmlencAES256GCM, 32, true},
	{xmlencAES128GCM, 16, true},
	{xmlencAES256CBC, 32, false},
	{xmlencAES128CBC, 16, false},
}

// samlKeyTransports are offered in metadata after the data ciphers. RSA 1.5 is
// refused: its padding check is a Bleichenbacher oracle.
var samlKeyTransports = []string{xmlencOAEP, xmlencOAEPMGF1P}

var samlDigests = map[string]crypto.Hash{
	xmldsigNS + "sha1":                              crypto.SHA1,
	"http://www.w3.org/2001/04/xmlenc#sha256":       crypto.SHA256,
	"http://www.w3.org/2001/04/xmldsig-more#sha384": crypto.SHA384,
	"http://www.w3.org/2001/04/xmlenc#sha512":       crypto.SHA512,
}

var samlMGFs = map[string]crypto.Hash{
	xmlenc11NS + "mgf1sha1":   crypto.SHA1,
	xmlenc11NS + "mgf1sha256": crypto.SHA256,
	xmlenc11NS + "mgf1sha384": crypto.SHA384,
	xmlenc11NS + "mgf1sha512": crypto.SHA512,
}

// errSAMLDecrypt is the one error every decryption failure surfaces as, so a
// caller can't tell a bad key from bad padding from a bad tag.
var errSAMLDecrypt = errors.New("saml encrypted assertion could not be decrypted")

// maxSAMLEncryptedKeys bounds the RSA decryptions one response can cost.
const maxSAMLEncryptedKeys = 4

// samlEncryptedDataCipher reports whether ea's data cipher is CBC, which the
// caller may decrypt only inside a verified Response, and refuses one not accepted.
func samlEncryptedDataCipher(ea *etree.Element) (cbc bool, err error) {
	_, keyLen, gcm, err := samlEncryptedData(ea)
	return keyLen > 0 && !gcm, err
}

func samlEncryptedData(ea *etree.Element) (ed *etree.Element, keyLen int, gcm bool, err error) {
	ed, err = samlOneChild(ea, xmlencNS, "EncryptedData")
	if err != nil {
		return nil, 0, false, err
	}
	if t := ed.SelectAttrValue("Type", xmlencElement); t != xmlencElement {
		return nil, 0, false, fmt.Errorf("EncryptedData Type %q is not Element", t)
	}
	em, err := samlOneChild(ed, xmlencNS, "EncryptionMethod")
	if err != nil {
		return nil, 0, false, err
	}
	alg := em.SelectAttrValue("Algorithm", "")
	for _, c := range samlDataCiphers {
		if c.alg == alg {
			return ed, c.keyLen, c.gcm, nil
		}
	}
	return nil, 0, false, fmt.Errorf("data encryption algorithm %q is not accepted", alg)
}

// decryptSAMLAssertion returns the element ea encrypts, parsed but not yet
// placed in a document; its prefixes resolve once the caller puts it where ea was.
// The caller has already refused CBC outside a verified Response.
func decryptSAMLAssertion(ea *etree.Element, key *rsa.PrivateKey) (*etree.Element, error) {
	ed, keyLen, gcm, err := samlEncryptedData(ea)
	if err != nil {
		return nil, err
	}

	cek, err := samlContentKey(ea, ed, key, keyLen)
	if err != nil {
		return nil, err
	}
	data, err := samlCipherValue(ed)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	var plain []byte
	if gcm {
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		if len(data) < aead.NonceSize()+aead.Overhead() {
			return nil, errors.New("GCM ciphertext too short")
		}
		plain, err = aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], nil)
		if err != nil {
			return nil, errors.New("GCM authentication failed")
		}
	} else {
		if len(data) < 2*aes.BlockSize || len(data)%aes.BlockSize != 0 {
			return nil, errors.New("CBC ciphertext length")
		}
		plain = make([]byte, len(data)-aes.BlockSize)
		cipher.NewCBCDecrypter(block, data[:aes.BlockSize]).CryptBlocks(plain, data[aes.BlockSize:])
		// XML-Enc padding is ISO 10126: only the last byte is defined.
		pad := int(plain[len(plain)-1])
		if pad < 1 || pad > aes.BlockSize {
			return nil, errors.New("CBC padding")
		}
		plain = plain[:len(plain)-pad]
	}
	return parseSAMLDecryptedElement(plain)
}

// samlContentKey unwraps the AES key from the first EncryptedKey that opens,
// looking in EncryptedData's KeyInfo and then beside EncryptedData. A key that
// fails to unwrap is replaced by a random one, so a failure to unwrap and a
// failure to decrypt the data take the same path (implicit rejection, as TLS
// does for RSA key exchange).
func samlContentKey(ea, ed *etree.Element, key *rsa.PrivateKey, keyLen int) ([]byte, error) {
	var candidates []*etree.Element
	ki, err := samlOptionalChild(ed, xmldsigNS, "KeyInfo")
	if err != nil {
		return nil, err
	}
	if ki != nil {
		candidates = append(candidates, samlChildren(ki, xmlencNS, "EncryptedKey")...)
	}
	candidates = append(candidates, samlChildren(ea, xmlencNS, "EncryptedKey")...)
	switch {
	case len(candidates) == 0:
		return nil, errors.New("no EncryptedKey")
	case len(candidates) > maxSAMLEncryptedKeys:
		return nil, errors.New("too many EncryptedKey elements")
	}
	for _, ek := range candidates {
		opts, err := samlOAEPOptions(ek)
		if err != nil {
			return nil, err
		}
		wrapped, err := samlCipherValue(ek)
		if err != nil {
			return nil, err
		}
		cek, err := key.Decrypt(nil, wrapped, opts)
		if err == nil && len(cek) == keyLen {
			return cek, nil
		}
	}
	cek := make([]byte, keyLen)
	if _, err := rand.Read(cek); err != nil {
		return nil, err
	}
	return cek, nil
}

// samlOAEPOptions reads an EncryptedKey's RSA-OAEP parameters. For
// rsa-oaep-mgf1p MGF1 always uses SHA-1; xmlenc11#rsa-oaep names its MGF.
func samlOAEPOptions(ek *etree.Element) (*rsa.OAEPOptions, error) {
	em, err := samlOneChild(ek, xmlencNS, "EncryptionMethod")
	if err != nil {
		return nil, err
	}
	alg := em.SelectAttrValue("Algorithm", "")
	if alg != xmlencOAEPMGF1P && alg != xmlencOAEP {
		return nil, fmt.Errorf("key transport algorithm %q is not accepted", alg)
	}
	opts := &rsa.OAEPOptions{Hash: crypto.SHA1, MGFHash: crypto.SHA1}
	dm, err := samlOptionalChild(em, xmldsigNS, "DigestMethod")
	if err != nil {
		return nil, err
	}
	if dm != nil {
		h, ok := samlDigests[dm.SelectAttrValue("Algorithm", "")]
		if !ok {
			return nil, fmt.Errorf("OAEP digest %q is not accepted", dm.SelectAttrValue("Algorithm", ""))
		}
		opts.Hash = h
	}
	mgf, err := samlOptionalChild(em, xmlenc11NS, "MGF")
	if err != nil {
		return nil, err
	}
	if mgf != nil {
		if alg != xmlencOAEP {
			return nil, errors.New("rsa-oaep-mgf1p takes no MGF")
		}
		h, ok := samlMGFs[mgf.SelectAttrValue("Algorithm", "")]
		if !ok {
			return nil, fmt.Errorf("OAEP MGF %q is not accepted", mgf.SelectAttrValue("Algorithm", ""))
		}
		opts.MGFHash = h
	}
	p, err := samlOptionalChild(em, xmlencNS, "OAEPparams")
	if err != nil {
		return nil, err
	}
	if p != nil {
		label, err := base64.StdEncoding.DecodeString(stripSpace(p.Text()))
		if err != nil {
			return nil, errors.New("OAEPparams is not base64")
		}
		opts.Label = label
	}
	return opts, nil
}

func samlCipherValue(el *etree.Element) ([]byte, error) {
	cd, err := samlOneChild(el, xmlencNS, "CipherData")
	if err != nil {
		return nil, err
	}
	cv, err := samlOneChild(cd, xmlencNS, "CipherValue")
	if err != nil {
		return nil, err
	}
	out, err := base64.StdEncoding.DecodeString(stripSpace(cv.Text()))
	if err != nil {
		return nil, errors.New("CipherValue is not base64")
	}
	return out, nil
}

// parseSAMLDecryptedElement parses the plaintext, which must be one element.
// Its prefixes may be declared only on the Response, so they stay unresolved
// here; etree keeps them as written.
func parseSAMLDecryptedElement(plain []byte) (*etree.Element, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(plain); err != nil {
		return nil, errors.New("decrypted assertion is not XML")
	}
	var root *etree.Element
	for _, tok := range doc.Child {
		switch t := tok.(type) {
		case *etree.Element:
			if root != nil {
				return nil, errors.New("decrypted data holds more than one element")
			}
			root = t
		case *etree.CharData:
			if strings.TrimSpace(t.Data) != "" {
				return nil, errors.New("decrypted data holds text outside its element")
			}
		case *etree.ProcInst, *etree.Comment:
		default:
			return nil, errors.New("decrypted data holds a directive")
		}
	}
	if root == nil {
		return nil, errors.New("decrypted data holds no element")
	}
	doc.RemoveChild(root)
	return root, nil
}

// samlChildren returns el's child elements named local in namespace ns.
func samlChildren(el *etree.Element, ns, local string) []*etree.Element {
	var out []*etree.Element
	for _, c := range el.ChildElements() {
		if c.Tag == local && c.NamespaceURI() == ns {
			out = append(out, c)
		}
	}
	return out
}

// samlOptionalChild returns nil when el has no such child, and refuses two.
func samlOptionalChild(el *etree.Element, ns, local string) (*etree.Element, error) {
	cs := samlChildren(el, ns, local)
	if len(cs) > 1 {
		return nil, fmt.Errorf("more than one %s in %s", local, el.Tag)
	}
	if len(cs) == 0 {
		return nil, nil
	}
	return cs[0], nil
}

func samlOneChild(el *etree.Element, ns, local string) (*etree.Element, error) {
	cs := samlChildren(el, ns, local)
	if len(cs) != 1 {
		return nil, fmt.Errorf("want exactly one %s in %s, found %d", local, el.Tag, len(cs))
	}
	return cs[0], nil
}

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
}
