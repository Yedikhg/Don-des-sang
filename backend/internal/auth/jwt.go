package auth

import (
	"errors"
	"time"

	"urgence-sang/internal/config"
	"urgence-sang/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Claims struct {
	UserID string      `json:"user_id"`
	Email  string      `json:"email"`
	Role   models.Role `json:"role"`
	jwt.RegisteredClaims
}

func GenerateToken(userID, email string, role models.Role) (string, error) {
	if err := config.ValidateJWT(); err != nil {
		return "", err
	}
	if err := validateIdentity(userID, role); err != nil {
		return "", err
	}
	expiration := time.Now().Add(time.Duration(config.App.JWTExpiration) * time.Hour)
	claims := &Claims{
		UserID: userID,
		Email:  email,
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiration),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "urgence-sang",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(config.App.JWTSecret))
}

func ValidateToken(tokenStr string) (*Claims, error) {
	if err := config.ValidateJWT(); err != nil {
		return nil, err
	}
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(config.App.JWTSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("urgence-sang"), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("invalid token")
	}
	if err := validateIdentity(claims.UserID, claims.Role); err != nil {
		return nil, err
	}
	return claims, nil
}

func validateIdentity(id string, role models.Role) error {
	if _, err := uuid.Parse(id); err != nil {
		return errors.New("invalid token identity")
	}
	switch role {
	case models.RoleDonor, models.RoleHospital, models.RoleAdmin:
		return nil
	}
	return errors.New("invalid token role")
}
