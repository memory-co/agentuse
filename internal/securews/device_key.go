package securews

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

type Credentials struct {
	ServerFingerprint string
	PrivateKey        []byte `json:"-"`
}

const MaxDeviceKeyText = 4096

// GenerateDeviceKey returns the OpenSSH private key body and the fingerprint
// of its public key. Only the fingerprint is needed after the key is handed out.
func GenerateDeviceKey() (string, string, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		return "", "", err
	}
	hash, err := publicKeyHash(public)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(block.Bytes), hash, nil
}

func ImportDeviceKey(body string) (*Credentials, error) {
	if len(body) > MaxDeviceKeyText {
		return nil, fmt.Errorf("device private key is too large")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.Join(strings.Fields(body), ""))
	if err != nil {
		return nil, fmt.Errorf("enter the Ed25519 OpenSSH private key body")
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: raw})
	key, err := ssh.ParseRawPrivateKey(block)
	if err != nil {
		return nil, fmt.Errorf("invalid or encrypted OpenSSH private key")
	}
	private, ok := key.(*ed25519.PrivateKey)
	if !ok || len(*private) != ed25519.PrivateKeySize || !ed25519.NewKeyFromSeed(private.Seed()).Equal(*private) {
		return nil, fmt.Errorf("valid Ed25519 OpenSSH private key required")
	}
	der, err := x509.MarshalPKCS8PrivateKey(*private)
	if err != nil {
		return nil, err
	}
	return &Credentials{PrivateKey: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})}, nil
}

func publicKeyHash(public ed25519.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(der)
	return hex.EncodeToString(hash[:]), nil
}

// Separate enrollment from authentication. Both proofs are scoped to one
// connection, protocol and Server. Inner TLS also binds the proof to its session.
func proofBytes(policy Policy, kind string) []byte {
	return append(signedBytes("agentuse-client-"+kind+"/v1", policy), policy.binding...)
}

func signedProof(policy Policy, auth Authentication) []byte {
	if auth.Type != "enroll" {
		return proofBytes(policy, auth.Type)
	}
	fields, _ := json.Marshal([]any{auth.Hostname, auth.Enrollment})
	return append(proofBytes(policy, "enroll-node"), fields...)
}
func (c *Credentials) proof(policy Policy, auth Authentication) (Authentication, error) {
	key, err := privateKey(c.PrivateKey)
	if err != nil {
		return Authentication{}, err
	}
	signature, err := key.Sign(rand.Reader, signedProof(policy, auth), crypto.Hash(0))
	if err != nil {
		return Authentication{}, err
	}
	auth.PublicKey = key.Public().(ed25519.PublicKey)
	auth.Signature = signature
	return auth, nil
}

func (c *Credentials) EnrollmentProof(policy Policy, hostname string, info Enrollment) (Authentication, error) {
	return c.proof(policy, Authentication{Type: "enroll", Hostname: hostname, Enrollment: info})
}

func (c *Credentials) Proof(policy Policy) (Authentication, error) {
	return c.proof(policy, Authentication{Type: "authenticate"})
}

// The returned fingerprint must match a registration on the Server.
func verify(policy Policy, auth Authentication, kind string) (string, error) {
	if auth.Type != kind || len(auth.PublicKey) != ed25519.PublicKeySize || !ed25519.Verify(auth.PublicKey, signedProof(policy, auth), auth.Signature) {
		return "", ErrCredential
	}
	return publicKeyHash(auth.PublicKey)
}

func VerifyEnrollment(policy Policy, auth Authentication) (string, error) {
	return verify(policy, auth, "enroll")
}

func VerifyProof(policy Policy, auth Authentication) (string, error) {
	return verify(policy, auth, "authenticate")
}

// PublicKeyHash returns the enrollment fingerprint of an installed credential.
func (c *Credentials) PublicKeyHash() (string, error) {
	key, err := privateKey(c.PrivateKey)
	if err != nil {
		return "", err
	}
	pub, ok := key.Public().(ed25519.PublicKey)
	if !ok {
		return "", ErrCredential
	}
	return publicKeyHash(pub)
}
