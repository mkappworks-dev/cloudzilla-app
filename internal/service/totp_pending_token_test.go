package service

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const pendingTestSecret = "pending-token-test-secret-32-bytes!!"

func TestParsePendingToken_AcceptsItsOwn(t *testing.T) {
	s := &TOTPService{}
	link := &OAuthLink{Provider: "google", ID: "g1", Email: "a@example.test"}
	tok, err := s.GeneratePendingToken(42, pendingTestSecret, link)
	if err != nil {
		t.Fatal(err)
	}
	userID, gotLink, err := s.ParsePendingToken(tok, pendingTestSecret)
	if err != nil || userID != 42 {
		t.Fatalf("ParsePendingToken = %d, %v; want 42, nil", userID, err)
	}
	if gotLink == nil || gotLink.UserID != 42 || gotLink.ID != "g1" {
		t.Errorf("link = %+v, want the pending link for user 42", gotLink)
	}
}

func TestParsePendingToken_RefusesASession(t *testing.T) {
	us := &UserService{cfg: config.AuthConfig{JWTSecret: pendingTestSecret, JWTExpiry: time.Hour}}
	session, err := us.generateJWT(&model.User{ID: 42, Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": 42, "exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString([]byte(pendingTestSecret))
	if err != nil {
		t.Fatal(err)
	}
	s := &TOTPService{}
	for name, tok := range map[string]string{"session": session, "untyped": legacy} {
		if _, _, err := s.ParsePendingToken(tok, pendingTestSecret); err == nil {
			t.Errorf("%s token: want an error", name)
		}
	}
}

func TestGenerateJWT_MarksSessions(t *testing.T) {
	us := &UserService{cfg: config.AuthConfig{JWTSecret: pendingTestSecret, JWTExpiry: time.Hour}}
	tok, err := us.generateJWT(&model.User{ID: 1, Username: "a"})
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (any, error) { return []byte(pendingTestSecret), nil }); err != nil {
		t.Fatal(err)
	}
	if claims["typ"] != model.TokenTypeSession {
		t.Errorf("typ = %v, want %q", claims["typ"], model.TokenTypeSession)
	}
}
