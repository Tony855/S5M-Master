package agent

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestValidateRegistrationInput(t *testing.T) {
	code, secret, errText := ValidateRegistrationInput(" node-1 ", " token ")
	if code != "node-1" || secret != "token" || errText != "" {
		t.Fatalf("normalized values=(%q,%q,%q)", code, secret, errText)
	}
	if _, _, got := ValidateRegistrationInput("../bad", "token"); got != "机器码格式错误" {
		t.Fatalf("invalid machine code error=%q", got)
	}
	if _, _, got := ValidateRegistrationInput("__GLOBAL__", "token"); got != "机器码格式错误" {
		t.Fatalf("reserved global machine code error=%q", got)
	}
	if code, _, got := ValidateRegistrationInput("82841ad5d5f12345", "dedicated-token"); got != "" || code != "82841ad5d5f12345" {
		t.Fatalf("16-character machine code rejected: code=%q error=%q", code, got)
	}
}

func TestConstantTimeSecretEqual(t *testing.T) {
	if !ConstantTimeSecretEqual("secret", "secret") || ConstantTimeSecretEqual("secret", "other") {
		t.Fatal("secret comparison returned an unexpected result")
	}
}

func TestParseBearerTokenValidatesAgentIdentity(t *testing.T) {
	key := []byte("test-signing-key")
	claims := jwt.MapClaims{
		"sub": "node-1",
		"role": "agent",
		"ver": "credential-version",
		"exp": time.Now().Add(time.Minute).Unix(),
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseBearerToken("Bearer "+raw, key)
	if err != nil {
		t.Fatal(err)
	}
	if identity.MachineCode != "node-1" || identity.CredentialVersion != "credential-version" {
		t.Fatalf("identity=%+v", identity)
	}
}

func TestParseBearerTokenRejectsMissingOrWrongIdentity(t *testing.T) {
	if _, err := ParseBearerToken("", []byte("key")); err == nil {
		t.Fatal("missing bearer token was accepted")
	}
	key := []byte("test-signing-key")
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "node-1", "role": "admin", "ver": "v1", "exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseBearerToken("Bearer "+raw, key); err == nil {
		t.Fatal("non-Agent role was accepted")
	}
}

func TestParseBearerTokenRejectsReservedGlobalMachineCode(t *testing.T) {
	key := []byte("test-signing-key")
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "__GLOBAL__", "role": "agent", "ver": "credential-version",
		"exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseBearerToken("Bearer "+raw, key); err == nil {
		t.Fatal("reserved global machine code was accepted as an Agent identity")
	}
}

func TestValidateCredentialBindsDedicatedTokenVersion(t *testing.T) {
	token := "node-private-token"
	version := CredentialVersion(token)
	if !ValidateCredential(token, "legacy-global-token", version) {
		t.Fatal("valid dedicated token version was rejected")
	}
	if ValidateCredential(token, token, version) {
		t.Fatal("legacy global token was accepted as a dedicated credential")
	}
	if ValidateCredential(" ", "legacy", version) {
		t.Fatal("blank dedicated token was accepted")
	}
	if ValidateCredential(token, "legacy", "stale-version") {
		t.Fatal("stale credential version was accepted")
	}
}


func TestSignBearerTokenRoundTripsThroughIdentityParser(t *testing.T) {
	key := []byte("test-signing-key")
	raw, err := SignBearerToken("node-2", "private-token", key)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseBearerToken("Bearer "+raw, key)
	if err != nil {
		t.Fatal(err)
	}
	if identity.MachineCode != "node-2" || identity.CredentialVersion != CredentialVersion("private-token") {
		t.Fatalf("identity=%+v", identity)
	}
}
