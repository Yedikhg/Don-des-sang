package handlers

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"urgence-sang/internal/auth"
	"urgence-sang/internal/database"
	"urgence-sang/internal/models"
	"urgence-sang/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
)

type FileHandler struct{}

func NewFileHandler() *FileHandler { return &FileHandler{} }

func (h *FileHandler) Video(c *fiber.Ctx) error   { return h.serve(c, "alert-videos") }
func (h *FileHandler) License(c *fiber.Ctx) error { return h.serve(c, "licenses") }

func (h *FileHandler) serve(c *fiber.Ctx, bucket string) error {
	var ownerID, contentType string
	var data []byte
	err := database.DB.QueryRow(`SELECT owner_id, content_type, data FROM uploaded_files WHERE bucket = $1 AND stored_name = $2`, bucket, c.Params("name")).Scan(&ownerID, &contentType, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "File not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Unable to read the file")
	}
	userID, role := auth.GetUserID(c), auth.GetRole(c)
	if userID == "" {
		return utils.ErrorResponse(c, 401, "Authentication required")
	}
	if userID != ownerID && role != models.RoleAdmin {
		if bucket != "alert-videos" || role != models.RoleDonor {
			return utils.ErrorResponse(c, 403, "This file belongs to another account")
		}
		var allowed bool
		err = database.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM alerts a JOIN users u ON u.id=$1 AND u.role='donor' JOIN blood_compatibility bc ON bc.donor_type=u.blood_type AND bc.recipient_type=a.blood_type WHERE a.hospital_id=$2 AND right(a.video_url,length($3)+1)='/'||$3 AND a.status='active' AND a.expires_at>NOW() AND (ST_DWithin(ST_SetSRID(ST_MakePoint(a.longitude,a.latitude),4326)::geography,ST_SetSRID(ST_MakePoint(u.longitude,u.latitude),4326)::geography,10000) OR EXISTS(SELECT 1 FROM alert_responses r WHERE r.alert_id=a.id AND r.donor_id=u.id AND r.status IN ('accepted','en_route'))))`, userID, ownerID, c.Params("name")).Scan(&allowed)
		if err != nil {
			return utils.ErrorResponse(c, 500, "Unable to check file access")
		}
		if !allowed {
			return utils.ErrorResponse(c, 403, "This alert video is not available to this donor")
		}
	}

	return adaptor.HTTPHandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if bucket == "licenses" {
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, c.Params("name"), time.Time{}, bytes.NewReader(data))
	})(c)
}
