// Translated from app/key.py.

// Package key has the RSA keys of the port: the key file of the instance and the
// keys of actors.
package key

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
)

// pemString gives the PEM text of a block. pycryptodome writes no final newline.
func pemString(blockType string, der []byte) string {
	text := pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
	return strings.TrimSuffix(string(text), "\n")
}

// BUG(port): the setup wizard calls GenerateKey when the owner answers y to overwrite an existing key. The key exists, so this returns an error and the wizard crashes.
func GenerateKey(keyPath string) error {
	if _, err := os.Stat(keyPath); err == nil {
		return fmt.Errorf("Key at %s already exists", keyPath)
	}
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	privkeyPEM := pemString("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(k))
	return os.WriteFile(keyPath, []byte(privkeyPEM), 0o666)
}

func GetPubkeyAsPEM(keyPath string) (string, error) {
	text, err := os.ReadFile(keyPath)
	if err != nil {
		return "", err
	}
	// pycryptodome also reads PKCS#8 and other formats. The port reads PKCS#1, the format
	// that GenerateKey writes (owner, #47).
	block, _ := pem.Decode(text)
	if block == nil {
		return "", errors.New("RSA key format is not supported")
	}
	k, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return "", err
	}
	return pemString("PUBLIC KEY", der), nil
}

// Key is the Key class of the original. The original also keeps the PEM text of both
// keys, but only to_dict reads it, so the port keeps the parsed keys only, and ToDict
// writes the PEM text of Pubkey (owner, #47).
type Key struct {
	Owner   string
	Privkey *rsa.PrivateKey
	Pubkey  *rsa.PublicKey
	ID      string
}

const DefaultKeySize = 2048

// NewKey makes a key. An empty id is the absent id of the original.
func NewKey(owner string, id string) *Key {
	return &Key{Owner: owner, ID: id}
}

func (k *Key) LoadPub(pubkeyPEM string) error {
	// pycryptodome also reads certificates and private keys. The port reads PKIX, which the
	// common servers publish, and PKCS#1 (owner, #47).
	block, _ := pem.Decode([]byte(pubkeyPEM))
	if block == nil {
		return errors.New("RSA key format is not supported")
	}
	var pub any
	var err error
	if block.Type == "RSA PUBLIC KEY" {
		pub, err = x509.ParsePKCS1PublicKey(block.Bytes)
	} else {
		pub, err = x509.ParsePKIXPublicKey(block.Bytes)
	}
	if err != nil {
		return err
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return errors.New("RSA key format is not supported")
	}
	k.Pubkey = rsaPub
	return nil
}

func (k *Key) Load(privkeyPEM string) error {
	// pycryptodome also reads PKCS#8 and other formats. The port reads PKCS#1 (owner, #47).
	block, _ := pem.Decode([]byte(privkeyPEM))
	if block == nil {
		return errors.New("RSA key format is not supported")
	}
	privkey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	k.Privkey = privkey
	return nil
}

func (k *Key) New() error {
	rsaKey, err := rsa.GenerateKey(rand.Reader, DefaultKeySize)
	if err != nil {
		return err
	}
	k.Privkey = rsaKey
	return nil
}

func (k *Key) KeyID() string {
	if k.ID != "" {
		return k.ID
	}
	return k.Owner + "#main-key"
}

// ToDict writes the PEM text of the public key. As in the original, Load and New set only
// the private key, so its public part gives the text then.
func (k *Key) ToDict() (map[string]any, error) {
	pub := k.Pubkey
	if pub == nil && k.Privkey != nil {
		pub = &k.Privkey.PublicKey
	}
	var pubkeyPEM any
	if pub != nil {
		der, err := x509.MarshalPKIXPublicKey(pub)
		if err != nil {
			return nil, err
		}
		pubkeyPEM = pemString("PUBLIC KEY", der)
	}
	return map[string]any{
		"id":           k.KeyID(),
		"owner":        k.Owner,
		"publicKeyPem": pubkeyPEM,
		"type":         "Key",
	}, nil
}

// FromDict is the class method from_dict of the original.
func FromDict(data map[string]any) (*Key, error) {
	owner, ownerOK := data["owner"].(string)
	id, idOK := data["id"].(string)
	pubkeyPEM, pubkeyOK := data["publicKeyPem"].(string)
	// TODO(port): a value that is not a string passes in the original until its first use. Is "bad key data" correct for it?
	if !ownerOK || !idOK || !pubkeyOK {
		return nil, fmt.Errorf("bad key data %v", data)
	}
	k := NewKey(owner, id)
	if err := k.LoadPub(pubkeyPEM); err != nil {
		return nil, err
	}
	return k, nil
}

func (k *Key) ToMagicKey() (string, error) {
	if k.Privkey == nil {
		return "", errors.New("'NoneType' object has no attribute 'n'")
	}
	mod := base64.URLEncoding.EncodeToString(k.Privkey.N.Bytes())
	pubexp := base64.URLEncoding.EncodeToString(big.NewInt(int64(k.Privkey.E)).Bytes())
	return "data:application/magic-public-key,RSA." + mod + "." + pubexp, nil
}

// PORT STATUS: confidence=medium todos=1
