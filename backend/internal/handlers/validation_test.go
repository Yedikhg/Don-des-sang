package handlers

import (
	"bytes"
	"encoding/json"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"net/http/httptest"
	"strings"
	"testing"
	"urgence-sang/internal/config"
)

func TestRegistrationRejectsInvalidInputBeforeDB(t *testing.T) {
	config.App = &config.Config{}
	app := fiber.New()
	app.Use(recover.New())
	app.Post("/register", NewAuthHandler().Register)
	for _, tc := range []struct {
		k string
		v interface{}
	}{{"email", "not-an-email"}, {"password", "short"}, {"password", strings.Repeat("x", 73)}, {"blood_type", "Z+"}, {"latitude", 91}, {"longitude", 181}} {
		payload := map[string]interface{}{"email": "fixture@example.invalid", "password": "fixture-password", "role": "donor", "blood_type": "O-", "latitude": -1.67, "longitude": 29.22}
		payload[tc.k] = tc.v
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest("POST", "/register", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Errorf("invalid %s status=%d want=400", tc.k, res.StatusCode)
		}
	}
}
