package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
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

type HospitalHandler struct {
	storage  *services.StorageService
	ai       *services.AIService
	firebase *services.FirebaseService
}

func NewHospitalHandler() *HospitalHandler {
	return &HospitalHandler{
		storage:  services.NewStorageService(),
		ai:       services.NewAIService(),
		firebase: services.NewFirebaseService(),
	}
}

// POST /api/v1/hospitals/alerts
func (h *HospitalHandler) CreateAlert(c *fiber.Ctx) error {
	hospitalID := auth.GetUserID(c)

	var verification string
	var reviewed bool
	err := database.DB.QueryRow(`SELECT verification_status,reviewed_at IS NOT NULL FROM hospital_verifications WHERE user_id=$1`, hospitalID).Scan(&verification, &reviewed)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 403, "Hospital registration required")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to verify hospital")
	}
	if !canCreateHospitalAlert(verification, reviewed) {
		return utils.ErrorResponse(c, 403, "Hospital not authorized to create an alert")
	}

	var lat, lng float64
	if err = database.DB.QueryRow("SELECT latitude, longitude FROM users WHERE id=$1 AND role='hospital'", hospitalID).Scan(&lat, &lng); err != nil || !validCoordinates(lat, lng) {
		return utils.ErrorResponse(c, 403, "Hospital profile or location unavailable")
	}

	bloodType := models.BloodType(c.FormValue("blood_type"))
	if len(models.GetCompatibleDonorTypes(bloodType)) == 0 {
		return utils.ErrorResponse(c, 400, "Invalid blood_type")
	}
	quantityUnits, parseErr := strconv.Atoi(c.FormValue("quantity_units", "1"))
	if parseErr != nil || quantityUnits < 1 || quantityUnits > 100 {
		return utils.ErrorResponse(c, 400, "quantity_units must be between 1 and 100")
	}

	message := strings.TrimSpace(c.FormValue("message"))
	if len([]rune(message)) > 500 {
		return utils.ErrorResponse(c, 400, "Alert message must contain at most 500 characters")
	}
	videoURL := ""
	videoFile, err := utils.ExtractVideoFile(c, "video", config.App.MaxUploadSize)
	if err == nil {
		videoURL, err = h.storage.UploadFile(videoFile, "alert-videos", hospitalID)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Unable to store the alert video")
		}
	} else if _, presentErr := c.FormFile("video"); presentErr == nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, err.Error())
	}

	expiresInHours, parseErr := strconv.Atoi(c.FormValue("expires_in_hours", "2"))
	if parseErr != nil || expiresInHours < 1 || expiresInHours > 24 {
		return utils.ErrorResponse(c, 400, "expires_in_hours must be between 1 and 24")
	}

	alertID := uuid.New().String()
	var expiresAt, createdAt time.Time
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()
	tx, err := database.DB.BeginTx(ctx, nil)
	if err != nil {
		return utils.ErrorResponse(c, 503, "Database unavailable")
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `SELECT verification_status,reviewed_at IS NOT NULL FROM hospital_verifications WHERE user_id=$1 FOR UPDATE`, hospitalID).Scan(&verification, &reviewed); err != nil || !canCreateHospitalAlert(verification, reviewed) {
		return utils.ErrorResponse(c, 403, "Hospital not authorized to create an alert")
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO alerts (id, hospital_id, blood_type, quantity_units, video_url, status, latitude, longitude, expires_at,message)
		VALUES ($1,$2,$3,$4,$5,'active',$6,$7, NOW() + $8 * interval '1 hour',$9) RETURNING expires_at,created_at`,
		alertID, hospitalID, string(bloodType), quantityUnits, videoURL, lat, lng, expiresInHours, message,
	).Scan(&expiresAt, &createdAt)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error creating alert: "+err.Error())
	}

	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to save alert")
	}
	compatibleTypes := models.GetCompatibleDonorTypes(bloodType)
	donors, _ := h.findNearbyDonors(lat, lng, compatibleTypes, 5000)

	matchedCount := 0
	notifiedCount := 0
	aiUsed := false

	if len(donors) > 0 {
		matchedCount = len(donors)
		aiReq := services.AIRequest{}
		aiReq.HospitalLoc.Lat = lat
		aiReq.HospitalLoc.Lng = lng
		for _, d := range donors {
			aiReq.Donors = append(aiReq.Donors, services.DonorForAI{
				ID: d.ID, Lat: d.Latitude, Lng: d.Longitude,
				History: d.DonationCount, BloodType: string(d.BloodType),
			})
		}
		rankedIDs, rankErr := h.ai.RankDonors(aiReq)
		aiUsed = rankErr == nil

		limit := 50
		if len(rankedIDs) < limit {
			limit = len(rankedIDs)
		}
		donorMap := make(map[string]models.User, len(donors))
		for _, d := range donors {
			donorMap[d.ID] = d
		}
		for _, id := range rankedIDs[:limit] {
			if donor, ok := donorMap[id]; ok && !config.App.DemoMode && config.App.FirebaseKey != "" && donor.FCMToken != "" {
				// Legacy FCM is not active in the public demo; count provider acceptance only.
				if err := h.firebase.SendToToken(
					donor.FCMToken,
					"🩸 Urgence — Don de Sang",
					fmt.Sprintf("Groupe %s requis. Vous êtes à proximité.", bloodType),
					map[string]string{"alert_id": alertID, "type": "blood_alert"},
				); err == nil {
					notifiedCount++
				}
			}
		}
	}

	// Log impact pour le jury et les statistiques
	_, _ = database.DB.Exec(`
		INSERT INTO impact_logs (id, alert_id, donors_in_radius, donors_notified, ai_ranking_used)
		VALUES (gen_random_uuid(), $1, $2, $3, $4)
		ON CONFLICT (alert_id) DO UPDATE
		SET donors_in_radius=$2, donors_notified=$3, ai_ranking_used=$4, updated_at=NOW()`,
		alertID, matchedCount, notifiedCount, aiUsed,
	)

	alert := models.Alert{
		ID: alertID, HospitalID: hospitalID,
		BloodType: bloodType, QuantityUnits: quantityUnits,
		VideoURL: videoURL, Message: message, Status: models.AlertStatusActive,
		Latitude: lat, Longitude: lng, MatchedDonors: matchedCount, ExpiresAt: expiresAt, CreatedAt: createdAt,
	}
	return utils.CreatedResponse(c, alert)
}

// GET /api/v1/hospitals/stats
func (h *HospitalHandler) Stats(c *fiber.Ctx) error {
	hospitalID := auth.GetUserID(c)

	var alertsThisMonth, activeAlerts, donorsInRadius, donorsNotified, donorsResponded, donorsArrived int
	err := database.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM alerts WHERE hospital_id=$1 AND created_at>=date_trunc('month',now())),(SELECT COUNT(*) FROM alerts WHERE hospital_id=$1 AND status='active' AND expires_at>NOW()),(SELECT COALESCE(SUM(il.donors_in_radius),0) FROM impact_logs il JOIN alerts a ON a.id=il.alert_id WHERE a.hospital_id=$1),(SELECT COALESCE(SUM(il.donors_notified),0) FROM impact_logs il JOIN alerts a ON a.id=il.alert_id WHERE a.hospital_id=$1),(SELECT COUNT(*) FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE a.hospital_id=$1 AND r.status IN ('accepted','en_route','completed')),(SELECT COUNT(*) FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE a.hospital_id=$1 AND r.status='completed')`, hospitalID).Scan(&alertsThisMonth, &activeAlerts, &donorsInRadius, &donorsNotified, &donorsResponded, &donorsArrived)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to read hospital statistics")
	}

	type SeriesRow struct {
		Day       string `json:"day"`
		Responses int    `json:"reponses"`
		Donations int    `json:"dons"`
	}
	series := []SeriesRow{}
	rows, err := database.DB.Query(`WITH days AS (SELECT generate_series(current_date-interval '6 days',current_date,interval '1 day')::date d) SELECT to_char(d,'Dy'),(SELECT COUNT(*) FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE a.hospital_id=$1 AND r.created_at::date=days.d AND r.status IN ('accepted','en_route','completed')),(SELECT COUNT(*) FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE a.hospital_id=$1 AND r.updated_at::date=days.d AND r.status='completed') FROM days ORDER BY d`, hospitalID)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to read hospital history")
	}
	defer rows.Close()
	for rows.Next() {
		var r SeriesRow
		if err = rows.Scan(&r.Day, &r.Responses, &r.Donations); err != nil {
			return utils.ErrorResponse(c, 500, "Unable to read hospital history")
		}
		series = append(series, r)
	}
	if rows.Err() != nil {
		return utils.ErrorResponse(c, 500, "Unable to read hospital history")
	}

	return utils.SuccessResponse(c, fiber.Map{
		"alerts_this_month": alertsThisMonth,
		"active_alerts":     activeAlerts,
		"donors_in_radius":  donorsInRadius,
		"donors_notified":   donorsNotified,
		"donors_responded":  donorsResponded,
		"donors_arrived":    donorsArrived,
		"series":            series,
	})
}

