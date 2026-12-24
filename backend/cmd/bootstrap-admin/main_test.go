package main

import (
	"context"
	"database/sql"
	"golang.org/x/crypto/bcrypt"
	"net/url"
	"os"
	"testing"
	"time"
	"urgence-sang/internal/database"
)

func TestBootstrapOnlyCreatesNewAdmin(t *testing.T) {
	base := os.Getenv("DATABASE_TEST_URL")
	if base == "" {
		t.Skip("Disposable PostGIS required")
	}
	u, e := url.Parse(base)
	if e != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		t.Fatal("Local disposable database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dsn, e := database.Initialize(ctx, base, "urgence_sang_admin_ci")
	if e != nil {
		t.Fatal(e)
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = createAdmin(ctx, db, "synthetic-admin@example.invalid", "weak"); e == nil {
		t.Fatal("weak password accepted")
	}
	if e = createAdmin(ctx, db, "synthetic-admin@example.invalid", "fixture-password-long-123"); e != nil {
		t.Fatal(e)
	}
	if e = createAdmin(ctx, db, "synthetic-admin@example.invalid", "different-password-long"); e == nil {
		t.Fatal("overwrote account")
	}
	var role, hash string
	if e = db.QueryRow(`SELECT role,password_hash FROM users WHERE email='synthetic-admin@example.invalid'`).Scan(&role, &hash); e != nil || role != "admin" || bcrypt.CompareHashAndPassword([]byte(hash), []byte("fixture-password-long-123")) != nil {
		t.Fatal("administrator missing or altered")
	}
}
