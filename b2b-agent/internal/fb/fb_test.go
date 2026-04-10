package fb

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"openclaw/b2b-agent/internal/types"
)

// RoundTripFunc allows us to inject arbitrary responses without standing up a real server.
type RoundTripFunc func(req *http.Request) *http.Response

func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req), nil
}

func NewTestClient(fn RoundTripFunc) *http.Client {
	return &http.Client{
		Transport: RoundTripFunc(fn),
	}
}

func TestGetLiveAdSets_SuccessExtraction(t *testing.T) {
	// Represents highly nested JSON from Facebook
	mockJSON := `{
		"data": [
			{
				"id": "111",
				"name": "Live Target 1",
				"campaign": { "name": "Big Event [LIVE] Promo" },
				"insights": {
					"data": [{"spend": "12.50", "cpp": "4.20", "clicks": "50"}]
				}
			},
			{
				"id": "222",
				"name": "Evergreen Post",
				"campaign": { "name": "Always on [POST] Ignore me" },
				"insights": {
					"data": [{"spend": "5.00"}]
				}
			}
		]
	}`

	httpClient := NewTestClient(func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewBufferString(mockJSON)),
			Header:     make(http.Header),
		}
	})

	client := NewClient(Config{
		AccessToken: "fake",
		AdAccountID: "fake",
		HTTPClient:  httpClient,
	})

	ctx := context.Background()
	results, err := client.GetLiveAdSets(ctx)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	// TDD Assertions
	if len(results) != 1 {
		t.Fatalf("expected 1 result (filtered by [LIVE]), got %d", len(results))
	}

	ad := results[0]
	if ad.ID != "111" {
		t.Errorf("expected ID 111, got %s", ad.ID)
	}
	if ad.Spend != 12.50 {
		t.Errorf("expected Spend 12.50, got %f", ad.Spend)
	}
	if ad.CPA != 4.20 {
		t.Errorf("expected CPA 4.20, got %f", ad.CPA)
	}
	if ad.Clicks != 50 {
		t.Errorf("expected 50 clicks, got %d", ad.Clicks)
	}
}

func TestExponentialBackoff_429Retry(t *testing.T) {
	attempts := 0

	httpClient := NewTestClient(func(req *http.Request) *http.Response {
		attempts++
		if attempts < 3 {
			// First two attempts hit Rate Limit
			return &http.Response{
				StatusCode: 429,
				Body:       io.NopCloser(bytes.NewBufferString(`{"error": "Too Many Requests"}`)),
				Header:     make(http.Header),
			}
		}
		// Third attempt succeeds
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewBufferString(`{}`)),
			Header:     make(http.Header),
		}
	})

	client := NewClient(Config{
		AccessToken: "fake",
		AdAccountID: "fake",
		HTTPClient:  httpClient,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Should block, recover, and eventually return nil error for PauseAdSet
	err := client.PauseAdSet(ctx, "test_ad")
	
	if err != nil {
		t.Fatalf("expected robust backoff to succeed, got %v", err)
	}
	if attempts != 3 {
		t.Errorf("expected 3 network attempts, got %d", attempts)
	}
}

func TestPermanentError_400(t *testing.T) {
	httpClient := NewTestClient(func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: 400,
			Body:       io.NopCloser(bytes.NewBufferString(`{"error": "Bad Request"}`)),
			Header:     make(http.Header),
		}
	})

	client := NewClient(Config{HTTPClient: httpClient})

	err := client.ScaleBudget(context.Background(), "ad", 100.0)
	if err == nil {
		t.Fatal("expected permanent API error, got nil")
	}
}
