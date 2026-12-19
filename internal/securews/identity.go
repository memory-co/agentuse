// Package securews implements the authenticated device channel independently of
// business services. Device revocation and execution authorization live above it.
package securews

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"time"
)

type Identity struct {
	CA          []byte `json:"ca"`
	CAKey       []byte `json:"ca_key"`
	Certificate []byte `json:"certificate"`
	PrivateKey  []byte `json:"private_key"`
}

func serial() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
}

func keyPair() (ed25519.PublicKey, []byte, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pub, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func privateKey(raw []byte) (crypto.Signer, error) {
	block, rest := pem.Decode(raw)
	if block == nil || len(rest) != 0 || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("invalid private key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	signer, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("Ed25519 key required")
	}
	return signer, nil
}

func Certificate(raw []byte) (*x509.Certificate, error) {
	b, rest := pem.Decode(raw)
	if b == nil || b.Type != "CERTIFICATE" || len(rest) != 0 {
		return nil, fmt.Errorf("invalid certificate")
	}
	return x509.ParseCertificate(b.Bytes)
}

func Roots(ca []byte) (*x509.CertPool, error) {
	cert, err := Certificate(ca)
	if err != nil || !cert.IsCA {
		return nil, fmt.Errorf("invalid Server trust root")
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return roots, nil
}

func ServerID(ca []byte) string {
	sum := sha256.Sum256(ca)
	return hex.EncodeToString(sum[:])
}

func NewIdentity(now time.Time) (*Identity, error) {
	pub, key, err := keyPair()
	if err != nil {
		return nil, err
	}
	caKey, err := privateKey(key)
	if err != nil {
		return nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, err
	}
	ca := &x509.Certificate{SerialNumber: sn, Subject: pkix.Name{CommonName: "AgentUse server authority"}, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(10, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, caKey)
	if err != nil {
		return nil, err
	}
	id := &Identity{CA: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), CAKey: key}
	if err = id.renewServer(now); err != nil {
		return nil, err
	}
	return id, nil
}

func (id *Identity) renewServer(now time.Time) error {
	ca, err := Certificate(id.CA)
	if err != nil {
		return err
	}
	key, err := privateKey(id.CAKey)
	if err != nil {
		return err
	}
	pub, raw, err := keyPair()
	if err != nil {
		return err
	}
	sn, err := serial()
	if err != nil {
		return err
	}
	cert := &x509.Certificate{SerialNumber: sn, Subject: pkix.Name{CommonName: "AgentUse server transport"}, DNSNames: []string{"agentuse"}, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, ca, pub, key)
	if err != nil {
		return err
	}
	id.Certificate = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	id.PrivateKey = raw
	return nil
}

// ValidateAndRenewServer checks stored identity material and renews only the
// transport certificate near expiry. The original CA bytes and key are kept.
func (id *Identity) ValidateAndRenewServer(now time.Time) (bool, error) {
	ca, err := Certificate(id.CA)
	if err != nil {
		return false, err
	}
	key, err := privateKey(id.CAKey)
	if err != nil {
		return false, err
	}
	if !key.Public().(ed25519.PublicKey).Equal(ca.PublicKey) {
		return false, fmt.Errorf("Server CA key mismatch")
	}
	if err = ca.CheckSignatureFrom(ca); err != nil {
		return false, err
	}
	if !now.Before(ca.NotAfter) || now.Before(ca.NotBefore) {
		return false, fmt.Errorf("Server CA expired or not yet valid")
	}
	if _, err = tls.X509KeyPair(id.Certificate, id.PrivateKey); err != nil {
		return false, err
	}
	leaf, err := Certificate(id.Certificate)
	if err != nil {
		return false, err
	}
	if err = leaf.CheckSignatureFrom(ca); err != nil {
		return false, err
	}
	if !now.Before(leaf.NotAfter.Add(-30 * 24 * time.Hour)) {
		if err = id.renewServer(now); err != nil {
			return false, err
		}
		return true, nil
	}
	trust := x509.NewCertPool()
	trust.AddCert(ca)
	_, err = leaf.Verify(x509.VerifyOptions{Roots: trust, DNSName: "agentuse", CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return false, err
}
