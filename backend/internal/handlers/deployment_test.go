package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"urgence-sang/internal/auth"
	"urgence-sang/internal/config"
	"urgence-sang/internal/database"
	"urgence-sang/internal/models"
	"urgence-sang/internal/services"
	"urgence-sang/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func deploymentDB(t *testing.T) {
	t.Helper()
	base := os.Getenv("DATABASE_TEST_URL")
	if base == "" {
		t.Skip("DATABASE_TEST_URL is required for integration tests")
	}
	u, err := url.Parse(base)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		t.Fatal("tests require a local disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dsn, err := database.Initialize(ctx, base, "urgence_sang_handlers_ci")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Connect(dsn); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.DB.Close(); database.DB = nil })
	config.App = &config.Config{JWTSecret: "test-only-signing-key-not-for-production", JWTExpiration: 1, MaxUploadSize: 1024 * 1024}
	t.Setenv("PUBLIC_API_URL", "https://api.example.invalid")
}

func deploymentUser(t *testing.T, role string) string {
	t.Helper()
	var id string
	err := database.DB.QueryRow(`INSERT INTO users (email, password_hash, role) VALUES ($1, 'test-only', $2) RETURNING id`, uuid.New().String()+"@example.invalid", role).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func deploymentToken(t *testing.T, id string) string {
	t.Helper()
	token, err := auth.GenerateToken(id, "test@example.invalid", models.RoleHospital)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestPersistentFilesAndDocumentAccess(t *testing.T) {
	deploymentDB(t)
	owner := deploymentUser(t, "hospital")
	other := deploymentUser(t, "hospital")
	storage := services.NewStorageService()
	document := []byte("%PDF-1.4\nTEST DOCUMENT ONLY\n")
	path, err := storage.UploadFile(&utils.UploadedFile{StoredName: "license.pdf", ContentType: "application/pdf", Data: document}, "licenses", owner)
	if err != nil || path != "https://api.example.invalid/api/v1/files/licenses/license.pdf" {
		t.Fatalf("persistent upload failed: %v", err)
	}
	video := []byte("example-video-bytes")
	if _, err := storage.UploadFile(&utils.UploadedFile{StoredName: "video.webm", ContentType: "video/webm", Data: video}, "alert-videos", owner); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	h := NewFileHandler()
	app.Get("/api/v1/files/licenses/:name", auth.RequireAuth, h.License)
	app.Get("/api/v1/files/alert-videos/:name", auth.RequireAuth, h.Video)
	for _, tc := range []struct {
		token  string
		status int
	}{
		{"", http.StatusUnauthorized},
		{deploymentToken(t, other), http.StatusForbidden},
		{deploymentToken(t, owner), http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/files/licenses/license.pdf", nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tc.status {
			t.Fatalf("document access returned %d, want %d", res.StatusCode, tc.status)
		}
		if tc.status == http.StatusOK && (!bytes.Equal(data, document) || res.Header.Get("Cache-Control") != "private, no-store") {
			t.Fatal("stored document content or privacy headers were lost")
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/alert-videos/video.webm", nil)
	req.Header.Set("Range", "bytes=0-3")
	req.Header.Set("Authorization", "Bearer "+deploymentToken(t, owner))
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(data, video[:4]) {
		t.Fatalf("video byte-range playback failed: status=%d", res.StatusCode)
	}
}

func TestConfirmationCodeIsDataAndDonationIsCountedOnce(t *testing.T) {
	deploymentDB(t)
	hospital := deploymentUser(t, "hospital")
	donor := deploymentUser(t, "donor")
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='O-' WHERE id=$1`, donor); err != nil {
		t.Fatal(err)
	}
	var alert, response string
	if err := database.DB.QueryRow(`INSERT INTO alerts (hospital_id, blood_type) VALUES ($1, 'O+') RETURNING id`, hospital).Scan(&alert); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.QueryRow(`INSERT INTO alert_responses (alert_id, donor_id, status) VALUES ($1, $2, 'en_route') RETURNING id`, alert, donor).Scan(&response); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Post("/verify", auth.RequireAuth, NewHospitalHandler().VerifyDonor)
	token := deploymentToken(t, hospital)
	code := strings.ToUpper(strings.ReplaceAll(response, "-", "")[:8])
	for _, tc := range []struct {
		code   string
		status int
	}{
		{"x' OR true --", http.StatusNotFound},
		{code, http.StatusOK},
		{code, http.StatusNotFound},
	} {
		body, _ := json.Marshal(map[string]string{"alert_id": alert, "confirmation_code": tc.code})
		req := httptest.NewRequest(http.MethodPost, "/verify", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.status {
			t.Fatalf("verification returned %d, want %d", res.StatusCode, tc.status)
		}
	}
	var count int
	if err := database.DB.QueryRow("SELECT donation_count FROM users WHERE id = $1", donor).Scan(&count); err != nil || count != 1 {
		t.Fatalf("donation count=%d err=%v", count, err)
	}
}

func donorResponseRequest(t *testing.T, app *fiber.App, donor, alert string, accept bool, expected int) {
	t.Helper()
	token, err := auth.GenerateToken(donor, "fixture@example.invalid", models.RoleDonor)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]interface{}{"alert_id": alert, "accept": accept})
	req := httptest.NewRequest(http.MethodPost, "/respond", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != expected {
		t.Fatalf("respond status=%d want=%d body=%s", res.StatusCode, expected, data)
	}
}

func TestResponseRejectsIncompatibleAndExpiredAlerts(t *testing.T) {
	deploymentDB(t)
	donor := deploymentUser(t, "donor")
	hospital := deploymentUser(t, "hospital")
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='A+' WHERE id=$1`, donor); err != nil {
		t.Fatal(err)
	}
	var incompatible, expired string
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type) VALUES ($1,'O+') RETURNING id`, hospital).Scan(&incompatible); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type,expires_at) VALUES ($1,'A+',NOW()-interval '1 minute') RETURNING id`, hospital).Scan(&expired); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), NewDonorHandler().RespondToAlert)
	donorResponseRequest(t, app, donor, incompatible, true, http.StatusForbidden)
	donorResponseRequest(t, app, donor, expired, true, http.StatusBadRequest)
	var count int
	if err := database.DB.QueryRow(`SELECT COUNT(*) FROM alert_responses WHERE donor_id=$1`, donor).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected response count=%d err=%v", count, err)
	}
}

