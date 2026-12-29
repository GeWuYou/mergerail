package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestPasskeyRPDerivationChallengesAndGuards(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	svc, err := NewService(ctx, st, Options{
		AdminToken:     "admin-secret",
		PublicURL:      "https://mergerail.example.com",
		TrustedOrigins: []string{"https://console.example.com"},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	if !svc.PasskeyEnabled() {
		t.Fatal("expected passkey enabled by default")
	}
	if svc.PasskeyAvailable(ctx) {
		t.Fatal("expected PasskeyAvailable=false before any passkey exists")
	}

	// RP derivation uses PublicURL hostname and merges TrustedOrigins.
	req := httptest.NewRequest(http.MethodPost, "https://mergerail.example.com/api/v1/auth/passkeys/login/begin", nil)
	req.Header.Set("Origin", "https://mergerail.example.com")
	rpID, origins, err := svc.resolveWebAuthnRP(req)
	if err != nil {
		t.Fatalf("resolveWebAuthnRP: %v", err)
	}
	if rpID != "mergerail.example.com" {
		t.Fatalf("expected rpID=mergerail.example.com, got %q", rpID)
	}
	if len(origins) < 2 {
		t.Fatalf("expected merged PublicURL and TrustedOrigins, got %v", origins)
	}

	user, err := st.EnsureBreakGlassUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertNonInteractivePasskeyRegBlocked(ctx, t, svc, user, req)

	// Interactive user can begin registration and receives residentKey=required.
	webActor := Actor{UserID: user.ID, Username: user.Username, Role: RoleAdmin, AuthMethod: "jwt"}
	regID, regOpts, err := svc.BeginPasskeyRegistration(ctx, webActor, req)
	if err != nil || regID == "" {
		t.Fatalf("BeginPasskeyRegistration: id=%q err=%v", regID, err)
	}
	rawReg, _ := json.Marshal(regOpts)
	var regMap map[string]any
	if err := json.Unmarshal(rawReg, &regMap); err != nil {
		t.Fatal(err)
	}
	authSel, _ := regMap["authenticatorSelection"].(map[string]any)
	if authSel["residentKey"] != "required" {
		t.Fatalf("expected residentKey=required, got %+v", authSel)
	}

	// Challenge is strictly single-use: first Finish attempt consumes it even on invalid payload.
	if _, err := svc.FinishPasskeyRegistration(ctx, webActor, regID, "Laptop", []byte(`{}`)); err == nil {
		t.Fatal("expected invalid registration payload to fail")
	}
	if _, err := svc.FinishPasskeyRegistration(ctx, webActor, regID, "Laptop", []byte(`{}`)); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on replayed challenge, got %v", err)
	}

	// Login challenge generation and expiry.
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	loginID, loginOpts, err := svc.BeginPasskeyLogin(req)
	if err != nil || loginID == "" || loginOpts == nil {
		t.Fatalf("BeginPasskeyLogin: id=%q err=%v", loginID, err)
	}
	svc.now = func() time.Time { return now.Add(passkeyChallengeTTL + time.Second) }
	if _, err := svc.FinishPasskeyLogin(ctx, loginID, []byte(`{}`), "TestUA", "127.0.0.1"); !errors.Is(err, ErrPasskeyChallengeExpired) || !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected expired login challenge rejected with ErrPasskeyChallengeExpired/ErrUnauthorized, got %v", err)
	}

	// Once a passkey is persisted for an active user, PasskeyAvailable flips true.
	if _, err := st.CreatePasskey(ctx, domain.PasskeyCredential{
		UserID:       user.ID,
		Username:     user.Username,
		Name:         "Primary Key",
		CredentialID: "cred-1",
		PublicKey:    []byte{9, 8, 7},
	}); err != nil {
		t.Fatal(err)
	}
	if !svc.PasskeyAvailable(ctx) {
		t.Fatal("expected PasskeyAvailable=true after storing active user passkey")
	}
}

func assertNonInteractivePasskeyRegBlocked(ctx context.Context, t *testing.T, svc *Service, user domain.User, req *http.Request) {
	t.Helper()
	for _, blocked := range []Actor{
		{UserID: user.ID, Username: user.Username, Role: RoleAdmin, AuthMethod: "api_token"},
		{UserID: user.ID, Username: user.Username, Role: RoleViewer, AuthMethod: "jwt", SessionKind: "cli"},
		{UserID: user.ID, Username: user.Username, Role: RoleViewer, AuthMethod: "jwt", SessionKind: "mcp"},
	} {
		if _, _, err := svc.BeginPasskeyRegistration(ctx, blocked, req); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for %s/%s passkey registration begin, got %v", blocked.AuthMethod, blocked.SessionKind, err)
		}
		if _, err := svc.FinishPasskeyRegistration(ctx, blocked, "ch-1", "Key", []byte(`{}`)); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for %s/%s passkey registration finish, got %v", blocked.AuthMethod, blocked.SessionKind, err)
		}
	}
}

