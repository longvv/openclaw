package bot

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"openclaw/b2b-agent/internal/types"
)

type RoundTripFunc func(req *http.Request) *http.Response

func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req), nil
}

func NewMockHTTPClient(fn RoundTripFunc) *http.Client {
	return &http.Client{Transport: RoundTripFunc(fn)}
}

func TestRaceCondition_ConcurrentLocks(t *testing.T) {
	client := NewClient(Config{})
	
	const messageID = "msg_123"
	const routines = 100
	
	var successCount int
	var mu sync.Mutex
	var wg sync.WaitGroup

	wg.Add(routines)

	for i := 0; i < routines; i++ {
		go func() {
			defer wg.Done()
			if client.AcquireLock(messageID) {
				mu.Lock()
				successCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if successCount != 1 {
		t.Fatalf("Race condition failed! Expected exactly 1 successful lock, got %d", successCount)
	}
}

func TestMutedCamps(t *testing.T) {
	client := NewClient(Config{})
	const adID = "act_999"

	if client.IsMuted(adID) {
		t.Errorf("expected clean slate to NOT be muted")
	}

	client.MuteCamp(adID, 12)
	if !client.IsMuted(adID) {
		t.Errorf("expected camp to be muted immediately")
	}

	client.MuteCamp(adID, -1)
	if client.IsMuted(adID) {
		t.Errorf("expected camp to bypass mute after expiration")
	}
}

func TestTelegramNetworkMock_Success(t *testing.T) {
	mockClient := NewMockHTTPClient(func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewBufferString(`{}`)),
		}
	})
	
	client := NewClient(Config{HTTPClient: mockClient})

	err := client.SendApprovalRequest(context.Background(), types.LLMResponse{
		Action: "kill",
		ID:     "ad_123",
		Reason: "Tested via Mock",
	})
	if err != nil {
		t.Fatalf("expected nil from mocked 200 response, got %v", err)
	}

	err = client.DeleteKeyboard(context.Background(), "chat_1", "msg_1")
	if err != nil {
		t.Fatalf("expected nil from mocked 200 response, got %v", err)
	}
}

func TestTelegramNetworkMock_FailureCodes(t *testing.T) {
	mockClient := NewMockHTTPClient(func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: 400, // Simulating Telegram rejecting request
			Body:       io.NopCloser(bytes.NewBufferString(`{"error": "bad request"}`)),
		}
	})
	
	client := NewClient(Config{HTTPClient: mockClient})

	err := client.SendApprovalRequest(context.Background(), types.LLMResponse{
		Action: "scale",
	})
	if err == nil {
		t.Fatalf("expected error from mocked 400 response, got nil")
	}
}
