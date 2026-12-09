package account

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"

	"isrvd/server/config"
)

// virtualAuthenticator 用 P-256 密钥对模拟一个可通过 go-webauthn 完整校验的认证器。
type virtualAuthenticator struct {
	key     *ecdsa.PrivateKey
	credID  []byte
	coseKey []byte
	counter uint32
}

func newVirtualAuthenticator(t *testing.T) *virtualAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credID := make([]byte, 32)
	if _, err := rand.Read(credID); err != nil {
		t.Fatal(err)
	}
	cose := webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{
			KeyType:   int64(webauthncose.EllipticKey),
			Algorithm: int64(webauthncose.AlgES256),
		},
		Curve:  int64(webauthncose.P256),
		XCoord: key.X.FillBytes(make([]byte, 32)),
		YCoord: key.Y.FillBytes(make([]byte, 32)),
	}
	encoded, err := cbor.Marshal(cose)
	if err != nil {
		t.Fatal(err)
	}
	return &virtualAuthenticator{key: key, credID: credID, coseKey: encoded, counter: 1}
}

func (a *virtualAuthenticator) rpIDHash() []byte {
	sum := sha256.Sum256([]byte("localhost"))
	return sum[:]
}

func (a *virtualAuthenticator) authData(flags byte, counter uint32) []byte {
	out := append([]byte{}, a.rpIDHash()...)
	out = append(out, flags)
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], counter)
	return append(out, count[:]...)
}