func encodeCOSEES256PublicKey(t *testing.T, pub *ecdsa.PublicKey) []byte {
	t.Helper()
	uncompressed, err := pub.Bytes()
	if err != nil || len(uncompressed) != 65 || uncompressed[0] != 0x04 {
		t.Fatalf("encode uncompressed P-256 public key: len=%d err=%v", len(uncompressed), err)
	}
	out := make([]byte, 0, 77)
	out = append(out, 0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20)
	out = append(out, uncompressed[1:33]...)
	out = append(out, 0x22, 0x58, 0x20)
	out = append(out, uncompressed[33:65]...)
	return out
}

func buildSignedPasskeyAssertion(
	t *testing.T,
	priv *ecdsa.PrivateKey,
	credID []byte,
	userHandle []byte,
	rpID, origin, challenge string,
	signCount uint32,
) []byte {
	t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientDataJSON: %v", err)
	}
	rpHash := sha256.Sum256([]byte(rpID))
	authData := make([]byte, 37)
	copy(authData[:32], rpHash[:])
	// Flags: UP (0x01) | UV (0x04) | BE (0x08) | BS (0x10)
	authData[32] = 0x1d
	binary.BigEndian.PutUint32(authData[33:37], signCount)

	clientHash := sha256.Sum256(clientData)
	signedPayload := append(append([]byte(nil), authData...), clientHash[:]...)
	digest := sha256.Sum256(signedPayload)
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}

	credIDB64 := base64.RawURLEncoding.EncodeToString(credID)
	payload, err := json.Marshal(map[string]any{
		"id":    credIDB64,
		"rawId": credIDB64,
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authData),
			"signature":         base64.RawURLEncoding.EncodeToString(sig),
			"userHandle":        base64.RawURLEncoding.EncodeToString(userHandle),
		},
	})
	if err != nil {
		t.Fatalf("marshal assertion: %v", err)
	}
	return payload
}

func beginTestPasskeyChallenge(t *testing.T, svc *Service, req *http.Request) (string, string) {
	t.Helper()
	challengeID, pubKeyObj, err := svc.BeginPasskeyLogin(req)
	if err != nil {
		t.Fatalf("BeginPasskeyLogin: %v", err)
	}
	raw, err := json.Marshal(pubKeyObj)
	if err != nil {
		t.Fatalf("marshal publicKey options: %v", err)
	}
	var parsed struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Challenge == "" {
		t.Fatalf("extract challenge from %s: err=%v", string(raw), err)
	}
	return challengeID, parsed.Challenge
}

func assertPasskeyLoginRejected(
	t *testing.T,
	svc *Service,
	req *http.Request,
	priv *ecdsa.PrivateKey,
	credID []byte,
	handles [][]byte,
	rpID, origin string,
	signCount uint32,
) {
	t.Helper()
	for _, h := range handles {
		chID, ch := beginTestPasskeyChallenge(t, svc, req)
		raw := buildSignedPasskeyAssertion(t, priv, credID, h, rpID, origin, ch, signCount)
		if _, err := svc.FinishPasskeyLogin(context.Background(), chID, raw, "TestUA", "127.0.0.1"); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for handle %q, got %v", string(h), err)
		}
	}
}

