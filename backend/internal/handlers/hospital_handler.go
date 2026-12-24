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

	if !config.App.DemoMode {
		var verified bool
		err := database.DB.QueryRow("SELECT is_verified FROM hospital_verifications WHERE user_id=$1", hospitalID).Scan(&verified)
		if errors.Is(err, sql.ErrNoRows) {
			return utils.ErrorResponse(c, fiber.StatusForbidden, "Hospital not verified. Please wait for admin approval.")
		}
		if err != nil {
			return utils.ErrorResponse(c, 500, "Unable to verify hospital")
		}
		if !verified {
			return utils.ErrorResponse(c, 403, "Hospital not verified. Please wait for admin approval.")
		}
	}

	var lat, lng float64
	_ = database.DB.QueryRow("SELECT latitude, longitude FROM users WHERE id = $1", hospitalID).Scan(&lat, &lng)

	bloodType := models.BloodType(c.FormValue("blood_type"))
	if len(models.GetCompatibleDonorTypes(bloodType)) == 0 {
		return utils.ErrorResponse(c, 400, "Invalid blood_type")
	}
	quantityUnits, parseErr := strconv.Atoi(c.FormValue("quantity_units", "1"))
	if parseErr != nil || quantityUnits < 1 || quantityUnits > 100 {
		return utils.ErrorResponse(c, 400, "quantity_units must be between 1 and 100")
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
	err = database.DB.QueryRow(`
		INSERT INTO alerts (id, hospital_id, blood_type, quantity_units, video_url, status, latitude, longitude, expires_at)
		VALUES ($1,$2,$3,$4,$5,'active',$6,$7, NOW() + $8 * interval '1 hour') RETURNING expires_at,created_at`,
		alertID, hospitalID, string(bloodType), quantityUnits, videoURL, lat, lng, expiresInHours,
	).Scan(&expiresAt, &createdAt)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error creating alert: "+err.Error())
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
		VideoURL: videoURL, Status: models.AlertStatusActive,
		Latitude: lat, Longitude: lng, MatchedDonors: matchedCount, ExpiresAt: expiresAt, CreatedAt: createdAt,
	}
	return utils.CreatedResponse(c, alert)
}

