// Package identity lets an app be sure that it talks to the same Lex server
// as when it signed in, before it sends anything that matters.
//
// The server has a key that never changes. A signed-in app learns its
// fingerprint, and then checks for the key in one of two ways:
//
//   - At a plain http address the app speaks TLS anyway, on the same port
//     (see Listen), and goes on only if the other side has the key. Nobody
//     in between can read along or pass the connection off as their own.
//   - At an https address a proxy usually holds the certificate, which the
//     app checks as always. Proof then shows that this Lex is behind it.
package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"

	"lex/internal/store"
)

// kvKey is where the key lives: in the database, like the sign-ins, so a
// restored backup keeps both and a new database has neither.
const kvKey = "identity"

// Identity is the server's key.
type Identity struct {
	key    *ecdsa.PrivateKey
	public []byte // SubjectPublicKeyInfo, DER
	config *tls.Config
}

// Load reads the server's key, and makes one the first time.
func Load(st *store.Store) (*Identity, error) {
	saved, err := st.KVOrAdd(kvKey, func() (string, error) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return "", err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		return base64.StdEncoding.EncodeToString(der), err
	})
	if err != nil {
		return nil, err
	}
	der, err := base64.StdEncoding.DecodeString(saved)
	if err != nil {
		return nil, fmt.Errorf("read the server's key: %w", err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("read the server's key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("read the server's key: not an ECDSA key")
	}
	return fromKey(key)
}

func fromKey(key *ecdsa.PrivateKey) (*Identity, error) {
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}
	// Apps compare the key and nothing else, so the rest only has to be valid.
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Lex"},
		NotBefore:    time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2120, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &Identity{key: key, public: public, config: &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"http/1.1"},
	}}, nil
}

// Fingerprint is what apps know the key by: the SHA-256 of its public half,
// in unpadded base64url.
func (id *Identity) Fingerprint() string {
	sum := sha256.Sum256(id.public)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// proofContext starts everything Proof signs, so that a signature asked for
// by a stranger can't be used for anything else, such as a TLS handshake.
const proofContext = "lex server proof v1\n"

// Proof is the answer to an app's challenge.
type Proof struct {
	Key       []byte `json:"key"`       // the public key (SubjectPublicKeyInfo, DER)
	Signature []byte `json:"signature"` // ECDSA with SHA-256 (ASN.1) over proofContext and the nonce
}

// Prove signs a nonce that the app has just made up.
func (id *Identity) Prove(nonce []byte) (Proof, error) {
	sum := sha256.Sum256(append([]byte(proofContext), nonce...))
	sig, err := ecdsa.SignASN1(rand.Reader, id.key, sum[:])
	return Proof{id.public, sig}, err
}
