package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"urgence-sang/internal/auth"
	"urgence-sang/internal/database"
	"urgence-sang/internal/models"
	"urgence-sang/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type DonorHandler struct{}

func NewDonorHandler() *DonorHandler { return &DonorHandler{} }

// GET /api/v1/donors/nearby-alerts
func (h *DonorHandler) NearbyAlerts(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	if _, err := uuid.Parse(donorID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}

	var lat, lng sql.NullFloat64
	var bloodType sql.NullString
	// Avoid prepared statements on some DB poolers.
	err := database.DB.QueryRow(fmt.Sprintf(
		"SELECT latitude, longitude, blood_type FROM users WHERE id = '%s'", donorID,
	)).Scan(&lat, &lng, &bloodType)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error fetching donor profile: "+err.Error())
	}

	if !bloodType.Valid {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Donor blood type not set")
	}
	if !lat.Valid || !lng.Valid {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Donor location not set (latitude/longitude)")
	}

	donorType := models.BloodType(bloodType.String)
	// Get the list of blood types this donor can donate to
	canDonateTo := models.BloodCompatibility[donorType]
	if len(canDonateTo) == 0 {
		return utils.SuccessResponse(c, []models.NearbyAlert{})
	}

	// Inline compatible blood types to avoid prepared statements.
	quoted := make([]string, 0, len(canDonateTo))
	for _, bt := range canDonateTo {
		quoted = append(quoted, fmt.Sprintf("'%s'", string(bt)))
	}

	query := fmt.Sprintf(`
		SELECT
			a.id, a.hospital_id,
			COALESCE(hv.hospital_name,u.first_name||' '||u.last_name) AS hospital_name,
			a.blood_type, a.quantity_units, a.video_url,
			a.status, a.latitude, a.longitude, a.created_at, a.expires_at,a.message,
			ST_Distance(
				ST_SetSRID(ST_MakePoint(a.longitude, a.latitude), 4326)::geography,
				ST_SetSRID(ST_MakePoint(%f, %f), 4326)::geography
			) / 1000.0 AS distance_km
		FROM alerts a
		JOIN users u ON u.id = a.hospital_id
 LEFT JOIN hospital_verifications hv ON hv.user_id=u.id
		WHERE a.status = 'active'
		  AND a.expires_at > NOW()
		  AND a.blood_type IN (%s)
 AND ((SELECT COUNT(*) FROM alert_responses r WHERE r.alert_id=a.id AND r.status IN ('accepted','en_route','completed')) < a.quantity_units OR EXISTS(SELECT 1 FROM alert_responses r WHERE r.alert_id=a.id AND r.donor_id='%s' AND r.status IN ('accepted','en_route')))
		  AND ST_DWithin(
		        ST_SetSRID(ST_MakePoint(a.longitude, a.latitude), 4326)::geography,
		        ST_SetSRID(ST_MakePoint(%f, %f), 4326)::geography,
		        10000
		      )
		ORDER BY distance_km ASC
		LIMIT 20`,
		lng.Float64, lat.Float64,
		strings.Join(quoted, ","),
		donorID,
		lng.Float64, lat.Float64,
	)

	rows, err := database.DB.Query(query)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error fetching nearby alerts: "+err.Error())
	}
	defer rows.Close()

	alerts := []models.NearbyAlert{}
	for rows.Next() {
		var a models.NearbyAlert
		var videoURL sql.NullString
		if err := rows.Scan(
			&a.ID, &a.HospitalID, &a.HospitalName,
			&a.BloodType, &a.QuantityUnits, &videoURL,
			&a.Status, &a.Latitude, &a.Longitude, &a.CreatedAt, &a.ExpiresAt, &a.Message,
			&a.DistanceKm,
		); err != nil {
			continue
		}

		if videoURL.Valid {
			a.VideoURL = videoURL.String
		}

		alerts = append(alerts, a)
	}
	return utils.SuccessResponse(c, alerts)
}

