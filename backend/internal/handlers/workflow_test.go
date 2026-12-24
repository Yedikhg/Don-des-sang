package handlers

import (
	"bytes"
	"encoding/json"
	"github.com/gofiber/fiber/v2"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"
	"urgence-sang/internal/auth"
	"urgence-sang/internal/config"
	"urgence-sang/internal/database"
	"urgence-sang/internal/models"
)

func fixtureAlert(t *testing.T, hospital string, units int) string {
	t.Helper()
	var id string
	if err := database.DB.QueryRow(`INSERT INTO alerts(hospital_id,blood_type,quantity_units,latitude,longitude) VALUES($1,'O+',$2,-1.67,29.22) RETURNING id`, hospital, units).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func fixtureDonor(t *testing.T) string {
	t.Helper()
	id := deploymentUser(t, "donor")
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='O-',latitude=-1.67,longitude=29.22 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	return id
}
func fixtureRequest(t *testing.T, app *fiber.App, user string, role models.Role, method, path string, body any, expected int) []byte {
	t.Helper()
	token, err := auth.GenerateToken(user, "fixture@example.invalid", role)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != expected {
		t.Fatalf("%s %s status=%d want=%d body=%s", method, path, res.StatusCode, expected, data)
	}
	return data
}
func TestDonorCannotAcceptTwoActiveAlerts(t *testing.T) {
	deploymentDB(t)
	d := fixtureDonor(t)
	h := deploymentUser(t, "hospital")
	a, b := fixtureAlert(t, h, 2), fixtureAlert(t, h, 2)
	app := fiber.New()
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), NewDonorHandler().RespondToAlert)
	donorResponseRequest(t, app, d, a, true, 200)
	donorResponseRequest(t, app, d, b, true, 409)
	donorResponseRequest(t, app, d, a, false, 200)
	donorResponseRequest(t, app, d, b, true, 200)
}
func TestDonorCannotAcceptUnavailableOrOutOfRadius(t *testing.T) {
	deploymentDB(t)
	d := fixtureDonor(t)
	h := deploymentUser(t, "hospital")
	a := fixtureAlert(t, h, 2)
	app := fiber.New()
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), NewDonorHandler().RespondToAlert)
	if _, err := database.DB.Exec(`UPDATE users SET status='unavailable' WHERE id=$1`, d); err != nil {
		t.Fatal(err)
	}
	donorResponseRequest(t, app, d, a, true, 409)
	if _, err := database.DB.Exec(`UPDATE users SET status='available',longitude=31 WHERE id=$1`, d); err != nil {
		t.Fatal(err)
	}
	donorResponseRequest(t, app, d, a, true, 403)
}
func TestHospitalCannotCompleteBeforeTarget(t *testing.T) {
	deploymentDB(t)
	config.App.DemoMode = true
	h := deploymentUser(t, "hospital")
	a := fixtureAlert(t, h, 2)
	app := fiber.New()
	app.Patch("/alerts/:id/complete", auth.RequireAuth, auth.RequireRole(models.RoleHospital), NewHospitalHandler().CompleteAlert)
	fixtureRequest(t, app, h, models.RoleHospital, http.MethodPatch, "/alerts/"+a+"/complete", nil, 409)
}
func TestDonorCannotOverrideBusyDuringParticipation(t *testing.T) {
	deploymentDB(t)
	d := fixtureDonor(t)
	h := deploymentUser(t, "hospital")
	a := fixtureAlert(t, h, 2)
	app := fiber.New()
	dh := NewDonorHandler()
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), dh.RespondToAlert)
	app.Patch("/status", auth.RequireAuth, auth.RequireRole(models.RoleDonor), dh.UpdateStatus)
	donorResponseRequest(t, app, d, a, true, 200)
	fixtureRequest(t, app, d, models.RoleDonor, http.MethodPatch, "/status", map[string]string{"status": "available"}, 409)
}