func (a *virtualAuthenticator) registrationBody(t *testing.T, challenge string) string {
	t.Helper()
	auth := a.authData(0x41, a.counter) // UP | AT
	aaguid := make([]byte, 16)
	var length [2]byte
	binary.BigEndian.PutUint16(length[:], uint16(len(a.credID)))
	auth = append(auth, aaguid...)
	auth = append(auth, length[:]...)
	auth = append(auth, a.credID...)
	auth = append(auth, a.coseKey...)
	attestation, err := cbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": auth,
	})
	if err != nil {
		t.Fatal(err)
	}
	clientData, err := json.Marshal(map[string]string{
		"type": "webauthn.create", "challenge": challenge, "origin": "https://localhost",
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(a.credID),
		"rawId": base64.RawURLEncoding.EncodeToString(a.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestation),
		},
		"clientExtensionResults": map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func (a *virtualAuthenticator) assertionBody(t *testing.T, challenge string) string {
	t.Helper()
	clientData, err := json.Marshal(map[string]string{
		"type": "webauthn.get", "challenge": challenge, "origin": "https://localhost",
	})
	if err != nil {
		t.Fatal(err)
	}
	clientHash := sha256.Sum256(clientData)
	a.counter++
	auth := a.authData(0x01, a.counter)
	signed := append(append([]byte{}, auth...), clientHash[:]...)
	digest := sha256.Sum256(signed)
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(a.credID),
		"rawId": base64.RawURLEncoding.EncodeToString(a.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(auth),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString([]byte("bob")),
		},
		"clientExtensionResults": map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func passkeySessionChallenge(t *testing.T, s *Service, sessionID string) string {
	t.Helper()
	s.passkeyStore.mu.Lock()
	defer s.passkeyStore.mu.Unlock()
	session := s.passkeyStore.sessions[sessionID]
	if session == nil {
		t.Fatal("session disappeared")
	}
	return session.Data.Challenge
}

func passkeyRequest(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
}

func TestPasskeyFullRegistrationAndLogin(t *testing.T) {
	s := initPasskeyConfig(t)
	auth := newVirtualAuthenticator(t)

	begin, err := s.PasskeyRegistrationBegin("bob", "My Key")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PasskeyRegistrationFinish(passkeyRequest(auth.registrationBody(t, passkeySessionChallenge(t, s, begin.SessionID))), "bob", begin.SessionID); err != nil {
		t.Fatalf("registration finish = %v", err)
	}
	credID := base64.RawURLEncoding.EncodeToString(auth.credID)
	list, err := s.PasskeyCredentialList("bob")
	if err != nil || len(list) != 1 || list[0].IDBase64 != credID || list[0].DisplayName != "My Key" {
		t.Fatalf("registered credentials = %+v (%v)", list, err)
	}
	if got := s.credIndex[credID]; got != "bob" {
		t.Fatalf("credential index = %q", got)
	}

	named, err := s.PasskeyLoginBegin("bob")
	if err != nil {
		t.Fatal(err)
	}
	response, err := s.PasskeyLoginFinish(passkeyRequest(auth.assertionBody(t, passkeySessionChallenge(t, s, named.SessionID))), named.SessionID)
	if err != nil || response == nil {
		t.Fatalf("named login = %+v (%v)", response, err)
	}
	discoverable, err := s.PasskeyLoginBegin("")
	if err != nil {
		t.Fatal(err)
	}
	response, err = s.PasskeyLoginFinish(passkeyRequest(auth.assertionBody(t, passkeySessionChallenge(t, s, discoverable.SessionID))), discoverable.SessionID)
	if err != nil || response == nil {
		t.Fatalf("discoverable login = %+v (%v)", response, err)
	}
	if credentials := config.Current().Members["bob"].Passkeys; len(credentials) != 1 || credentials[0].SignCount < 2 {
		t.Fatalf("credential state after login = %+v", credentials)
	}
}

func TestPasskeyFlowEdgeBranches(t *testing.T) {
	s := initPasskeyConfig(t)
	auth := newVirtualAuthenticator(t)
	credID := base64.RawURLEncoding.EncodeToString(auth.credID)

	// An empty display name is derived from the credential ID.
	begin, err := s.PasskeyRegistrationBegin("bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PasskeyRegistrationFinish(passkeyRequest(auth.registrationBody(t, passkeySessionChallenge(t, s, begin.SessionID))), "bob", begin.SessionID); err != nil {
		t.Fatalf("default display name registration = %v", err)
	}
	list, err := s.PasskeyCredentialList("bob")
	if err != nil || len(list) != 1 || !strings.HasPrefix(list[0].DisplayName, "Passkey #") {
		t.Fatalf("default display name = %+v (%v)", list, err)
	}

	// Registering the same authenticator twice is rejected.
	begin, err = s.PasskeyRegistrationBegin("bob", "duplicate")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PasskeyRegistrationFinish(passkeyRequest(auth.registrationBody(t, passkeySessionChallenge(t, s, begin.SessionID))), "bob", begin.SessionID); err == nil || !strings.Contains(err.Error(), "该凭证已注册") {
		t.Fatalf("duplicate registration = %v", err)
	}

	// A discoverable assertion without a matching credential index is rejected.
	delete(s.credIndex, credID)
	discoverable, err := s.PasskeyLoginBegin("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PasskeyLoginFinish(passkeyRequest(auth.assertionBody(t, passkeySessionChallenge(t, s, discoverable.SessionID))), discoverable.SessionID); err == nil || !strings.Contains(err.Error(), "验证失败") {
		t.Fatalf("unknown discoverable credential = %v", err)
	}
	s.credIndex[credID] = "bob"

	// A reused sign counter is detected as a cloned authenticator.
	named, err := s.PasskeyLoginBegin("bob")
	if err != nil {
		t.Fatal(err)
	}
	auth.counter = s.signCounts[credID] - 1
	if _, err := s.PasskeyLoginFinish(passkeyRequest(auth.assertionBody(t, passkeySessionChallenge(t, s, named.SessionID))), named.SessionID); err == nil || !strings.Contains(err.Error(), "可能被克隆") {
		t.Fatalf("cloned assertion = %v", err)
	}

	// Session limits protect all three Begin entry points.
	store := newPasskeySessionStore()
	t.Cleanup(store.Stop)
	for i := 0; i < passkeySessionMaxSize; i++ {
		if err := store.save(fmt.Sprintf("id-%d", i), &passkeySession{ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	full := newPasskeyService()
	t.Cleanup(full.passkeyStore.Stop)
	full.passkeyStore.sessions = store.sessions
	full.initPasskey()
	if _, err := full.PasskeyRegistrationBegin("bob", ""); err == nil || !strings.Contains(err.Error(), "会话过多") {
		t.Fatalf("registration with full store = %v", err)
	}
	if _, err := full.PasskeyLoginBegin("bob"); err == nil || !strings.Contains(err.Error(), "会话过多") {
		t.Fatalf("named login with full store = %v", err)
	}
	if _, err := full.PasskeyLoginBegin(""); err == nil || !strings.Contains(err.Error(), "会话过多") {
		t.Fatalf("discoverable login with full store = %v", err)
	}
}