// GET /api/v1/donors/alerts/:id
func (h *DonorHandler) GetAlert(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	alertID := c.Params("id")
	if _, err := uuid.Parse(donorID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}
	if _, err := uuid.Parse(alertID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid alert id")
	}

	var donorLat, donorLng sql.NullFloat64
	var donorBloodType sql.NullString
	err := database.DB.QueryRow(fmt.Sprintf(
		"SELECT latitude, longitude, blood_type FROM users WHERE id = '%s'", donorID,
	)).Scan(&donorLat, &donorLng, &donorBloodType)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error fetching donor profile: "+err.Error())
	}
	if !donorLat.Valid || !donorLng.Valid {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Donor location not set (latitude/longitude)")
	}
	if !donorBloodType.Valid {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Donor blood type not set")
	}

	type AlertDetail struct {
		ID            string             `json:"id"`
		HospitalID    string             `json:"hospital_id"`
		HospitalName  string             `json:"hospital_name"`
		HospitalPhone string             `json:"hospital_phone"`
		BloodType     models.BloodType   `json:"blood_type"`
		Quantity      int                `json:"quantity_units"`
		VideoURL      string             `json:"video_url"`
		Status        models.AlertStatus `json:"status"`
		HospitalLat   float64            `json:"hospital_lat"`
		HospitalLng   float64            `json:"hospital_lng"`
		DonorLat      float64            `json:"donor_lat"`
		DonorLng      float64            `json:"donor_lng"`
		DistanceKm    float64            `json:"distance_km"`
		CreatedAt     time.Time          `json:"created_at"`
		ExpiresAt     time.Time          `json:"expires_at"`
		Message       string             `json:"message,omitempty"`
	}

	var d AlertDetail
	// Avoid prepared statements on some DB poolers.
	err = database.DB.QueryRow(fmt.Sprintf(`
		SELECT
			a.id,
			a.hospital_id,
			COALESCE(hv.hospital_name,u.first_name||' '||u.last_name) AS hospital_name,
			u.phone AS hospital_phone,
			a.blood_type,
			a.quantity_units,
			COALESCE(a.video_url, ''),
			a.status,
			a.latitude,
			a.longitude,
			%f,
			%f,
			ST_Distance(
				ST_SetSRID(ST_MakePoint(a.longitude, a.latitude), 4326)::geography,
				ST_SetSRID(ST_MakePoint(%f, %f), 4326)::geography
			) / 1000.0 AS distance_km,
			a.created_at, a.expires_at,a.message
		FROM alerts a
		JOIN users u ON u.id = a.hospital_id
 LEFT JOIN hospital_verifications hv ON hv.user_id=u.id
		WHERE a.id = '%s' AND a.status='active' AND a.expires_at > NOW()`,
		donorLat.Float64, donorLng.Float64,
		donorLng.Float64, donorLat.Float64,
		alertID,
	)).Scan(
		&d.ID,
		&d.HospitalID,
		&d.HospitalName,
		&d.HospitalPhone,
		&d.BloodType,
		&d.Quantity,
		&d.VideoURL,
		&d.Status,
		&d.HospitalLat,
		&d.HospitalLng,
		&d.DonorLat,
		&d.DonorLng,
		&d.DistanceKm,
		&d.CreatedAt,
		&d.ExpiresAt,
		&d.Message,
	)
	if err == sql.ErrNoRows {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Alert not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error: "+err.Error())
	}

	// Check if the donor can donate to the alert's blood type
	canDonateTo := models.BloodCompatibility[models.BloodType(donorBloodType.String)]
	allowed := false
	for _, bt := range canDonateTo {
		if string(bt) == string(d.BloodType) {
			allowed = true
			break
		}
	}
	if !allowed {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "This alert is not compatible with your blood type")
	}

	if d.DistanceKm > 10 {
		var participating bool
		err = database.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM alert_responses WHERE alert_id=$1 AND donor_id=$2 AND status IN ('accepted','en_route'))`, alertID, donorID).Scan(&participating)
		if err != nil {
			return utils.ErrorResponse(c, 500, "Error checking participation")
		}
		if !participating {
			return utils.ErrorResponse(c, 403, "Alert is outside the nearby search radius")
		}
	}
	return utils.SuccessResponse(c, d)
}

// PATCH /api/v1/donors/status
func (h *DonorHandler) UpdateStatus(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	var body struct {
		Status models.UserStatus `json:"status"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.ErrorResponse(c, 400, "Invalid request body")
	}
	if body.Status != models.StatusAvailable && body.Status != models.StatusUnavailable {
		return utils.ErrorResponse(c, 400, "Only available or unavailable may be selected")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()
	tx, err := database.DB.BeginTx(ctx, nil)
	if err != nil {
		return utils.ErrorResponse(c, 503, "Database unavailable")
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM users WHERE id=$1 AND role='donor' FOR UPDATE`, donorID).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Donor profile not found")
	} else if err != nil {
		return utils.ErrorResponse(c, 500, "Error checking donor status")
	}
	var active bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE r.donor_id=$1 AND r.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW())`, donorID).Scan(&active); err != nil {
		return utils.ErrorResponse(c, 500, "Error checking participation")
	}
	if active {
		return utils.ErrorResponse(c, 409, "Cancel or complete your active participation before changing availability")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET status=$1,updated_at=NOW() WHERE id=$2`, body.Status, donorID); err != nil {
		return utils.ErrorResponse(c, 500, "Error updating status")
	}
	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Error saving status")
	}
	return utils.MessageResponse(c, "Status updated")
}

// GET /api/v1/donors/active-response is the server source of truth after reload.
func (h *DonorHandler) ActiveResponse(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	var id, alertID, status, hospitalName string
	var expires time.Time
	err := database.DB.QueryRow(`SELECT r.id,r.alert_id,r.status,a.expires_at,COALESCE(hv.hospital_name,u.first_name||' '||u.last_name) FROM alert_responses r JOIN alerts a ON a.id=r.alert_id JOIN users u ON u.id=a.hospital_id LEFT JOIN hospital_verifications hv ON hv.user_id=u.id WHERE r.donor_id=$1 AND r.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW() ORDER BY r.created_at DESC LIMIT 1`, donorID).Scan(&id, &alertID, &status, &expires, &hospitalName)
	if errors.Is(err, sql.ErrNoRows) {
		return c.JSON(fiber.Map{"success": true, "data": nil})
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error fetching active participation")
	}
	code := strings.ToUpper(strings.ReplaceAll(id, "-", ""))
	if len(code) > 8 {
		code = code[:8]
	}
	return utils.SuccessResponse(c, fiber.Map{"alert_id": alertID, "response_id": id, "confirmation_code": code, "status": status, "expires_at": expires, "hospital_name": hospitalName})
}

// PATCH /api/v1/donors/location — update current GPS (donors move; hospitals keep signup location).
func (h *DonorHandler) UpdateLocation(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	if _, err := uuid.Parse(donorID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}
	var body struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if body.Latitude < -90 || body.Latitude > 90 || body.Longitude < -180 || body.Longitude > 180 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid coordinates")
	}
	if !validCoordinates(body.Latitude, body.Longitude) {
		return utils.ErrorResponse(c, 400, "Invalid coordinates")
	}
	res, err := database.DB.Exec(fmt.Sprintf(
		"UPDATE users SET latitude=%.8f, longitude=%.8f, updated_at=NOW() WHERE id='%s' AND role='donor'",
		body.Latitude, body.Longitude, donorID,
	))
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error updating location: "+err.Error())
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Donor profile not found")
	}
	return utils.MessageResponse(c, "Location updated")
}

// POST /api/v1/donors/respond
func (h *DonorHandler) RespondToAlert(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	var req models.RespondAlertRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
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
	// Consistent alert-then-donor row locking protects status transitions and counters from races.
	var alertStatus models.AlertStatus
	var recipient models.BloodType
	var unexpired bool
	var units int
	err = tx.QueryRowContext(ctx, `SELECT status,blood_type,expires_at > NOW(),quantity_units FROM alerts WHERE id=$1 FOR UPDATE`, req.AlertID).Scan(&alertStatus, &recipient, &unexpired, &units)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Alert not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Could not read alert")
	}
	if alertStatus != models.AlertStatusActive || !unexpired {
		return utils.ErrorResponse(c, 400, "Alert is no longer active")
	}
	var donorType sql.NullString
	var donorStatus string
	err = tx.QueryRowContext(ctx, `SELECT blood_type,status FROM users WHERE id=$1 AND role='donor' FOR UPDATE`, donorID).Scan(&donorType, &donorStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 403, "Donor profile required")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Could not read donor")
	}
	compatible := false
	for _, bt := range models.BloodCompatibility[models.BloodType(donorType.String)] {
		if bt == recipient {
			compatible = true
			break
		}
	}
	if !compatible {
		return utils.ErrorResponse(c, 403, "This alert is not compatible with your blood type")
	}
	if req.Accept {
		var nearby, otherActive, sameActive bool
		var occupied int
		err = tx.QueryRowContext(ctx, `SELECT ST_DWithin(ST_SetSRID(ST_MakePoint(u.longitude,u.latitude),4326)::geography,ST_SetSRID(ST_MakePoint(a.longitude,a.latitude),4326)::geography,10000), EXISTS(SELECT 1 FROM alert_responses r JOIN alerts ra ON ra.id=r.alert_id WHERE r.donor_id=u.id AND r.alert_id<>a.id AND r.status IN ('accepted','en_route') AND ra.status='active' AND ra.expires_at>NOW()), EXISTS(SELECT 1 FROM alert_responses r WHERE r.donor_id=u.id AND r.alert_id=a.id AND r.status IN ('accepted','en_route')), (SELECT COUNT(*) FROM alert_responses r WHERE r.alert_id=a.id AND r.status IN ('accepted','en_route','completed')) FROM users u CROSS JOIN alerts a WHERE u.id=$1 AND a.id=$2`, donorID, req.AlertID).Scan(&nearby, &otherActive, &sameActive, &occupied)
		if err != nil {
			return utils.ErrorResponse(c, 500, "Error checking participation eligibility")
		}
		if !sameActive {
			if donorStatus == "unavailable" || otherActive {
				return utils.ErrorResponse(c, 409, "Donor unavailable or already participating")
			}
			if !nearby {
				return utils.ErrorResponse(c, 403, "Alert is outside the nearby search radius")
			}
			if occupied >= units {
				return utils.ErrorResponse(c, 409, "All available participation places have been reserved")
			}
		}
	}
	status := models.DonorResponseDeclined
	if req.Accept {
		status = models.DonorResponseEnRoute
	}
	var responseID string
	err = tx.QueryRowContext(ctx, `INSERT INTO alert_responses(id,alert_id,donor_id,status) VALUES(gen_random_uuid(),$1,$2,$3)
 ON CONFLICT(alert_id,donor_id) DO UPDATE SET status=EXCLUDED.status,updated_at=NOW() WHERE alert_responses.status<>'completed' RETURNING id`, req.AlertID, donorID, string(status)).Scan(&responseID)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 409, "Donation already completed")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error recording response")
	}
	if req.Accept {
		_, err = tx.ExecContext(ctx, `UPDATE users SET status='busy',updated_at=NOW() WHERE id=$1`, donorID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE users SET status='available',updated_at=NOW() WHERE id=$1 AND status='busy' AND NOT EXISTS(SELECT 1 FROM alert_responses ar JOIN alerts a ON a.id=ar.alert_id WHERE ar.donor_id=$1 AND ar.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW())`, donorID)
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error updating donor status")
	}
	// Recalculate the count from unique responses; retries and declines cannot inflate it.
	_, err = tx.ExecContext(ctx, `INSERT INTO impact_logs(alert_id,donors_responded) VALUES($1,(SELECT COUNT(*) FROM alert_responses WHERE alert_id=$1 AND status IN ('accepted','en_route','completed'))) ON CONFLICT(alert_id) DO UPDATE SET donors_responded=EXCLUDED.donors_responded,updated_at=NOW()`, req.AlertID)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Error recording response statistics")
	}
	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Could not save response")
	}
	confirmationCode := strings.ToUpper(strings.ReplaceAll(responseID, "-", ""))
	if len(confirmationCode) > 8 {
		confirmationCode = confirmationCode[:8]
	}
	return utils.SuccessResponse(c, fiber.Map{"message": "Response recorded successfully", "response_id": responseID, "confirmation_code": confirmationCode, "status": status})
}

