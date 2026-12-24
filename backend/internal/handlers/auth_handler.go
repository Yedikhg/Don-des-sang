package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"strconv"
	"strings"

	"urgence-sang/internal/auth"
	"urgence-sang/internal/config"
	"urgence-sang/internal/database"
	"urgence-sang/internal/models"
	"urgence-sang/internal/services"
	"urgence-sang/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	storage *services.StorageService
}

func NewAuthHandler() *AuthHandler {
	return &AuthHandler{storage: services.NewStorageService()}
}

// POST /api/v1/auth/register
func (h *AuthHandler) Register(c *fiber.Ctx) error {
	// Check if request is multipart/form-data (for hospital with license file)
	contentType := string(c.Request().Header.ContentType())
	isMultipart := len(contentType) >= 19 && contentType[:19] == "multipart/form-data"

	var req models.RegisterRequest

	if isMultipart {
		// Parse form data
		req.Email = c.FormValue("email")
		req.Password = c.FormValue("password")
		req.Role = models.Role(c.FormValue("role"))
		req.FirstName = c.FormValue("first_name")
		req.LastName = c.FormValue("last_name")
		req.Phone = c.FormValue("phone")
		req.BloodType = models.BloodType(c.FormValue("blood_type"))
		req.HospitalName = c.FormValue("hospital_name")

		// Parse latitude and longitude
		if lat := c.FormValue("latitude"); lat != "" {
			var err error
			req.Latitude, err = strconv.ParseFloat(lat, 64)
			if err != nil {
				return utils.ErrorResponse(c, 400, "Invalid latitude")
			}
		}
		if lng := c.FormValue("longitude"); lng != "" {
			var err error
			req.Longitude, err = strconv.ParseFloat(lng, 64)
			if err != nil {
				return utils.ErrorResponse(c, 400, "Invalid longitude")
			}
		}
	} else {
		// Parse JSON body
		if err := c.BodyParser(&req); err != nil {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
		}
	}

	req.Email = strings.TrimSpace(req.Email)
	if req.Email == "" || req.Password == "" || req.Role == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "email, password and role are required")
	}
	if req.Role != models.RoleDonor && req.Role != models.RoleHospital {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "role must be 'donor' or 'hospital'")
	}
	address, err := mail.ParseAddress(req.Email)
	if err != nil || address.Address != req.Email || len(req.Email) > 255 {
		return utils.ErrorResponse(c, 400, "Invalid email address")
	}
	if len(req.Password) < 8 || len(req.Password) > 72 {
		return utils.ErrorResponse(c, 400, "Password must contain 8 to 72 bytes")
	}
	if req.Role == models.RoleDonor && len(models.BloodCompatibility[req.BloodType]) == 0 {
		return utils.ErrorResponse(c, 400, "Valid blood_type is required for donors")
	}
	if !validCoordinates(req.Latitude, req.Longitude) {
		return utils.ErrorResponse(c, 400, "Invalid coordinates")
	}
	if len(req.FirstName) > 100 || len(req.LastName) > 100 || len(req.Phone) > 30 || len(req.HospitalName) > 255 {
		return utils.ErrorResponse(c, 400, "Profile field too long")
	}

	var existingID string
	err = database.DB.QueryRow("SELECT id FROM users WHERE email = $1", req.Email).Scan(&existingID)
	if err == nil {
		return utils.ErrorResponse(c, fiber.StatusConflict, "Email already registered")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error processing password")
	}

	userID := uuid.New().String()

	// For hospitals, blood_type should be NULL
	var bloodTypeValue interface{}
	if req.Role == models.RoleDonor {
		bloodTypeValue = string(req.BloodType)
	} else {
		bloodTypeValue = nil
	}

	_, err = database.DB.Exec(`
		INSERT INTO users (id, email, password_hash, role, first_name, last_name, phone, blood_type, latitude, longitude, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		userID, req.Email, string(hash), string(req.Role),
		req.FirstName, req.LastName, req.Phone,
		bloodTypeValue, req.Latitude, req.Longitude,
		string(models.StatusAvailable),
	)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error creating user: "+err.Error())
	}

	if req.Role == models.RoleHospital {
		hospitalName := req.HospitalName
		if hospitalName == "" {
			hospitalName = req.FirstName + " " + req.LastName + " Hospital"
		}
		licenseURL := ""
		licenseFile, uploadErr := utils.ExtractDocumentFile(c, "license", config.App.MaxUploadSize)
		if uploadErr == nil {
			licenseURL, err = h.storage.UploadFile(licenseFile, "licenses", userID)
			if err != nil {
				_, _ = database.DB.Exec("DELETE FROM users WHERE id = $1", userID)
				return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Unable to store the license document")
			}
		} else if _, presentErr := c.FormFile("license"); presentErr == nil {
			_, _ = database.DB.Exec("DELETE FROM users WHERE id = $1", userID)
			return utils.ErrorResponse(c, fiber.StatusBadRequest, uploadErr.Error())
		}
		verifyID := uuid.New().String()
		_, err = database.DB.Exec(`
			INSERT INTO hospital_verifications (id, user_id, hospital_name, license_url, is_verified)
			VALUES ($1,$2,$3,$4,false)`,
			verifyID, userID, hospitalName, licenseURL,
		)
		if err != nil {
			_, _ = database.DB.Exec("DELETE FROM users WHERE id = $1", userID)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Unable to create the hospital verification record")
		}
	}

	token, err := auth.GenerateToken(userID, req.Email, req.Role)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error generating token")
	}

	user := models.User{
		ID: userID, Email: req.Email, Role: req.Role,
		FirstName: req.FirstName, LastName: req.LastName,
		Phone: req.Phone, BloodType: req.BloodType,
		Status: models.StatusAvailable,
	}
	return utils.CreatedResponse(c, models.AuthResponse{Token: token, User: user})
}

// POST /api/v1/auth/login
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var req models.LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.Email == "" || req.Password == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "email and password are required")
	}

	var user models.User
	var bloodType sql.NullString
	err := database.DB.QueryRow(`
		SELECT id, email, password_hash, role, first_name, last_name, phone, blood_type, status, donation_count
		FROM users WHERE email = $1`, req.Email,
	).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Role,
		&user.FirstName, &user.LastName, &user.Phone,
		&bloodType, &user.Status, &user.DonationCount)

	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid credentials")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error: "+err.Error())
	}

	// Set blood type only if it's not NULL
	if bloodType.Valid {
		user.BloodType = models.BloodType(bloodType.String)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid credentials")
	}

	if req.FCMToken != "" {
		_, _ = database.DB.Exec("UPDATE users SET fcm_token=$1, updated_at=NOW() WHERE id=$2", req.FCMToken, user.ID)
	}

	token, err := auth.GenerateToken(user.ID, user.Email, user.Role)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Error generating token")
	}
	user.PasswordHash = ""
	return utils.SuccessResponse(c, models.AuthResponse{Token: token, User: user})
}

// GET /api/v1/auth/me
func (h *AuthHandler) Me(c *fiber.Ctx) error {
	userID := auth.GetUserID(c)
	if _, err := uuid.Parse(userID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid user id")
	}
	var user models.User
	var bloodType sql.NullString
	// Avoid prepared statements on some DB poolers (can cause flaky pq errors).
	err := database.DB.QueryRow(fmt.Sprintf(`
		SELECT id, email, role, first_name, last_name, phone, blood_type, latitude, longitude, CASE WHEN role='donor' AND status='busy' AND NOT EXISTS(SELECT 1 FROM alert_responses r JOIN alerts a ON a.id=r.alert_id WHERE r.donor_id=users.id AND r.status IN ('accepted','en_route') AND a.status='active' AND a.expires_at>NOW()) THEN 'available' ELSE status END, donation_count, created_at
		FROM users WHERE id = '%s'`, userID),
	).Scan(
		&user.ID, &user.Email, &user.Role, &user.FirstName, &user.LastName,
		&user.Phone, &bloodType, &user.Latitude, &user.Longitude,
		&user.Status, &user.DonationCount, &user.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "User not found")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Database error: "+err.Error())
	}

	// Set blood type only if it's not NULL
	if bloodType.Valid {
		user.BloodType = models.BloodType(bloodType.String)
	}

	return utils.SuccessResponse(c, user)
}

func validCoordinates(lat, lng float64) bool {
	return !math.IsNaN(lat) && !math.IsInf(lat, 0) && !math.IsNaN(lng) && !math.IsInf(lng, 0) && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}
