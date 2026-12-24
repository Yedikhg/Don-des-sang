package services

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"urgence-sang/internal/config"
)

func TestRankingFailureReturnsOriginalOrderAndError(t *testing.T) {
	req := AIRequest{Donors: []DonorForAI{{ID: "first"}, {ID: "second"}}}
	for _, tc := range []struct {
		status int
		body   string
	}{{500, `{"ranked_ids":["second","first"]}`}, {200, `{"ranked_ids":["foreign","first"]}`}, {200, `{"ranked_ids":["first","first"]}`}, {200, `bad JSON`}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		config.App = &config.Config{AIServiceURL: s.URL}
		ids, err := NewAIService().RankDonors(req)
		s.Close()
		if err == nil || !reflect.DeepEqual(ids, []string{"first", "second"}) {
			t.Fatalf("status %d: expected fallback and error, got %v err=%v", tc.status, ids, err)
		}
	}
}
func TestRankingUsesOptionalBearerAndAcceptsPermutation(t *testing.T) {
	req := AIRequest{Donors: []DonorForAI{{ID: "first"}, {ID: "second"}}}
	header := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"ranked_ids":["second","first"]}`))
	}))
	defer s.Close()
	config.App = &config.Config{AIServiceURL: s.URL, AIRankToken: "fixture-token"}
	ids, err := NewAIService().RankDonors(req)
	if err != nil || !reflect.DeepEqual(ids, []string{"second", "first"}) || header != "Bearer fixture-token" {
		t.Fatalf("ranked=%v err=%v correct bearer=%t", ids, err, header == "Bearer fixture-token")
	}
}
