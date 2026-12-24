// bootstrap-admin creates one new operator-controlled administrator, never updates an existing user.
// Run only from a trusted terminal against the intended dedicated database; credentials are environment variables.
package main

import (
	"context"
	"database/sql"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"log"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"
	"urgence-sang/internal/database"
)

func createAdmin(ctx context.Context, db *sql.DB, email, password string) error {
	email = strings.TrimSpace(email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 255 || len(password) < 16 || len(password) > 72 {
		return errors.New("provide a valid private admin email and password of 16–72 bytes")
	}
	var validSchema bool
	if err = db.QueryRowContext(ctx, `SELECT to_regclass('public.hospital_verifications') IS NOT NULL AND to_regclass('public.alert_responses') IS NOT NULL`).Scan(&validSchema); err != nil || !validSchema {
		return errors.New("expected initialized Urgence-Sang database")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return errors.New("could not hash password")
	}
	res, err := db.ExecContext(ctx, `INSERT INTO users(email,password_hash,role,first_name,last_name) VALUES($1,$2,'admin','Administration','Urgence-Sang') ON CONFLICT(email) DO NOTHING`, email, string(hash))
	if err != nil {
		return errors.New("administrator could not be created")
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return errors.New("account already exists or could not be created; existing account unchanged")
	}
	return nil
}
func main() {
	dsn := os.Getenv("DATABASE_URL")
	u, err := url.Parse(dsn)
	if err != nil {
		log.Fatal("Dedicated DATABASE_URL required")
	}
	name := strings.TrimPrefix(u.Path, "/")
	if _, err = database.NamedURL(dsn, name); err != nil || os.Getenv("BOOTSTRAP_ADMIN_CONFIRM") != name {
		log.Fatal("Confirm the dedicated database name explicitly")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal("Database unavailable")
	}
	defer db.Close()
	if err = createAdmin(ctx, db, os.Getenv("BOOTSTRAP_ADMIN_EMAIL"), os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	log.Println("New administrator account created; no password printed")
}
