package services

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"urgence-sang/internal/database"
	"urgence-sang/pkg/utils"
)

// StorageService deliberately stores private files in the database; no public bucket fallback.
type StorageService struct{}

func NewStorageService() *StorageService { return &StorageService{} }
func (s *StorageService) UploadFile(file *utils.UploadedFile, bucket, ownerID string) (string, error) {
	base := strings.TrimRight(os.Getenv("PUBLIC_API_URL"), "/")
	if base == "" || database.DB == nil {
		return "", fmt.Errorf("private file storage is not configured")
	}
	if bucket != "licenses" && bucket != "alert-videos" {
		return "", fmt.Errorf("invalid file bucket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err := database.DB.ExecContext(ctx, `INSERT INTO uploaded_files(owner_id,bucket,stored_name,content_type,data) VALUES($1,$2,$3,$4,$5)`, ownerID, bucket, file.StoredName, file.ContentType, file.Data)
	if err != nil {
		return "", fmt.Errorf("persisting uploaded file: %w", err)
	}
	return base + "/api/v1/files/" + bucket + "/" + url.PathEscape(file.StoredName), nil
}