func TestActiveParticipationResumeAndCancellationRelease(t *testing.T) {
	deploymentDB(t)
	d := fixtureDonor(t)
	h := deploymentUser(t, "hospital")
	a := fixtureAlert(t, h, 1)
	app := fiber.New()
	dh := NewDonorHandler()
	hh := NewHospitalHandler()
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), dh.RespondToAlert)
	app.Get("/active", auth.RequireAuth, auth.RequireRole(models.RoleDonor), dh.ActiveResponse)
	app.Patch("/alerts/:id/cancel", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.CancelAlert)
	donorResponseRequest(t, app, d, a, true, 200)
	data := fixtureRequest(t, app, d, models.RoleDonor, http.MethodGet, "/active", nil, 200)
	var result struct {
		Data struct {
			AlertID          string `json:"alert_id"`
			ConfirmationCode string `json:"confirmation_code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &result); err != nil || result.Data.AlertID != a || len(result.Data.ConfirmationCode) != 8 {
		t.Fatalf("invalid active response %s", data)
	}
	other := fixtureDonor(t)
	data = fixtureRequest(t, app, other, models.RoleDonor, http.MethodGet, "/active", nil, 200)
	if string(data) != `{"data":null,"success":true}` && string(data) != `{"success":true,"data":null}` {
		t.Fatalf("unexpected cross-user response %s", data)
	}
	donorResponseRequest(t, app, other, a, true, 409)
	fixtureRequest(t, app, h, models.RoleHospital, http.MethodPatch, "/alerts/"+a+"/cancel", map[string]string{"reason": "Fixture"}, 200)
	var status string
	if err := database.DB.QueryRow(`SELECT status FROM users WHERE id=$1`, d).Scan(&status); err != nil || status != "available" {
		t.Fatalf("status=%s error=%v", status, err)
	}
	data = fixtureRequest(t, app, d, models.RoleDonor, http.MethodGet, "/active", nil, 200)
	if !bytes.Contains(data, []byte(`"data":null`)) {
		t.Fatalf("closed alert still active: %s", data)
	}
}

func TestHospitalReviewRequiresPrivateLicenseAndRevocationClosesAlerts(t *testing.T) {
	deploymentDB(t)
	config.App.DemoMode = true
	hospital := deploymentUser(t, "hospital")
	admin := deploymentUser(t, "admin")
	donor := fixtureDonor(t)
	var id string
	if err := database.DB.QueryRow(`INSERT INTO hospital_verifications(user_id,hospital_name) VALUES($1,'Synthetic hospital') RETURNING id`, hospital).Scan(&id); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	ah := NewAdminHandler()
	dh := NewDonorHandler()
	hh := NewHospitalHandler()
	app.Patch("/hospitals/:id/review", auth.RequireAuth, auth.RequireRole(models.RoleAdmin), ah.ReviewHospital)
	app.Get("/hospitals", auth.RequireAuth, auth.RequireRole(models.RoleAdmin), ah.Hospitals)
	app.Get("/verification", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.Verification)
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), dh.RespondToAlert)
	payload := map[string]string{"decision": "approved"}
	fixtureRequest(t, app, hospital, models.RoleHospital, http.MethodPatch, "/hospitals/"+id+"/review", payload, 403)
	fixtureRequest(t, app, admin, models.RoleAdmin, http.MethodPatch, "/hospitals/"+id+"/review", payload, 409)
	if _, err := database.DB.Exec(`INSERT INTO uploaded_files(owner_id,bucket,stored_name,content_type,data) VALUES($1,'licenses','synthetic-fixture.pdf','application/pdf','fake')`, hospital); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec(`UPDATE hospital_verifications SET license_url='https://api.example.invalid/api/v1/files/licenses/synthetic-fixture.pdf' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	fixtureRequest(t, app, admin, models.RoleAdmin, http.MethodPatch, "/hospitals/"+id+"/review", payload, 200)
	data := fixtureRequest(t, app, hospital, models.RoleHospital, http.MethodGet, "/verification", nil, 200)
	if !bytes.Contains(data, []byte(`"verification_status":"approved"`)) {
		t.Fatalf("unexpected approval %s", data)
	}
	a := fixtureAlert(t, hospital, 2)
	donorResponseRequest(t, app, donor, a, true, 200)
	fixtureRequest(t, app, admin, models.RoleAdmin, http.MethodPatch, "/hospitals/"+id+"/review", map[string]string{"decision": "revoked"}, 400)
	fixtureRequest(t, app, admin, models.RoleAdmin, http.MethodPatch, "/hospitals/"+id+"/review", map[string]string{"decision": "revoked", "reason": "Synthetic review"}, 200)
	var state, available string
	if err := database.DB.QueryRow(`SELECT status FROM alerts WHERE id=$1`, a).Scan(&state); err != nil || state != "cancelled" {
		t.Fatalf("alert status=%s error=%v", state, err)
	}
	if err := database.DB.QueryRow(`SELECT status FROM users WHERE id=$1`, donor).Scan(&available); err != nil || available != "available" {
		t.Fatalf("donor status=%s error=%v", available, err)
	}
	var count int
	if err := database.DB.QueryRow(`SELECT COUNT(*) FROM hospital_review_events WHERE verification_id=$1`, id).Scan(&count); err != nil || count != 2 {
		t.Fatalf("event count=%d error=%v", count, err)
	}
	data = fixtureRequest(t, app, hospital, models.RoleHospital, http.MethodGet, "/verification", nil, 200)
	if !bytes.Contains(data, []byte(`"verification_status":"revoked"`)) {
		t.Fatalf("unexpected revocation %s", data)
	}
}

func TestRevokedHospitalResubmissionDoesNotBypassReview(t *testing.T) {
	deploymentDB(t)
	config.App.DemoMode = true
	hospital := deploymentUser(t, "hospital")
	if _, err := database.DB.Exec(`INSERT INTO hospital_verifications(user_id,hospital_name,verification_status,reviewed_at) VALUES($1,'Synthetic hospital','revoked',NOW())`, hospital); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	hh := NewHospitalHandler()
	app.Get("/verification", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.Verification)
	app.Post("/resubmit", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.ResubmitVerification)
	app.Post("/alerts", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.CreateAlert)
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	header := textproto.MIMEHeader{"Content-Disposition": {`form-data; name="license"; filename="fixture.pdf"`}, "Content-Type": {"application/pdf"}}
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("%PDF-1.4\nSynthetic document only\n"))
	_ = writer.Close()
	req := httptest.NewRequest("POST", "/resubmit", &form)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+deploymentToken(t, hospital))
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("resubmission status=%d", res.StatusCode)
	}
	data := fixtureRequest(t, app, hospital, models.RoleHospital, "GET", "/verification", nil, 200)
	if !bytes.Contains(data, []byte(`"verification_status":"pending"`)) || !bytes.Contains(data, []byte(`"can_create_alert":false`)) {
		t.Fatalf("revoked hospital regained authorization: %s", data)
	}
	fixtureRequest(t, app, hospital, models.RoleHospital, "POST", "/alerts", nil, 403)
}
func TestAlertVideoAndHistoricalLocationArePrivate(t *testing.T) {
	deploymentDB(t)
	owner := deploymentUser(t, "hospital")
	otherHospital := deploymentUser(t, "hospital")
	donor := fixtureDonor(t)
	incompatible := fixtureDonor(t)
	if _, err := database.DB.Exec(`UPDATE users SET blood_type='A+' WHERE id=$1`, incompatible); err != nil {
		t.Fatal(err)
	}
	a := fixtureAlert(t, owner, 2)
	name := "private-workflow.webm"
	if _, err := database.DB.Exec(`INSERT INTO uploaded_files(owner_id,bucket,stored_name,content_type,data) VALUES($1,'alert-videos',$2,'video/webm','synthetic')`, owner, name); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec(`UPDATE alerts SET video_url=$1 WHERE id=$2`, "https://api.example.invalid/api/v1/files/alert-videos/"+name, a); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	file := NewFileHandler()
	dh := NewDonorHandler()
	hh := NewHospitalHandler()
	app.Get("/video/:name", auth.RequireAuth, file.Video)
	app.Post("/respond", auth.RequireAuth, auth.RequireRole(models.RoleDonor), dh.RespondToAlert)
	app.Get("/alert/:id/status", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.AlertStatus)
	app.Patch("/alert/:id/cancel", auth.RequireAuth, auth.RequireRole(models.RoleHospital), hh.CancelAlert)
	req := httptest.NewRequest("GET", "/video/"+name, nil)
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("anonymous video read permitted")
	}
	// File response is raw bytes; authorize by expected status only.
	fixtureRequest(t, app, owner, models.RoleHospital, "GET", "/video/"+name, nil, 200)
	fixtureRequest(t, app, otherHospital, models.RoleHospital, "GET", "/video/"+name, nil, 403)
	fixtureRequest(t, app, incompatible, models.RoleDonor, "GET", "/video/"+name, nil, 403)
	fixtureRequest(t, app, donor, models.RoleDonor, "GET", "/video/"+name, nil, 200)
	donorResponseRequest(t, app, donor, a, true, 200)
	data := fixtureRequest(t, app, owner, models.RoleHospital, "GET", "/alert/"+a+"/status", nil, 200)
	if !bytes.Contains(data, []byte(`"latitude":-1.67`)) {
		t.Fatalf("active location unavailable: %s", data)
	}
	fixtureRequest(t, app, owner, models.RoleHospital, "PATCH", "/alert/"+a+"/cancel", map[string]string{"reason": "Fixture"}, 200)
	data = fixtureRequest(t, app, owner, models.RoleHospital, "GET", "/alert/"+a+"/status", nil, 200)
	if !bytes.Contains(data, []byte(`"latitude":null`)) || !bytes.Contains(data, []byte(`"eta_minutes":null`)) {
		t.Fatalf("historical location was not masked: %s", data)
	}
	fixtureRequest(t, app, donor, models.RoleDonor, "GET", "/video/"+name, nil, 403)
}