// GET /api/v1/donors/history
func (h *DonorHandler) History(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)
	// Avoid prepared statements on some DB poolers (can cause flaky pq errors).
	if _, err := uuid.Parse(donorID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}
	rows, err := database.DB.Query(fmt.Sprintf(`
		SELECT ar.id,ar.alert_id,CASE WHEN ar.status IN ('accepted','en_route') AND a.status='cancelled' THEN 'cancelled' WHEN ar.status IN ('accepted','en_route') AND a.status='completed' THEN 'closed' WHEN ar.status IN ('accepted','en_route') AND a.expires_at<=NOW() THEN 'expired' ELSE ar.status END,ar.created_at,
		       a.blood_type,
		       u.first_name||' '||u.last_name AS hospital_name
		FROM alert_responses ar
		JOIN alerts a ON a.id = ar.alert_id
		JOIN users u ON u.id = a.hospital_id
		WHERE ar.donor_id = '%s'
		ORDER BY ar.created_at DESC
		LIMIT 50`, donorID))
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error fetching history: "+err.Error())
	}
	defer rows.Close()

	type HistoryItem struct {
		ID           string                     `json:"id"`
		AlertID      string                     `json:"alert_id"`
		Status       models.DonorResponseStatus `json:"status"`
		BloodType    models.BloodType           `json:"blood_type"`
		HospitalName string                     `json:"hospital_name"`
		CreatedAt    string                     `json:"created_at"`
	}
	items := []HistoryItem{}
	for rows.Next() {
		var item HistoryItem
		if err := rows.Scan(&item.ID, &item.AlertID, &item.Status, &item.CreatedAt,
			&item.BloodType, &item.HospitalName); err != nil {
			continue
		}
		items = append(items, item)
	}
	return utils.SuccessResponse(c, items)
}

