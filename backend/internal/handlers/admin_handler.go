package handlers

import (
	"urgence-sang/internal/database"
	"urgence-sang/internal/models"
	"urgence-sang/pkg/utils"

	"github.com/gofiber/fiber/v2"
)

type AdminHandler struct{}

func NewAdminHandler() *AdminHandler { return &AdminHandler{} }

// GET /api/v1/admin/pending-hospitals
func (h *AdminHandler) PendingHospitals(c *fiber.Ctx) error { return h.listHospitalReviews(c, true) }

// Legacy approval route delegates to the same guarded review transaction.
func (h *AdminHandler) VerifyHospital(c *fiber.Ctx) error { return h.reviewHospital(c, "approved", "") }

// GET /api/v1/admin/stats
func (h *AdminHandler) Stats(c *fiber.Ctx) error {
	var donors, hospitals, totalAlerts, completed, donations int
	var totalNotified, totalArrived, availableDonors int
	if err := database.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM users WHERE role='donor'),(SELECT COUNT(*) FROM users u WHERE role='donor' AND (status='available' OR (status='busy' AND NOT EXISTS(SELECT 1 FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE r.donor_id=u.id AND r.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW())))),(SELECT COUNT(*) FROM hospital_verifications WHERE verification_status='approved'),(SELECT COUNT(*) FROM alerts),(SELECT COUNT(*) FROM alerts WHERE status='completed'),(SELECT COALESCE(SUM(donation_count),0) FROM users WHERE role='donor'),(SELECT COALESCE(SUM(donors_notified),0) FROM impact_logs),(SELECT COUNT(*) FROM alert_responses WHERE status='completed')`).Scan(&donors, &availableDonors, &hospitals, &totalAlerts, &completed, &donations, &totalNotified, &totalArrived); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to load administrator statistics")
	}

	return utils.SuccessResponse(c, fiber.Map{
		"total_donors":       donors,
		"available_donors":   availableDonors,
		"verified_hospitals": hospitals,
		"total_alerts":       totalAlerts,
		"completed_alerts":   completed,
		"total_donations":    donations,
		"total_notified":     totalNotified,
		"total_arrived":      totalArrived,
	})
}

// GET /api/v1/admin/impact
func (h *AdminHandler) ImpactReport(c *fiber.Ctx) error {
	rows, err := database.DB.Query(`
		SELECT
			a.id, a.blood_type, a.created_at,
			COALESCE(hv.hospital_name, u.first_name||' '||u.last_name) AS hospital_name,
			COALESCE(il.donors_in_radius, 0),
			COALESCE(il.donors_notified, 0),
			COALESCE(il.donors_responded, 0),
			COALESCE(il.donors_arrived, 0),
			COALESCE(il.ai_ranking_used, false),
			ROUND(
				CASE WHEN COALESCE(il.donors_notified,0) > 0
				     THEN (COALESCE(il.donors_arrived,0)::numeric / il.donors_notified) * 100
				     ELSE 0 END, 1
			) AS conversion_rate
		FROM alerts a
		JOIN users u ON u.id = a.hospital_id
		LEFT JOIN hospital_verifications hv ON hv.user_id = a.hospital_id
		LEFT JOIN impact_logs il ON il.alert_id = a.id
		ORDER BY a.created_at DESC LIMIT 50`)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error")
	}
	defer rows.Close()

	list := []models.ImpactReport{}
	for rows.Next() {
		var r models.ImpactReport
		if err := rows.Scan(
			&r.AlertID, &r.BloodType, &r.CreatedAt, &r.HospitalName,
			&r.DonorsInRadius, &r.DonorsNotified, &r.DonorsResponded,
			&r.DonorsArrived, &r.AIRankingUsed, &r.ConversionRate,
		); err != nil {
			continue
		}
		list = append(list, r)
	}
	return utils.SuccessResponse(c, list)
}

// GET /api/v1/admin/alerts
func (h *AdminHandler) AllAlerts(c *fiber.Ctx) error {
	rows, err := database.DB.Query(`
		SELECT a.id, a.blood_type, a.quantity_units, CASE WHEN a.status='active' AND a.expires_at<=NOW() THEN 'expired' ELSE a.status END,a.created_at,
		       COALESCE(hv.hospital_name, u.first_name||' '||u.last_name) AS hospital_name
		FROM alerts a
		JOIN users u ON u.id = a.hospital_id
		LEFT JOIN hospital_verifications hv ON hv.user_id = a.hospital_id
		ORDER BY a.created_at DESC LIMIT 50`)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error")
	}
	defer rows.Close()

	type Row struct {
		ID           string `json:"id"`
		BloodType    string `json:"blood_type"`
		Quantity     int    `json:"quantity_units"`
		Status       string `json:"status"`
		CreatedAt    string `json:"created_at"`
		HospitalName string `json:"hospital_name"`
	}
	list := []Row{}
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.ID, &r.BloodType, &r.Quantity, &r.Status, &r.CreatedAt, &r.HospitalName); err != nil {
			continue
		}
		list = append(list, r)
	}
	return utils.SuccessResponse(c, list)
}