// GET /api/v1/hospitals/alerts
func (h *HospitalHandler) MyAlerts(c *fiber.Ctx) error {
	hospitalID := auth.GetUserID(c)
	// NOTE: Some managed Postgres poolers (e.g. transaction pooling) break prepared
	// statements used by parameterized queries in certain drivers, resulting in
	// errors like "unnamed prepared statement does not exist".
	// Since hospitalID comes from a validated JWT and must be a UUID, we safely
	// inline it after parsing to avoid prepared statements for this endpoint.
	if _, err := uuid.Parse(hospitalID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}
	rows, err := database.DB.Query(fmt.Sprintf(`
		SELECT id,blood_type,quantity_units,video_url,CASE WHEN status='active' AND expires_at<=NOW() THEN 'expired' ELSE status END,
		       latitude, longitude, created_at, completed_at, expires_at
		FROM alerts WHERE hospital_id = '%s'
		ORDER BY created_at DESC LIMIT 20`, hospitalID))
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error fetching alerts: "+err.Error())
	}
	defer rows.Close()

	alerts := []models.Alert{}
	for rows.Next() {
		var a models.Alert
		var videoURL sql.NullString
		var completedAt sql.NullTime
		err := rows.Scan(&a.ID, &a.BloodType, &a.QuantityUnits, &videoURL,
			&a.Status, &a.Latitude, &a.Longitude, &a.CreatedAt, &completedAt, &a.ExpiresAt, &a.Message)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error scanning alert: "+err.Error())
		}

		if videoURL.Valid {
			a.VideoURL = videoURL.String
		}
		if completedAt.Valid {
			a.CompletedAt = &completedAt.Time
		}

		a.HospitalID = hospitalID
		alerts = append(alerts, a)
	}
	return utils.SuccessResponse(c, alerts)
}