// GET /api/v1/donors/stats
func (h *DonorHandler) Stats(c *fiber.Ctx) error {
	donorID := auth.GetUserID(c)

	type DonorStats struct {
		DonationCount      int     `json:"donation_count"`
		LivesImpacted      int     `json:"lives_impacted"`
		AlertsReceived     int     `json:"alerts_received"`
		ResponsesRecorded  int     `json:"responses_recorded"`
		ResponsesAccepted  int     `json:"responses_accepted"`
		ResponsesDeclined  int     `json:"responses_declined"`
		CompletedDonations int     `json:"completed_donations"`
		ImpactScore        int     `json:"impact_score"`
		LastDonationAt     *string `json:"last_donation_at"`
		NextEligibleAt     *string `json:"next_eligible_at"`
		RankLabel          string  `json:"rank_label"`
	}

	var stats DonorStats

	// Get donation count from user profile with error handling
	var donationCount sql.NullInt64
	err := database.DB.QueryRow(
		"SELECT donation_count FROM users WHERE id = $1", donorID,
	).Scan(&donationCount)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to read donor statistics")
	} else if donationCount.Valid {
		stats.DonationCount = int(donationCount.Int64)

	} else {
		stats.DonationCount = 0

	}

	// Calculate lives impacted (estimate: 1 donation = 3 lives)
	stats.LivesImpacted = 0

	// Count alerts received (all responses)
	var alertsReceived sql.NullInt64
	err = database.DB.QueryRow(
		"SELECT COUNT(*) FROM alert_responses WHERE donor_id = $1", donorID,
	).Scan(&alertsReceived)
	if err == nil && alertsReceived.Valid {
		stats.AlertsReceived = int(alertsReceived.Int64)
		stats.ResponsesRecorded = int(alertsReceived.Int64)
	}

	// Count accepted responses
	var responsesAccepted sql.NullInt64
	err = database.DB.QueryRow(
		"SELECT COUNT(*) FROM alert_responses WHERE donor_id = $1 AND status IN ('en_route', 'completed')", donorID,
	).Scan(&responsesAccepted)
	if err == nil && responsesAccepted.Valid {
		stats.ResponsesAccepted = int(responsesAccepted.Int64)
	}

	// Count declined responses
	var responsesDeclined sql.NullInt64
	err = database.DB.QueryRow(
		"SELECT COUNT(*) FROM alert_responses WHERE donor_id = $1 AND status = 'declined'", donorID,
	).Scan(&responsesDeclined)
	if err == nil && responsesDeclined.Valid {
		stats.ResponsesDeclined = int(responsesDeclined.Int64)
	}

	// Count completed donations
	var completedDonations sql.NullInt64
	err = database.DB.QueryRow(
		"SELECT COUNT(*) FROM alert_responses WHERE donor_id = $1 AND status = 'completed'", donorID,
	).Scan(&completedDonations)
	if err == nil && completedDonations.Valid {
		stats.CompletedDonations = int(completedDonations.Int64)
	}

	// Calculate impact score (completed donations * 100 + accepted responses * 10)
	stats.ImpactScore = stats.CompletedDonations*100 + stats.ResponsesAccepted*10

	// Get last donation date (most recent completed response)
	var lastDonation *string
	err = database.DB.QueryRow(`
		SELECT ar.updated_at::text
		FROM alert_responses ar
		WHERE ar.donor_id = $1 AND ar.status = 'completed'
		ORDER BY ar.updated_at DESC
		LIMIT 1`, donorID,
	).Scan(&lastDonation)
	if err == nil && lastDonation != nil {
		stats.LastDonationAt = lastDonation
	}

	// No medical eligibility date is calculated by this coordination demo.

	// Determine rank label based on completed donations
	if stats.CompletedDonations == 0 {
		stats.RankLabel = "Nouveau donneur"
	} else if stats.CompletedDonations < 3 {
		stats.RankLabel = "Donneur débutant"
	} else if stats.CompletedDonations < 5 {
		stats.RankLabel = "Donneur régulier"
	} else if stats.CompletedDonations < 10 {
		stats.RankLabel = "Donneur confirmé"
	} else {
		stats.RankLabel = "Donneur d'élite"
	}

	return utils.SuccessResponse(c, stats)
}
