package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"urgence-sang/internal/config"
)

type DonorForAI struct {
	ID        string  `json:"id"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	History   int     `json:"history"`
	BloodType string  `json:"blood_type"`
}

type AIRequest struct {
	HospitalLoc struct {
		Lat float64 `json:"lat"`
		Lng float64 `json:"lng"`
	} `json:"hospital_loc"`
	Donors []DonorForAI `json:"donors"`
}

type AIResponse struct {
	// The Python service returns "ranked_ids". Keep backward compatibility with
	// earlier names too.
	RankedIDs    []string `json:"ranked_ids"`
	RankedDonors []string `json:"ranked_donor_ids"`
}

type AIService struct {
	serviceURL string
	token      string
	client     *http.Client
}

func NewAIService() *AIService {
	return &AIService{
		serviceURL: config.App.AIServiceURL,
		token:      config.App.AIRankToken,
		client:     &http.Client{Timeout: 10 * time.Second},
	}
}

// RankDonors sends donor list to the Python AI service for scoring.
// Falls back to the original order if the AI service is unavailable.
func (s *AIService) RankDonors(req AIRequest) ([]string, error) {
	fallback := func() []string {
		ids := make([]string, len(req.Donors))
		for i, d := range req.Donors {
			ids[i] = d.ID
		}
		return ids
	}

	if s.serviceURL == "" {
		return fallback(), errors.New("ranking service unavailable or invalid")
	}

	body, err := json.Marshal(req)
	if err != nil {
		return fallback(), fmt.Errorf("marshaling AI request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(
		context.Background(), http.MethodPost,
		s.serviceURL+"/rank", bytes.NewReader(body),
	)
	if err != nil {
		return fallback(), errors.New("ranking service unavailable or invalid")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if s.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.token)
	}

	resp, err := s.client.Do(httpReq)
	if err != nil {
		return fallback(), errors.New("ranking service unavailable or invalid")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fallback(), fmt.Errorf("ranking service status %d", resp.StatusCode)
	}

	var aiResp AIResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&aiResp); err != nil {
		return fallback(), errors.New("ranking service unavailable or invalid")
	}
	ranked := aiResp.RankedDonors
	if len(ranked) == 0 {
		ranked = aiResp.RankedIDs
	}
	if len(ranked) == 0 {
		return fallback(), errors.New("ranking service unavailable or invalid")
	}
	if len(ranked) != len(req.Donors) {
		return fallback(), errors.New("ranking service returned wrong number of donors")
	}
	valid := map[string]bool{}
	for _, d := range req.Donors {
		valid[d.ID] = true
	}
	for _, id := range ranked {
		if !valid[id] {
			return fallback(), errors.New("invalid or repeated ranked donor")
		}
		delete(valid, id)
	}
	return ranked, nil
}