func TestResponseTransitionsAreIdempotent(t *testing.T) {
	deploymentDB(t)
	donor := deploymentUser(t, "donor")
	hospital := deploymentUser(t, "hospital")
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='O-' WHERE id=$1`, donor); err != nil {
		t.Fatal(err)
	}
	var alert string
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type) VALUES($1,'O+') RETURNING id`, hospital).Scan(&alert); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec(`INSERT INTO impact_logs(alert_id) VALUES($1)`, alert); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), NewDonorHandler().RespondToAlert)
	donorResponseRequest(t, app, donor, alert, true, http.StatusOK)
	donorResponseRequest(t, app, donor, alert, true, http.StatusOK)
	var count int
	if err := database.DB.QueryRow(`SELECT donors_responded FROM impact_logs WHERE alert_id=$1`, alert).Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	donorResponseRequest(t, app, donor, alert, false, http.StatusOK)
	if err := database.DB.QueryRow(`SELECT donors_responded FROM impact_logs WHERE alert_id=$1`, alert).Scan(&count); err != nil || count != 0 {
		t.Fatalf("count after decline=%d err=%v", count, err)
	}
	var status string
	if err := database.DB.QueryRow(`SELECT status FROM users WHERE id=$1`, donor).Scan(&status); err != nil || status != "available" {
		t.Fatalf("donor status after decline=%s err=%v", status, err)
	}
	donorResponseRequest(t, app, donor, alert, true, http.StatusOK)
	if _, err := database.DB.Exec(`UPDATE alert_responses SET status='completed' WHERE donor_id=$1 AND alert_id=$2`, donor, alert); err != nil {
		t.Fatal(err)
	}
	donorResponseRequest(t, app, donor, alert, true, http.StatusConflict)
	if err := database.DB.QueryRow(`SELECT status FROM alert_responses WHERE donor_id=$1 AND alert_id=$2`, donor, alert).Scan(&status); err != nil || status != "completed" {
		t.Fatalf("completed response changed: %s %v", status, err)
	}
}