// GET /api/v1/hospitals/alerts/:id/status
func (h *HospitalHandler) AlertStatus(c *fiber.Ctx) error {
	alertID := c.Params("id")
	hospitalID := auth.GetUserID(c)
	if _, err := uuid.Parse(alertID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid alert id")
	}
	if _, err := uuid.Parse(hospitalID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}

	var alert models.Alert
	var videoURL sql.NullString
	err := database.DB.QueryRow(fmt.Sprintf(`
		SELECT id, hospital_id, blood_type, quantity_units, video_url,
		       CASE WHEN status='active' AND expires_at<=NOW() THEN 'expired' ELSE status END, latitude, longitude, created_at, expires_at,message
		FROM alerts WHERE id = '%s' AND hospital_id = '%s'`,
		alertID, hospitalID,
	)).Scan(&alert.ID, &alert.HospitalID, &alert.BloodType, &alert.QuantityUnits,
		&videoURL, &alert.Status, &alert.Latitude, &alert.Longitude, &alert.CreatedAt, &alert.ExpiresAt, &alert.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Alert not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error: "+err.Error())
	}

	if videoURL.Valid {
		alert.VideoURL = videoURL.String
	}

	_ = database.DB.QueryRow(fmt.Sprintf(
		"SELECT COUNT(*) FROM alert_responses WHERE alert_id = '%s' AND status IN ('accepted','en_route','completed')",
		alertID,
	)).Scan(&alert.RespondingDonors)

	type ResponseRow struct {
		DonorID    string                     `json:"donor_id"`
		DonorName  string                     `json:"donor_name"`
		BloodType  models.BloodType           `json:"blood_type"`
		Status     models.DonorResponseStatus `json:"status"`
		Latitude   *float64                   `json:"latitude"`
		Longitude  *float64                   `json:"longitude"`
		DistanceKm *float64                   `json:"distance_km"`
		ETAMinutes *int                       `json:"eta_minutes"`
	}
	responses := []ResponseRow{}
	rows, err := database.DB.Query(`SELECT ar.donor_id,u.first_name||' '||u.last_name,u.blood_type,CASE WHEN ar.status='accepted' THEN 'en_route' ELSE ar.status END,
  CASE WHEN ar.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW() THEN u.latitude ELSE NULL END,
  CASE WHEN ar.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW() THEN u.longitude ELSE NULL END,
  CASE WHEN ar.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW() THEN ST_DistanceSphere(ST_MakePoint(u.longitude,u.latitude),ST_MakePoint(a.longitude,a.latitude))/1000.0 ELSE NULL END
 FROM alert_responses ar JOIN users u ON u.id=ar.donor_id JOIN alerts a ON a.id=ar.alert_id WHERE ar.alert_id=$1 AND ar.status IN ('accepted','en_route','completed') ORDER BY ar.updated_at ASC`, alertID)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to read alert responses")
	}
	defer rows.Close()
	for rows.Next() {
		var r ResponseRow
		var bloodType sql.NullString
		if err = rows.Scan(&r.DonorID, &r.DonorName, &bloodType, &r.Status, &r.Latitude, &r.Longitude, &r.DistanceKm); err != nil {
			return utils.ErrorResponse(c, 500, "Unable to read response")
		}
		if bloodType.Valid {
			r.BloodType = models.BloodType(bloodType.String)
		}
		if r.DistanceKm != nil {
			distance := *r.DistanceKm
			speed := 22.0
			if distance > 5 {
				speed = 32
			}
			if distance > 15 {
				speed = 45
			}
			eta := int(4 + (distance/speed)*60)
			r.ETAMinutes = &eta
		}
		responses = append(responses, r)
	}
	if rows.Err() != nil {
		return utils.ErrorResponse(c, 500, "Unable to read alert responses")
	}
	return utils.SuccessResponse(c, fiber.Map{"alert": alert, "responses": responses})
}

