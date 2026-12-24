package handlers

import (
	"context"
	"database/sql"
	"errors"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"net/url"
	"os"
	"strings"
	"time"
	"urgence-sang/internal/auth"
	"urgence-sang/internal/config"
	"urgence-sang/internal/database"
	"urgence-sang/pkg/utils"
)

type hospitalReviewRow struct {
	ID                 string     `json:"id"`
	UserID             string     `json:"user_id"`
	HospitalName       string     `json:"hospital_name"`
	LicenseURL         string     `json:"license_url"`
	CreatedAt          time.Time  `json:"created_at"`
	Email              string     `json:"email"`
	FirstName          string     `json:"first_name"`
	LastName           string     `json:"last_name"`
	Phone              string     `json:"phone"`
	IsVerified         bool       `json:"is_verified"`
	VerificationStatus string     `json:"verification_status"`
	ReviewReason       string     `json:"review_reason"`
	VerifiedAt         *time.Time `json:"verified_at,omitempty"`
	ReviewedAt         *time.Time `json:"reviewed_at,omitempty"`
	DemoMode           bool       `json:"demo_mode"`
	CanCreateAlert     bool       `json:"can_create_alert"`
}

const hospitalReviewSelect = `SELECT hv.id,hv.user_id,hv.hospital_name,hv.license_url,hv.created_at,u.email,u.first_name,u.last_name,u.phone,hv.is_verified,hv.verification_status,hv.review_reason,hv.verified_at,hv.reviewed_at FROM hospital_verifications hv JOIN users u ON u.id=hv.user_id`

