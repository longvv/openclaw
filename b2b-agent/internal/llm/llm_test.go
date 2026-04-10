package llm

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"openclaw/b2b-agent/internal/types"
)

type MockTransport struct {
	ReqFunc func(req *http.Request) *http.Response
}

func (m *MockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return m.ReqFunc(req), nil
}

func TestCallAI_Success(t *testing.T) {
	mockJSON := `{"choices": [{"message": {"content": "{\"action\":\"kill\",\"id\":\"123\",\"reason\":\"CPA is too high\"}"}}]}`

	mockClient := &http.Client{
		Transport: &MockTransport{
			ReqFunc: func(req *http.Request) *http.Response {
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(bytes.NewBufferString(mockJSON)),
				}
			},
		},
	}

	client := NewClient(Config{
		PrimaryModel: "openai/gpt-4o-mini",
		HTTPClient:   mockClient,
	})

	ad := types.AdSet{ID: "123", Spend: 20, CPA: 15, Clicks: 2}
	resp, err := client.CallAI(context.Background(), ad, false)
	
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if resp.Action != "kill" {
		t.Errorf("expected action 'kill', got '%s'", resp.Action)
	}
}

func TestCallAI_Fallback_On_503(t *testing.T) {
	var callCount int

	mockClient := &http.Client{
		Transport: &MockTransport{
			ReqFunc: func(req *http.Request) *http.Response {
				callCount++
				
				// Read req body to capture requested model
				bodyBytes, _ := io.ReadAll(req.Body)
				req.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

				if callCount == 1 {
					// Simulate 503 for Primary model
					if !strings.Contains(string(bodyBytes), "primary-model") {
						t.Errorf("expected primary model on first call")
					}
					return &http.Response{
						StatusCode: 503,
						Body:       io.NopCloser(bytes.NewBufferString(`{"error": "Gateway Timeout"}`)),
					}
				}

				// Simulate 200 for Secondary fallback model
				if !strings.Contains(string(bodyBytes), "fallback-model") {
					t.Errorf("expected fallback model on second call")
				}
				mockJSON := `{"choices": [{"message": {"content": "{\"action\":\"scale\",\"id\":\"ad_1\",\"reason\":\"Fallback success\"}"}}]}`
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(bytes.NewBufferString(mockJSON)),
				}
			},
		},
	}

	client := NewClient(Config{
		PrimaryModel:  "primary-model",
		FallbackModel: "fallback-model",
		HTTPClient:    mockClient,
	})

	ad := types.AdSet{ID: "ad_1"}
	resp, err := client.CallAI(context.Background(), ad, false)

	if err != nil {
		t.Fatalf("expected fallback to succeed, got error: %v", err)
	}
	if resp.Action != "scale" {
		t.Fatalf("expected fallback response 'scale', got '%s'", resp.Action)
	}
	if callCount != 2 {
		t.Fatalf("expected exactly 2 HTTP calls (primary failed, fallback succeeded), got %d", callCount)
	}
}

func TestCallAI_Fallback_On_Hallucinated_JSON(t *testing.T) {
	var callCount int
	mockClient := &http.Client{
		Transport: &MockTransport{
			ReqFunc: func(req *http.Request) *http.Response {
				callCount++
				if callCount == 1 {
					// Simulate Primary model returning invalid plain text instead of JSON
					badJSON := `{"choices": [{"message": {"content": "I think we should kill it because it's too expensive!"}}]}`
					return &http.Response{
						StatusCode: 200,
						Body:       io.NopCloser(bytes.NewBufferString(badJSON)),
					}
				}
				
				// Secondary gets it right
				validJSON := `{"choices": [{"message": {"content": "{\"action\":\"kill\",\"id\":\"ad_1\",\"reason\":\"Valid JSON fallback\"}"}}]}`
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(bytes.NewBufferString(validJSON)),
				}
			},
		},
	}

	client := NewClient(Config{
		PrimaryModel:  "primary-model",
		FallbackModel: "fallback-model",
		HTTPClient:    mockClient,
	})

	resp, err := client.CallAI(context.Background(), types.AdSet{ID: "ad_1"}, false)
	if err != nil {
		t.Fatalf("expected fallback to succeed over corrupted json, got error: %v", err)
	}
	if resp.Action != "kill" {
		t.Fatalf("expected fallback to hit action 'kill'")
	}
}
