package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"openclaw/b2b-agent/internal/types"
)

type ILLMClient interface {
	CallAI(ctx context.Context, ad types.AdSet, fallback bool) (types.LLMResponse, error)
}

type Config struct {
	OpenRouterKey string
	PrimaryModel  string
	FallbackModel string
	HTTPClient    *http.Client
}

type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{cfg: cfg}
}

// ORRequest is the OpenRouter/OpenAI API request format
type ORRequest struct {
	Model          string            `json:"model"`
	Messages       []ORMessage       `json:"messages"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type ORMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ORResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// CallAI connects to the OpenRouter gateway and enforces JSON output schemas.
func (c *Client) CallAI(ctx context.Context, ad types.AdSet, fallback bool) (types.LLMResponse, error) {
	modelToUse := c.cfg.PrimaryModel
	if fallback {
		modelToUse = c.cfg.FallbackModel
	}

	prompt := fmt.Sprintf(`Analyze this Livestream Adset JSON: {"id": "%s", "spend": %f, "cpa": %f, "clicks": %d}. Respond ONLY in valid JSON matches {"action": "kill"|"scale"|"skip", "id": "%s", "reason": "..."}`, ad.ID, ad.Spend, ad.CPA, ad.Clicks, ad.ID)

	reqPayload := ORRequest{
		Model: modelToUse,
		Messages: []ORMessage{
			{Role: "system", Content: "You are the Live Ads Watchdog. Comply with the rules in SKILL.md. Return JSON only."},
			{Role: "user", Content: prompt},
		},
		ResponseFormat: map[string]string{"type": "json_object"},
	}

	body, _ := json.Marshal(reqPayload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://openrouter.ai/api/v1/chat/completions", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenRouterKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.cfg.HTTPClient.Do(req)
	
	// Fallback Route: If HTTP fails completely or returning 5xx Gateway errors
	if err != nil || resp.StatusCode >= 500 {
		if !fallback && c.cfg.FallbackModel != "" {
			return c.CallAI(ctx, ad, true) // Initiate Recursive Override
		}
		if err != nil {
			return types.LLMResponse{}, err
		}
		return types.LLMResponse{}, fmt.Errorf("llm api error: %d", resp.StatusCode)
	}
	defer resp.Body.Close()

	var out ORResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		if !fallback && c.cfg.FallbackModel != "" {
			return c.CallAI(ctx, ad, true) 
		}
		return types.LLMResponse{}, err
	}

	if len(out.Choices) == 0 {
		return types.LLMResponse{}, fmt.Errorf("no response choices returned from LLM")
	}

	rawJSON := []byte(out.Choices[0].Message.Content)
	var result types.LLMResponse
	
	// Fallback Route: If the model hallucinated syntax
	if err := json.Unmarshal(rawJSON, &result); err != nil {
		if !fallback && c.cfg.FallbackModel != "" {
			return c.CallAI(ctx, ad, true)
		}
		return types.LLMResponse{}, fmt.Errorf("llm hallucinated invalid json format: %v", err)
	}

	return result, nil
}
