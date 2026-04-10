package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"openclaw/b2b-agent/internal/types"
)

// ITelegramClient provides an interface for mocking Telegram alerts
type ITelegramClient interface {
	SendApprovalRequest(ctx context.Context, advice types.LLMResponse) error
	DeleteKeyboard(ctx context.Context, chatID, messageID string) error
	
	// Memory Handlers
	AcquireLock(messageID string) bool
	MuteCamp(adsetID string, hours int)
	IsMuted(adsetID string) bool
}

type Config struct {
	BotToken   string
	ChatID     string
	HTTPClient *http.Client
}

type Client struct {
	cfg           Config
	callbackLocks sync.Map // messageID -> bool
	mutedCamps    sync.Map // adsetID -> time.Time
}

func NewClient(cfg Config) *Client {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &Client{
		cfg: cfg,
	}
}

// Memory Handlers

func (c *Client) AcquireLock(messageID string) bool {
	// LoadOrStore guarantees atomic race-free concurrency.
	_, loaded := c.callbackLocks.LoadOrStore(messageID, true)
	// If NOT loaded, it means we are the first to set it -> Return true (Lock acquired).
	return !loaded
}

func (c *Client) MuteCamp(adsetID string, hours int) {
	c.mutedCamps.Store(adsetID, time.Now().Add(time.Duration(hours)*time.Hour))
}

func (c *Client) IsMuted(adsetID string) bool {
	val, ok := c.mutedCamps.Load(adsetID)
	if !ok {
		return false
	}
	expiry := val.(time.Time)
	if time.Now().After(expiry) {
		c.mutedCamps.Delete(adsetID)
		return false
	}
	return true
}

// Telegram Network API

func (c *Client) SendApprovalRequest(ctx context.Context, advice types.LLMResponse) error {
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", c.cfg.BotToken)
	
	emoji := "📈"
	actionText := "DUYỆT TĂNG NGÂN SÁCH"
	if advice.Action == "kill" {
		emoji = "🛑"
		actionText = "DUYỆT TẮT CAMP"
	}

	text := fmt.Sprintf("%s Yêu Cầu Từ AI:\nID: %s\nLý do: %s", emoji, advice.ID, advice.Reason)
	
	// Inline Keyboard format for Telegram
	payload := map[string]interface{}{
		"chat_id": c.cfg.ChatID,
		"text":    text,
		"reply_markup": map[string]interface{}{
			"inline_keyboard": [][]map[string]string{
				{
					{"text": actionText, "callback_data": fmt.Sprintf("%s_%s", advice.Action, advice.ID)},
					{"text": "BỎ QUA (Mute 12h)", "callback_data": fmt.Sprintf("mute_%s", advice.ID)},
				},
			},
		},
	}

	body, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram api error: %d", resp.StatusCode)
	}

	return nil
}

func (c *Client) DeleteKeyboard(ctx context.Context, chatID, messageID string) error {
	url := fmt.Sprintf("https://api.telegram.org/bot%s/editMessageReplyMarkup", c.cfg.BotToken)
	
	payload := map[string]interface{}{
		"chat_id":    chatID,
		"message_id": messageID,
		// Empty reply_markup deletes it
		"reply_markup": map[string]interface{}{},
	}

	body, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}
