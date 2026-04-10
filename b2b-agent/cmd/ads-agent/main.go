package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"openclaw/b2b-agent/internal/bot"
	"openclaw/b2b-agent/internal/fb"
	"openclaw/b2b-agent/internal/llm"
)

func main() {
	// Initialize Clients via standard 12-factor Environment Injection
	fbClient := fb.NewClient(fb.Config{
		AccessToken: os.Getenv("FB_ACCESS_TOKEN"),
		AdAccountID: os.Getenv("FB_AD_ACCOUNT_ID"),
	})

	botClient := bot.NewClient(bot.Config{
		BotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		ChatID:   os.Getenv("TELEGRAM_CHAT_ID"),
	})

	llmClient := llm.NewClient(llm.Config{
		OpenRouterKey: os.Getenv("OPENROUTER_API_KEY"),
		PrimaryModel:  "openai/gpt-4o-mini",
		FallbackModel: "google/gemini-2.0-flash-exp",
	})

	// Graceful Context Interceptor (Catches Ctrl+C or Docker Stop signals)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Pure Single-Thread Orchestration
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	// Memory Map to implement the "Zero-Waste Filter"
	lastSpendMap := sync.Map{}

	log.Println("[WATCHDOG] Gated. Polling Meta every 5 minutes...")

	// Initial sweep on boot
	runWatchdogCycle(ctx, fbClient, botClient, llmClient, &lastSpendMap)

	for {
		select {
		case <-ctx.Done():
			log.Println("[WATCHDOG] Received shutdown signal. Saving states and terminating gracefully...")
			return
		case <-ticker.C:
			runWatchdogCycle(ctx, fbClient, botClient, llmClient, &lastSpendMap)
		}
	}
}

func runWatchdogCycle(ctx context.Context, apiFB fb.IFacebookClient, apiTele bot.ITelegramClient, apiLLM llm.ILLMClient, spendTracker *sync.Map) {
	log.Println("--- Watchdog Sweeping ---")
	
	// Track 1: Network Extraction
	adsets, err := apiFB.GetLiveAdSets(ctx)
	if err != nil {
		log.Printf("[ERR] Facebook Edge Error: %v", err)
		return
	}

	for _, ad := range adsets {
		// Track 2 Protection: Is Muted by Human?
		if apiTele.IsMuted(ad.ID) {
			log.Printf("Adset %s is Muted. Bypassing.", ad.ID)
			continue
		}

		// Core Mechanism: Minimum Variance Barrier
		prevSpendVal, exists := spendTracker.Load(ad.ID)
		if exists {
			prevSpend := prevSpendVal.(float64)
			// Only consult LLM if > $1.00 has been spent since last check to save token costs
			if ad.Spend-prevSpend < 1.0 {
				continue
			}
		}
		spendTracker.Store(ad.ID, ad.Spend)

		// Track 3: The LLM Engine
		advice, err := apiLLM.CallAI(ctx, ad, false)
		if err != nil {
			log.Printf("[ERR] LLM Fallback Failed for %s: %v", ad.ID, err)
			continue
		}

		if advice.Action == "skip" {
			continue // AI explicitly opted to ignore
		}

		// Hook back to Track 2: HITL Delivery
		err = apiTele.SendApprovalRequest(ctx, advice)
		if err != nil {
			log.Printf("[ERR] Telegram Delivery Failed: %v", err)
		}
	}
}