// GET /api/v1/hospitals/stats
func (h *HospitalHandler) Stats(c *fiber.Ctx) error {
	hospitalID := auth.GetUserID(c)

	var alertsThisMonth, activeAlerts int
	_ = database.DB.QueryRow(`
		SELECT COUNT(*)
		FROM alerts
		WHERE hospital_id = $1
		  AND created_at >= date_trunc('month', now())`, hospitalID,
	).Scan(&alertsThisMonth)
	_ = database.DB.QueryRow(
		"SELECT COUNT(*) FROM alerts WHERE hospital_id = $1 AND status = 'active'", hospitalID,
	).Scan(&activeAlerts)

	var donorsInRadius, donorsNotified, donorsResponded, donorsArrived int
	_ = database.DB.QueryRow(`
		SELECT
			COALESCE(SUM(il.donors_in_radius), 0),
			COALESCE(SUM(il.donors_notified), 0),
			COALESCE(SUM(il.donors_responded), 0),
			COALESCE(SUM(il.donors_arrived), 0)
		FROM impact_logs il
		JOIN alerts a ON a.id = il.alert_id
		WHERE a.hospital_id = $1`, hospitalID,
	).Scan(&donorsInRadius, &donorsNotified, &donorsResponded, &donorsArrived)

	type SeriesRow struct {
		Day       string `json:"day"`
		Responses int    `json:"reponses"`
		Donations int    `json:"dons"`
	}
	series := []SeriesRow{}
	rows, err := database.DB.Query(`
		WITH days AS (
			SELECT generate_series(current_date - interval '6 day', current_date, interval '1 day')::date AS d
		)
		SELECT
			to_char(days.d, 'Dy') AS day,
			COALESCE(SUM(CASE WHEN ar.status IN ('en_route','completed') THEN 1 ELSE 0 END), 0) AS responses,
			COALESCE(SUM(CASE WHEN ar.status = 'completed' THEN 1 ELSE 0 END), 0) AS donations
		FROM days
		LEFT JOIN alerts a
			ON a.hospital_id = $1
			AND a.created_at::date = days.d
		LEFT JOIN alert_responses ar
			ON ar.alert_id = a.id
			AND ar.created_at::date = days.d
		GROUP BY days.d
		ORDER BY days.d ASC`, hospitalID,
	)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r SeriesRow
			_ = rows.Scan(&r.Day, &r.Responses, &r.Donations)
			series = append(series, r)
		}
	}
	if series == nil {
		series = []SeriesRow{}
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
		SELECT id, blood_type, quantity_units, video_url, status,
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
			&a.Status, &a.Latitude, &a.Longitude, &a.CreatedAt, &completedAt, &a.ExpiresAt)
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
		       status, latitude, longitude, created_at, expires_at
		FROM alerts WHERE id = '%s' AND hospital_id = '%s'`,
		alertID, hospitalID,
	)).Scan(&alert.ID, &alert.HospitalID, &alert.BloodType, &alert.QuantityUnits,
		&videoURL, &alert.Status, &alert.Latitude, &alert.Longitude, &alert.CreatedAt, &alert.ExpiresAt)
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
		Latitude   float64                    `json:"latitude"`
		Longitude  float64                    `json:"longitude"`
		DistanceKm float64                    `json:"distance_km"`
		ETAMinutes int                        `json:"eta_minutes"`
	}
	var responses []ResponseRow
	rows, _ := database.DB.Query(fmt.Sprintf(`
		SELECT
			ar.donor_id,
			u.first_name||' '||u.last_name,
			u.blood_type,
			ar.status,
			u.latitude,
			u.longitude,
			ST_DistanceSphere(
				ST_MakePoint(u.longitude, u.latitude),
				ST_MakePoint(a.longitude, a.latitude)
			) / 1000.0 AS distance_km
		FROM alert_responses ar
		JOIN users u ON u.id = ar.donor_id
		JOIN alerts a ON a.id = ar.alert_id
		WHERE ar.alert_id = '%s' AND ar.status IN ('accepted','en_route','completed')
		ORDER BY ar.updated_at ASC`, alertID))
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var r ResponseRow
			var bloodType sql.NullString
			var distanceKm sql.NullFloat64
			err := rows.Scan(&r.DonorID, &r.DonorName, &bloodType, &r.Status, &r.Latitude, &r.Longitude, &distanceKm)
			if err != nil {
				continue
			}
			// Treat legacy "accepted" as "en_route" for the hospital dashboard.
			if r.Status == models.DonorResponseAccepted {
				r.Status = models.DonorResponseEnRoute
			}
			if bloodType.Valid {
				r.BloodType = models.BloodType(bloodType.String)
			}
			if distanceKm.Valid {
				r.DistanceKm = distanceKm.Float64
			}
			// ETA model based on trip distance:
			// short trips -> slower city speed, medium -> urban roads, long -> mixed roads.
			avgSpeedKmh := 22.0
			if r.DistanceKm > 5 {
				avgSpeedKmh = 32.0
			}
			if r.DistanceKm > 15 {
				avgSpeedKmh = 45.0
			}
			// Add fixed overhead for departure/parking/access.
			baseMinutes := 4.0
			r.ETAMinutes = int(baseMinutes + ((r.DistanceKm / avgSpeedKmh) * 60.0))
			if r.Status != models.DonorResponseCompleted && r.ETAMinutes < 1 {
				r.ETAMinutes = 1
			}
			if r.Status == models.DonorResponseCompleted {
				r.ETAMinutes = 0
			}
			responses = append(responses, r)
		}
	}
	if responses == nil {
		responses = []ResponseRow{}
	}
	return utils.SuccessResponse(c, fiber.Map{"alert": alert, "responses": responses})
}

// PATCH /api/v1/hospitals/alerts/:id/complete
func (h *HospitalHandler) CompleteAlert(c *fiber.Ctx) error {
	alertID := c.Params("id")
	hospitalID := auth.GetUserID(c)
	result, err := database.DB.Exec(`
		UPDATE alerts SET status='completed', completed_at=NOW(), updated_at=NOW()
		WHERE id=$1 AND hospital_id=$2 AND status='active'`,
		alertID, hospitalID,
	)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error completing alert")
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Active alert not found")
	}
	return utils.MessageResponse(c, "Alert marked as completed")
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
	err = tx.QueryRowContext(ctx, `SELECT status,expires_at>NOW(),blood_type FROM alerts WHERE id=$1 AND hospital_id=$2 FOR UPDATE`, req.AlertID, hospitalID).Scan(&alertStatus, &unexpired, &recipient)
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
		WHERE role='donor' AND status='available'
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
