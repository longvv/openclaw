package fb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"openclaw/b2b-agent/internal/types"

	"github.com/cenkalti/backoff/v4"
)

// GraphAPIURL is the base URL for Facebook Graph API
const GraphAPIURL = "https://graph.facebook.com/v20.0"

// IFacebookClient defines the boundary for Facebook operations.
type IFacebookClient interface {
	GetLiveAdSets(ctx context.Context) ([]types.AdSet, error)
	PauseAdSet(ctx context.Context, adsetID string) error
	ScaleBudget(ctx context.Context, adsetID string, newBudget float64) error
}

type Config struct {
	AccessToken string
	AdAccountID string
	HTTPClient  *http.Client
}

type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{cfg: cfg}
}

// doRequest performs an HTTP request wrapped in logic for contextual timeouts and 429 Exponential Backoff.
func (c *Client) doRequest(ctx context.Context, method, url string, body io.Reader) ([]byte, error) {
	var respBody []byte

	// Setup backoff strategy
	b := backoff.NewExponentialBackOff()
	b.InitialInterval = 2 * time.Second
	b.MaxElapsedTime = 30 * time.Second

	operation := func() error {
		req, err := http.NewRequestWithContext(ctx, method, url, body)
		if err != nil {
			return backoff.Permanent(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.cfg.HTTPClient.Do(req)
		if err != nil {
			// Network error, let backoff retry
			return err
		}
		defer resp.Body.Close()

		respBody, err = io.ReadAll(resp.Body)
		if err != nil {
			return err
		}

		// Handle Rate Limit explicitly
		if resp.StatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("rate limited: %s", string(respBody))
		}

		// Permanent error for 400s or other 500s (could refine 5xx to retry as well)
		if resp.StatusCode >= 400 {
			return backoff.Permanent(fmt.Errorf("api error %d: %s", resp.StatusCode, string(respBody)))
		}

		return nil
	}

	err := backoff.Retry(operation, backoff.WithContext(b, ctx))
	if err != nil {
		return nil, fmt.Errorf("doRequest failed after retries: %v", err)
	}

	return respBody, nil
}

// fbAdSetResponse maps the raw Graph API nested JSON specifically for parsing extraction.
type fbAdSetResponse struct {
	Data []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Campaign struct {
			Name string `json:"name"`
		} `json:"campaign"`
		Insights struct {
			Data []struct {
				Spend  string `json:"spend"`
				CPA    string `json:"cpp"` // Cost per purchase/lead abstraction
				Clicks string `json:"clicks"`
			} `json:"data"`
		} `json:"insights"`
	} `json:"data"`
}

// GetLiveAdSets queries Meta for active adsets inside campaigns containing "[LIVE]".
func (c *Client) GetLiveAdSets(ctx context.Context) ([]types.AdSet, error) {
	// A dummy complex Graph edge URL to show structure.
	url := fmt.Sprintf("%s/%s/adsets?fields=id,name,campaign{name},insights.date_preset(today){spend,cpp,clicks}&access_token=%s", GraphAPIURL, c.cfg.AdAccountID, c.cfg.AccessToken)

	raw, err := c.doRequest(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	var fbResp fbAdSetResponse
	if err := json.Unmarshal(raw, &fbResp); err != nil {
		return nil, fmt.Errorf("failed to decode meta response: %v", err)
	}

	var results []types.AdSet
	for _, rawAd := range fbResp.Data {
		// Strict inclusion constraint based on Task requirement
		if !strings.Contains(rawAd.Campaign.Name, "[LIVE]") {
			continue
		}

		// Minification Mapping
		ad := types.AdSet{
			ID:   rawAd.ID,
			Name: rawAd.Name,
		}

		// Extract nested insights safely
		if len(rawAd.Insights.Data) > 0 {
			in := rawAd.Insights.Data[0]
			fmt.Sscanf(in.Spend, "%f", &ad.Spend)
			fmt.Sscanf(in.CPA, "%f", &ad.CPA)
			fmt.Sscanf(in.Clicks, "%d", &ad.Clicks)
		}

		results = append(results, ad)
	}

	return results, nil
}

func (c *Client) PauseAdSet(ctx context.Context, adsetID string) error {
	url := fmt.Sprintf("%s/%s?status=PAUSED&access_token=%s", GraphAPIURL, adsetID, c.cfg.AccessToken)
	_, err := c.doRequest(ctx, http.MethodPost, url, nil)
	return err
}

func (c *Client) ScaleBudget(ctx context.Context, adsetID string, newBudget float64) error {
	// Scale budget API representation
	url := fmt.Sprintf("%s/%s?daily_budget=%v&access_token=%s", GraphAPIURL, adsetID, int(newBudget*100), c.cfg.AccessToken)
	_, err := c.doRequest(ctx, http.MethodPost, url, nil)
	return err
}