func setupPasskeyLoginTestEnv(t *testing.T) (*Service, *sqlite.Store, domain.User, *http.Request) {
	t.Helper()
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	const origin = "https://mergerail.example.com"
	svc, err := NewService(ctx, st, Options{
		AdminToken: "admin-secret",
		PublicURL:  origin,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	user, err := st.CreateUser(ctx, domain.User{
		Username:    "alice",
		DisplayName: "Alice",
		Role:        string(RoleAdmin),
		Source:      "gitea_oauth",
		ExternalID:  "1",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, origin+"/api/v1/auth/passkeys/login/begin", nil)
	req.Header.Set("Origin", origin)
	return svc, st, user, req
}

func TestPasskeyLoginLegacyUserHandleSelfHealAndPinning(t *testing.T) {
	ctx := context.Background()
	svc, st, user, req := setupPasskeyLoginTestEnv(t)
	const rpID = "mergerail.example.com"
	const origin = "https://mergerail.example.com"

	// Pre-013 legacy credential: empty UserHandle in DB, authenticator presents "mr:uid:1".
	legacyKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey legacy: %v", err)
	}
	legacyCredID := []byte("legacy-cred-id-0123456789")
	legacyCredIDStr := base64.RawURLEncoding.EncodeToString(legacyCredID)
	if _, err := st.CreatePasskey(ctx, domain.PasskeyCredential{
		UserID:          user.ID,
		UserHandle:      "",
		Username:        user.Username,
		Name:            "Legacy Key",
		CredentialID:    legacyCredIDStr,
		PublicKey:       encodeCOSEES256PublicKey(t, &legacyKey.PublicKey),
		AttestationType: "none",
		BackupEligible:  true,
		BackupState:     true,
	}); err != nil {
		t.Fatalf("CreatePasskey legacy: %v", err)
	}

	// Reject malformed / non-numeric handles while unpinned.
	assertPasskeyLoginRejected(t, svc, req, legacyKey, legacyCredID, [][]byte{
		[]byte("mr:uid:0"),
		[]byte("mr:uid:other-uuid"),
		[]byte("arbitrary"),
	}, rpID, origin, 1)

	// Valid pre-013 legacy handle succeeds and pins user_handle = "mr:uid:1".
	chID, ch := beginTestPasskeyChallenge(t, svc, req)
	raw := buildSignedPasskeyAssertion(t, legacyKey, legacyCredID, []byte("mr:uid:1"), rpID, origin, ch, 1)
	pair, err := svc.FinishPasskeyLogin(ctx, chID, raw, "TestUA", "127.0.0.1")
	if err != nil {
		t.Fatalf("FinishPasskeyLogin legacy self-heal failed: %v", err)
	}
	if pair.Actor.UserID != user.ID || pair.AccessToken == "" {
		t.Fatalf("unexpected token pair: %+v", pair)
	}
	stored, err := st.GetPasskeyByCredentialID(ctx, legacyCredIDStr)
	if err != nil || stored == nil || stored.UserHandle != "mr:uid:1" {
		t.Fatalf("expected pinned user_handle=mr:uid:1, got %+v err=%v", stored, err)
	}

	// Once pinned, same handle still works while any other handle is rejected.
	chID, ch = beginTestPasskeyChallenge(t, svc, req)
	raw = buildSignedPasskeyAssertion(t, legacyKey, legacyCredID, []byte("mr:uid:1"), rpID, origin, ch, 2)
	if _, err := svc.FinishPasskeyLogin(ctx, chID, raw, "TestUA", "127.0.0.1"); err != nil {
		t.Fatalf("FinishPasskeyLogin repeat with pinned handle failed: %v", err)
	}
	assertPasskeyLoginRejected(t, svc, req, legacyKey, legacyCredID, [][]byte{
		[]byte("mr:uid:2"),
		passkeyUserHandle(user.ID),
	}, rpID, origin, 3)
}

func TestPasskeyLoginModernPinnedHandleRejectsLegacy(t *testing.T) {
	ctx := context.Background()
	svc, st, user, req := setupPasskeyLoginTestEnv(t)
	const rpID = "mergerail.example.com"
	const origin = "https://mergerail.example.com"

	modernKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey modern: %v", err)
	}
	modernCredID := []byte("modern-cred-id-9876543210")
	modernCredIDStr := base64.RawURLEncoding.EncodeToString(modernCredID)
	if _, err := st.CreatePasskey(ctx, domain.PasskeyCredential{
		UserID:          user.ID,
		UserHandle:      string(passkeyUserHandle(user.ID)),
		Username:        user.Username,
		Name:            "Modern Key",
		CredentialID:    modernCredIDStr,
		PublicKey:       encodeCOSEES256PublicKey(t, &modernKey.PublicKey),
		AttestationType: "none",
		BackupEligible:  true,
		BackupState:     true,
	}); err != nil {
		t.Fatalf("CreatePasskey modern: %v", err)
	}

	assertPasskeyLoginRejected(t, svc, req, modernKey, modernCredID, [][]byte{[]byte("mr:uid:1")}, rpID, origin, 1)
	chID, ch := beginTestPasskeyChallenge(t, svc, req)
	raw := buildSignedPasskeyAssertion(t, modernKey, modernCredID, passkeyUserHandle(user.ID), rpID, origin, ch, 1)
	if _, err := svc.FinishPasskeyLogin(ctx, chID, raw, "TestUA", "127.0.0.1"); err != nil {
		t.Fatalf("expected modern credential with UUIDv7 handle to succeed, got %v", err)
	}
}
