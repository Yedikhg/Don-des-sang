package auth

import (
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
	"urgence-sang/internal/config"
	"urgence-sang/internal/models"
)

func TestJWTRejectsMissingOrWeakSecret(t *testing.T) {
	for _, secret := range []string{"", "short", "urgence-sang-super-secret-key-change-in-prod", "change-this-to-a-very-long-random-secret-key-minimum-32-chars"} {
		config.App = &config.Config{JWTSecret: secret, JWTExpiration: 1}
		if _, err := GenerateToken(uuid.NewString(), "test@example.invalid", models.RoleDonor); err == nil {
			t.Errorf("GenerateToken accepted missing or insecure secret")
		}
	}
}
func TestJWTRejectsInvalidClaimsAndAlgorithms(t *testing.T) {
	config.App = &config.Config{JWTSecret: strings.Repeat("A", 32), JWTExpiration: 1}
	id := uuid.NewString()
	valid, err := GenerateToken(id, "test@example.invalid", models.RoleDonor)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ValidateToken(valid); err != nil || got.UserID != id {
		t.Fatalf("valid token rejected: %v", err)
	}
	goodClaims := func() Claims {
		return Claims{UserID: id, Role: models.RoleDonor, RegisteredClaims: jwt.RegisteredClaims{Issuer: "urgence-sang", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}
	}
	for _, tc := range []struct {
		name   string
		method jwt.SigningMethod
		change func(*Claims)
	}{
		{"HS384", jwt.SigningMethodHS384, func(*Claims) {}},
		{"missing exp", jwt.SigningMethodHS256, func(c *Claims) { c.ExpiresAt = nil }},
		{"wrong issuer", jwt.SigningMethodHS256, func(c *Claims) { c.Issuer = "wrong" }},
		{"invalid user", jwt.SigningMethodHS256, func(c *Claims) { c.UserID = "invalid" }},
		{"invalid role", jwt.SigningMethodHS256, func(c *Claims) { c.Role = "superuser" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := goodClaims()
			tc.change(&claims)
			token, err := jwt.NewWithClaims(tc.method, &claims).SignedString([]byte(config.App.JWTSecret))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = ValidateToken(token); err == nil {
				t.Error("invalid token accepted")
			}
		})
	}
}