func scanHospitalReview(r interface{ Scan(...any) error }) (hospitalReviewRow, error) {
	var out hospitalReviewRow
	err := r.Scan(&out.ID, &out.UserID, &out.HospitalName, &out.LicenseURL, &out.CreatedAt, &out.Email, &out.FirstName, &out.LastName, &out.Phone, &out.IsVerified, &out.VerificationStatus, &out.ReviewReason, &out.VerifiedAt, &out.ReviewedAt)
	out.DemoMode = config.App.DemoMode
	out.CanCreateAlert = canCreateHospitalAlert(out.VerificationStatus, out.ReviewedAt != nil)
	return out, err
}
func (h *HospitalHandler) Verification(c *fiber.Ctx) error {
	row, err := scanHospitalReview(database.DB.QueryRow(hospitalReviewSelect+` WHERE hv.user_id=$1`, auth.GetUserID(c)))
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Hospital registration not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Could not read hospital registration")
	}
	return utils.SuccessResponse(c, row)
}
func (h *AdminHandler) Hospitals(c *fiber.Ctx) error { return h.listHospitalReviews(c, false) }
func (h *AdminHandler) listHospitalReviews(c *fiber.Ctx, pendingOnly bool) error {
	query := hospitalReviewSelect
	if pendingOnly {
		query += ` WHERE hv.verification_status='pending'`
	}
	query += ` ORDER BY CASE hv.verification_status WHEN 'pending' THEN 0 ELSE 1 END,hv.created_at ASC LIMIT 200`
	rows, err := database.DB.Query(query)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to list hospitals")
	}
	defer rows.Close()
	list := []hospitalReviewRow{}
	for rows.Next() {
		r, err := scanHospitalReview(rows)
		if err != nil {
			return utils.ErrorResponse(c, 500, "Unable to read hospital")
		}
		list = append(list, r)
	}
	if rows.Err() != nil {
		return utils.ErrorResponse(c, 500, "Unable to list hospitals")
	}
	return utils.SuccessResponse(c, list)
}
func (h *AdminHandler) ReviewHospital(c *fiber.Ctx) error {
	var body struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := c.BodyParser(&body); err != nil {
		return utils.ErrorResponse(c, 400, "Invalid review")
	}
	return h.reviewHospital(c, body.Decision, body.Reason)
}
func (h *AdminHandler) reviewHospital(c *fiber.Ctx, decision, reason string) error {
	id, adminID := c.Params("id"), auth.GetUserID(c)
	if _, err := uuid.Parse(id); err != nil {
		return utils.ErrorResponse(c, 400, "Invalid hospital verification ID")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return utils.ErrorResponse(c, 400, "Review reason too long")
	}
	if decision != "approved" && decision != "rejected" && decision != "revoked" {
		return utils.ErrorResponse(c, 400, "Invalid review decision")
	}
	if decision != "approved" && reason == "" {
		return utils.ErrorResponse(c, 400, "A reason is required")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 10*time.Second)
	defer cancel()
	tx, err := database.DB.BeginTx(ctx, nil)
	if err != nil {
		return utils.ErrorResponse(c, 503, "Database unavailable")
	}
	defer tx.Rollback()
	var status, owner, license string
	err = tx.QueryRowContext(ctx, `SELECT verification_status,user_id,license_url FROM hospital_verifications WHERE id=$1 FOR UPDATE`, id).Scan(&status, &owner, &license)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Hospital registration not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to review hospital")
	}
	if status == decision {
		return utils.MessageResponse(c, "Hospital already "+decision)
	}
	if (decision == "rejected" && status != "pending") || (decision == "revoked" && status != "approved") {
		return utils.ErrorResponse(c, 409, "Invalid review transition")
	}
	if decision == "approved" {
		// Approval cannot claim to have reviewed a missing or external document. Require a private stored license.
		var hasDocument bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM uploaded_files WHERE owner_id=$1 AND bucket='licenses' AND right($2,length(stored_name)+1)='/'||stored_name)`, owner, license).Scan(&hasDocument)
		if err != nil {
			return utils.ErrorResponse(c, 500, "Unable to verify license availability")
		}
		if !hasDocument {
			return utils.ErrorResponse(c, 409, "A private license document is required before approval")
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE hospital_verifications SET verification_status=$1::varchar,is_verified=($1::varchar='approved'),review_reason=$2,reviewed_at=NOW(),verified_at=CASE WHEN $1::varchar='approved' THEN NOW() ELSE NULL END,verified_by_admin=$3 WHERE id=$4`, decision, reason, adminID, id); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to save hospital review")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO hospital_review_events(verification_id,admin_id,decision,reason) VALUES($1,$2,$3,$4)`, id, adminID, decision, reason); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to record review history")
	}
	if decision != "approved" {
		rows, err := tx.QueryContext(ctx, `UPDATE alerts SET status='cancelled',closed_at=NOW(),cancellation_reason='Hospital authorization withdrawn',updated_at=NOW() WHERE hospital_id=$1 AND status='active' RETURNING id`, owner)
		if err != nil {
			return utils.ErrorResponse(c, 500, "Unable to close affected alerts")
		}
		ids := []string{}
		for rows.Next() {
			var aid string
			if err = rows.Scan(&aid); err != nil {
				rows.Close()
				return utils.ErrorResponse(c, 500, "Unable to read affected alerts")
			}
			ids = append(ids, aid)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return utils.ErrorResponse(c, 500, "Unable to close affected alerts")
		}
		for _, aid := range ids {
			if err = releaseAvailableDonors(ctx, tx, aid); err != nil {
				return utils.ErrorResponse(c, 500, "Unable to release affected donors")
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to save review")
	}
	return utils.MessageResponse(c, "Hospital "+decision)
}

// ResubmitVerification accepts a replacement private license. A previous review is never erased;
// even in demo mode a previously rejected/revoked institution cannot publish before approval.
func (h *HospitalHandler) ResubmitVerification(c *fiber.Ctx) error {
	owner := auth.GetUserID(c)
	file, err := utils.ExtractDocumentFile(c, "license", config.App.MaxUploadSize)
	if err != nil {
		return utils.ErrorResponse(c, 400, err.Error())
	}
	name := strings.TrimSpace(c.FormValue("hospital_name"))
	if len(name) > 255 {
		return utils.ErrorResponse(c, 400, "Hospital name too long")
	}
	base := strings.TrimRight(os.Getenv("PUBLIC_API_URL"), "/")
	if base == "" {
		return utils.ErrorResponse(c, 503, "Private document storage unavailable")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 10*time.Second)
	defer cancel()
	tx, err := database.DB.BeginTx(ctx, nil)
	if err != nil {
		return utils.ErrorResponse(c, 503, "Database unavailable")
	}
	defer tx.Rollback()
	var id, status string
	err = tx.QueryRowContext(ctx, `SELECT id,verification_status FROM hospital_verifications WHERE user_id=$1 FOR UPDATE`, owner).Scan(&id, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Hospital registration not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, 500, "Unable to read registration")
	}
	if status == "approved" {
		return utils.ErrorResponse(c, 409, "Approved registration cannot be replaced through resubmission")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO uploaded_files(owner_id,bucket,stored_name,content_type,data) VALUES($1,'licenses',$2,$3,$4)`, owner, file.StoredName, file.ContentType, file.Data); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to store private license")
	}
	path := base + "/api/v1/files/licenses/" + url.PathEscape(file.StoredName)
	// Keep the old review timestamp and reasons in the immutable review event history.
	if _, err = tx.ExecContext(ctx, `UPDATE hospital_verifications SET verification_status='pending',is_verified=false,license_url=$1,hospital_name=COALESCE(NULLIF($2,''),hospital_name),review_reason='',verified_at=NULL WHERE id=$3`, path, name, id); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to save resubmission")
	}
	if err = tx.Commit(); err != nil {
		return utils.ErrorResponse(c, 500, "Unable to save resubmission")
	}
	return utils.MessageResponse(c, "License submitted for review")
}