// PATCH /api/v1/hospitals/alerts/:id/complete
func (h *HospitalHandler) CompleteAlert(c *fiber.Ctx) error { return h.closeAlert(c, "completed") }
func (h *HospitalHandler) CancelAlert(c *fiber.Ctx) error   { return h.closeAlert(c, "cancelled") }
func (h *HospitalHandler) closeAlert(c *fiber.Ctx, decision string) error {
	alertID, hospitalID := c.Params("id"), auth.GetUserID(c)
	if _, err := uuid.Parse(alertID); err != nil {
		return utils.ErrorResponse(c, 400, "Invalid alert id")
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if decision == "cancelled" && len(c.Body()) > 0 {
		if err := c.BodyParser(&body); err != nil {
			return utils.ErrorResponse(c, 400, "Invalid cancellation body")
		}
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if len(body.Reason) > 500 {
		return utils.ErrorResponse(c, 400, "Cancellation reason too long")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()
	tx, err := database.DB.BeginTx(ctx, nil)
	if err != nil {
		return utils.ErrorResponse(c, 503, "Database unavailable")
	}
	defer tx.Rollback()
	var status string
	var units int
	var unexpired bool
	err = tx.QueryRowContext(ctx, `SELECT status,quantity_units,expires_at>NOW() FROM alerts WHERE id=$1 AND hospital_id=$2 FOR UPDATE`, alertID, hospitalID).Scan(&status, &units, &unexpired)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Alert not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to read alert")
	}
	if status == decision {
		return utils.MessageResponse(c, "Alert already "+decision)
	}
	if status != "active" || !unexpired {
		return utils.ErrorResponse(c, 409, "Alert is no longer active")
	}
	if decision == "completed" {
		var completed int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_responses WHERE alert_id=$1 AND status='completed'`, alertID).Scan(&completed); err != nil {
			return utils.ErrorResponse(c, 500, "Unable to count confirmed donations")
		}
		if completed < units {
			return utils.ErrorResponse(c, 409, "Confirmed donation target has not been reached; cancel if appropriate")
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE alerts SET status=$1::varchar,completed_at=CASE WHEN $1::varchar='completed' THEN NOW() ELSE completed_at END,closed_at=NOW(),cancellation_reason=$2,updated_at=NOW() WHERE id=$3`, decision, body.Reason, alertID); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to close alert")
	}
	if err = releaseAvailableDonors(ctx, tx, alertID); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to release donors")
	}
	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to save closure")
	}
	return utils.MessageResponse(c, "Alert marked as "+decision)
}
func releaseAvailableDonors(ctx context.Context, tx *sql.Tx, alertID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE users u SET status='available',updated_at=NOW() WHERE u.status='busy' AND EXISTS(SELECT 1 FROM alert_responses r WHERE r.alert_id=$1 AND r.donor_id=u.id) AND NOT EXISTS(SELECT 1 FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE r.donor_id=u.id AND r.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW())`, alertID)
	return err
}
func canCreateHospitalAlert(status string, reviewed bool) bool {
	return status == "approved" || (status == "pending" && !reviewed && config.App.DemoMode)
}

// POST /api/v1/hospitals/verify-donor
func (h *HospitalHandler) VerifyDonor(c *fiber.Ctx) error {
	hospitalID := auth.GetUserID(c)
	var req models.VerifyDonorRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.DonorID == "" || req.AlertID == "" {
		if req.AlertID == "" {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "alert_id is required")
		}
		if req.DonorID == "" && req.ConfirmationCode == "" {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "donor_id or confirmation_code is required")
		}
	}
	if _, err := uuid.Parse(hospitalID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}
	if _, err := uuid.Parse(req.AlertID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid alert_id")
	}

	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()
	tx, err := database.DB.BeginTx(ctx, nil)
	if err != nil {
		return utils.ErrorResponse(c, 503, "Database temporarily unavailable")
	}
	defer tx.Rollback()
	var alertStatus models.AlertStatus
	var unexpired bool
	var recipient models.BloodType
	var needed int
	err = tx.QueryRowContext(ctx, `SELECT status,expires_at>NOW(),blood_type,quantity_units FROM alerts WHERE id=$1 AND hospital_id=$2 FOR UPDATE`, req.AlertID, hospitalID).Scan(&alertStatus, &unexpired, &recipient, &needed)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 403, "This alert does not belong to your hospital")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error checking alert ownership")
	}
	if alertStatus != models.AlertStatusActive || !unexpired {
		return utils.ErrorResponse(c, 400, "Alert is no longer active")
	}
	donorID := req.DonorID
	if donorID == "" && req.ConfirmationCode != "" {
		code := strings.ToLower(strings.TrimSpace(req.ConfirmationCode))
		if len(code) < 6 || len(code) > 32 {
			return utils.ErrorResponse(c, 400, "Invalid confirmation_code")
		}
		err = tx.QueryRowContext(ctx, `SELECT donor_id FROM alert_responses WHERE alert_id=$1 AND LEFT(REPLACE(id::text,'-',''),$2)=$3 ORDER BY updated_at DESC LIMIT 1`, req.AlertID, len(code), code).Scan(&donorID)
		if errors.Is(err, sql.ErrNoRows) {
			return utils.ErrorResponse(c, 404, "Invalid confirmation code for this alert")
		}
		if err != nil {
			return utils.ErrorResponse(c, 500, "Error resolving confirmation code")
		}
	}
	if _, err := uuid.Parse(donorID); err != nil {
		return utils.ErrorResponse(c, 400, "Invalid donor_id")
	}
	var donorType sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT blood_type FROM users WHERE id=$1 AND role='donor' FOR UPDATE`, donorID).Scan(&donorType)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Donor profile not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error checking donor profile")
	}
	compatible := false
	for _, bt := range models.BloodCompatibility[models.BloodType(donorType.String)] {
		if bt == recipient {
			compatible = true
			break
		}
	}
	if !compatible {
		return utils.ErrorResponse(c, 403, "This donor is not compatible with the alert blood type")
	}
	result, err := tx.ExecContext(ctx, `UPDATE alert_responses SET status='completed',updated_at=NOW() WHERE donor_id=$1 AND alert_id=$2 AND status IN ('accepted','en_route')`, donorID, req.AlertID)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error verifying donor")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error verifying donor")
	}
	if n == 0 {
		return utils.ErrorResponse(c, 404, "No accepted/en-route response found for this donor/alert")
	}
	var confirmed int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_responses WHERE alert_id=$1 AND status='completed'`, req.AlertID).Scan(&confirmed); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to count confirmed donations")
	}
	if confirmed > needed {
		return utils.ErrorResponse(c, 409, "Donation target is already reached")
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET donation_count=donation_count+1, status=CASE WHEN EXISTS(SELECT 1 FROM alert_responses ar JOIN alerts a ON a.id=ar.alert_id WHERE ar.donor_id=$1 AND ar.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW()) THEN 'busy' ELSE 'available' END,updated_at=NOW() WHERE id=$1`, donorID)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error recording donation count")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO impact_logs(alert_id,donors_responded,donors_arrived) VALUES($1,(SELECT COUNT(*) FROM alert_responses WHERE alert_id=$1 AND status IN ('accepted','en_route','completed')),(SELECT COUNT(*) FROM alert_responses WHERE alert_id=$1 AND status='completed')) ON CONFLICT(alert_id) DO UPDATE SET donors_responded=EXCLUDED.donors_responded,donors_arrived=EXCLUDED.donors_arrived,updated_at=NOW()`, req.AlertID)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error recording donation statistics")
	}
	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Could not save donation")
	}

	return utils.MessageResponse(c, "Donor verified and donation recorded successfully")
}

