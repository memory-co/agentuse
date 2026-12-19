package securews

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestChannelEncryptionAndDevicePossession(t *testing.T) {
	for _, encryption := range []bool{true, false} {
		t.Run(map[bool]string{true: "inner-tls", false: "outer-wss"}[encryption], func(t *testing.T) {
			id, err := NewIdentity(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			token, hash, err := GenerateDeviceKey()
			if err != nil {
				t.Fatal(err)
			}
			credentials, err := ImportDeviceKey(token)
			if err != nil {
				t.Fatal(err)
			}
			credentials.ServerFingerprint = ServerID(id.CA)
			errors := make(chan error, 1)
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := websocket.Accept(w, r, nil)
				if err != nil {
					errors <- err
					return
				}
				defer ws.CloseNow()
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer cancel()
				ch, policy, err := Accept(ctx, ws, id, encryption)
				if err != nil {
					errors <- err
					return
				}
				var proof Authentication
				if err = ch.Read(ctx, &proof); err != nil {
					errors <- err
					return
				}
				got, err := VerifyProof(policy, proof)
				if err != nil {
					errors <- err
					return
				}
				if got != hash {
					t.Error("wrong client identity")
				}
				if encryption && len(policy.binding) != 32 {
					t.Error("missing TLS session binding")
				}
				var value map[string]string
				if err = ch.Read(ctx, &value); err != nil {
					errors <- err
					return
				}
				errors <- ch.Write(ctx, value)
			})
			server := httptest.NewUnstartedServer(handler)
			if encryption {
				server.Start()
			} else {
				server.StartTLS()
			}
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client := server.Client()
			if encryption {
				client = &http.Client{}
			}
			ch, p, err := ConnectWithClient(ctx, server.URL, credentials, client)
			if err != nil {
				t.Fatal(err)
			}
			defer ch.Close()
			auth, err := credentials.Proof(p)
			if err != nil {
				t.Fatal(err)
			}
			if err = ch.Write(ctx, auth); err != nil {
				t.Fatal(err)
			}
			if err = ch.Write(ctx, map[string]string{"secret": "value"}); err != nil {
				t.Fatal(err)
			}
			var out map[string]string
			if err = ch.Read(ctx, &out); err != nil || out["secret"] != "value" {
				t.Fatal(out, err)
			}
			if err = <-errors; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProofScope(t *testing.T) {
	token, hash, err := GenerateDeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	c, err := ImportDeviceKey(token)
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{ClientNonce: randomNonce(), ServerNonce: randomNonce(), Connection: randomNonce(), ServerID: "A", Protocol: "execution", Encryption: true, binding: []byte("tls session")}
	proof, err := c.Proof(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := VerifyProof(p, proof); err != nil || got != hash {
		t.Fatal("valid proof rejected", err)
	}
	for _, change := range []func(*Policy){
		func(v *Policy) { v.Connection = randomNonce() },
		func(v *Policy) { v.ServerID = "B" },
		func(v *Policy) { v.Protocol = "proxy" },
		func(v *Policy) { v.binding = []byte("another session") },
		func(v *Policy) { v.Encryption = false },
	} {
		v := p
		change(&v)
		if _, err := VerifyProof(v, proof); err == nil {
			t.Fatal("accepted proof outside signed connection")
		}
	}
	proof.Type = "enroll"
	if _, err := VerifyEnrollment(p, proof); err == nil {
		t.Fatal("authentication proof used for enrollment")
	}
	proof.Type = "authenticate"
	proof.PublicKey = proof.PublicKey[:1]
	if _, err := VerifyProof(p, proof); err == nil {
		t.Fatal("malformed public key accepted")
	}
}

func TestServerRenewalPreservesPinnedIdentity(t *testing.T) {
	now := time.Now()
	id, err := NewIdentity(now)
	if err != nil {
		t.Fatal(err)
	}
	pin := ServerID(id.CA)
	changed, err := id.ValidateAndRenewServer(now.AddDate(1, 0, 0))
	if err != nil || !changed || ServerID(id.CA) != pin {
		t.Fatal("server renewal did not preserve trust", err)
	}
}

func TestEnrollmentCanLearnCAThroughVerifiedWSS(t *testing.T) {
	identity, err := NewIdentity(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ch, _, err := Accept(r.Context(), ws, identity, false)
		if err == nil {
			var unused Authentication
			_ = ch.Read(r.Context(), &unused)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	credentials := &Credentials{}
	channel, policy, err := connect(ctx, server.URL, credentials, server.Client(), true, "", executionEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	if policy.Encryption || credentials.ServerFingerprint != ServerID(identity.CA) {
		t.Fatal("verified WSS did not establish the Server CA")
	}
}