func TestHospitalAlertRequiresVerificationUnlessDemo(t *testing.T) {
	deploymentDB(t)
	hospital := deploymentUser(t, "hospital")
	if _, err := database.DB.Exec(`INSERT INTO hospital_verifications(user_id,hospital_name,is_verified) VALUES($1,'Fixture',false)`, hospital); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Post("/alerts", auth.RequireAuth, auth.RequireRole(models.RoleHospital), NewHospitalHandler().CreateAlert)
	body := strings.NewReader("blood_type=O%2B&quantity_units=1")
	req := httptest.NewRequest(http.MethodPost, "/alerts", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+deploymentToken(t, hospital))
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unverified hospital alert status=%d, want 403", res.StatusCode)
	}
}

func TestDonorAlertExpiryIsReturnedAndEnforced(t *testing.T) {
	deploymentDB(t)
	donor := deploymentUser(t, "donor")
	hospital := deploymentUser(t, "hospital")
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='O-', latitude=-1.67,longitude=29.22 WHERE id=$1`, donor); err != nil {
		t.Fatal(err)
	}
	var active, expired string
	var expiry time.Time
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type,latitude,longitude,expires_at) VALUES($1,'O+',-1.67,29.22,NOW()+interval '15 minutes') RETURNING id,expires_at`, hospital).Scan(&active, &expiry); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type,latitude,longitude,expires_at) VALUES($1,'O+',-1.67,29.22,NOW()-interval '1 minute') RETURNING id`, hospital).Scan(&expired); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	h := NewDonorHandler()
	app.Get("/alerts/:id", auth.RequireAuth, auth.RequireRole(models.RoleDonor), h.GetAlert)
	app.Get("/nearby", auth.RequireAuth, auth.RequireRole(models.RoleDonor), h.NearbyAlerts)
	token, err := auth.GenerateToken(donor, "fixture@example.invalid", models.RoleDonor)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path       string
		status     int
		wantExpiry bool
	}{{"/alerts/" + active, 200, true}, {"/alerts/" + expired, 404, false}, {"/nearby", 200, true}} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tc.status {
			t.Fatalf("%s status=%d want=%d", tc.path, res.StatusCode, tc.status)
		}
		if tc.wantExpiry && !strings.Contains(string(data), "expires_at") {
			t.Fatalf("%s missing server expiry: %s", tc.path, data)
		}
	}
}

func TestConfirmationRollsBackWhenDonationCountCannotUpdate(t *testing.T) {
	deploymentDB(t)
	donor := deploymentUser(t, "donor")
	hospital := deploymentUser(t, "hospital")
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='O-' WHERE id=$1`, donor); err != nil {
		t.Fatal(err)
	}
	var alert string
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type) VALUES($1,'O+') RETURNING id`, hospital).Scan(&alert); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec(`INSERT INTO alert_responses(alert_id,donor_id,status) VALUES($1,$2,'en_route')`, alert, donor); err != nil {
		t.Fatal(err)
	}
	// Failure injection is scoped to this synthetic donor, on the disposable database only.
	if _, err := database.DB.Exec(`CREATE FUNCTION prevent_count_update() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.donation_count<>OLD.donation_count THEN RAISE EXCEPTION 'fixture failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER fixture_count_failure BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION prevent_count_update()`); err != nil {
		t.Fatal(err)
	}
	defer database.DB.Exec(`DROP TRIGGER IF EXISTS fixture_count_failure ON users; DROP FUNCTION IF EXISTS prevent_count_update()`)
	app := fiber.New()
	app.Post("/verify", auth.RequireAuth, NewHospitalHandler().VerifyDonor)
	body, _ := json.Marshal(map[string]string{"alert_id": alert, "donor_id": donor})
	req := httptest.NewRequest(http.MethodPost, "/verify", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+deploymentToken(t, hospital))
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 500 {
		t.Fatalf("failed count update returned %d, want 500", res.StatusCode)
	}
	var status string
	if err := database.DB.QueryRow(`SELECT status FROM alert_responses WHERE alert_id=$1 AND donor_id=$2`, alert, donor).Scan(&status); err != nil || status != "en_route" {
		t.Fatalf("transaction did not roll back: %s %v", status, err)
	}
}