// findNearbyDonors returns available donors within radiusMeters of (lat, lng) with compatible blood types.
func (h *HospitalHandler) findNearbyDonors(lat, lng float64, bloodTypes []models.BloodType, radiusMeters float64) ([]models.User, error) {
	if len(bloodTypes) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(bloodTypes))
	args := []interface{}{lat, lng, radiusMeters}
	for i, bt := range bloodTypes {
		placeholders[i] = fmt.Sprintf("$%d", i+4)
		args = append(args, string(bt))
	}
	query := fmt.Sprintf(`
		SELECT id, email, first_name, last_name, blood_type,
		       latitude, longitude, donation_count, fcm_token
		FROM users
		WHERE role='donor' AND (status='available' OR (status='busy' AND NOT EXISTS(SELECT 1 FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE r.donor_id=users.id AND r.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW())))
		  AND blood_type IN (%s)
		  AND ST_DWithin(
		        ST_SetSRID(ST_MakePoint(longitude, latitude), 4326)::geography,
		        ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography,
		        $3
		      )
		LIMIT 200`,
		strings.Join(placeholders, ","),
	)
	rows, err := database.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var donors []models.User
	for rows.Next() {
		var u models.User
		_ = rows.Scan(&u.ID, &u.Email, &u.FirstName, &u.LastName,
			&u.BloodType, &u.Latitude, &u.Longitude, &u.DonationCount, &u.FCMToken)
		donors = append(donors, u)
	}
	return donors, nil
}
