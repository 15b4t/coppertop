// Package provider selects the assistant's Model implementation from the environment, in one place shared by
// the server and the eval CLI. Swapping providers is an adapter plus a case here (agent contract 3.1).
package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/gemini"
)

// ModelFromEnv builds the configured model. There is no default model id: it must be set explicitly.
func ModelFromEnv() (assistant.Model, error) {
	p := os.Getenv("ASSISTANT_PROVIDER")
	if p == "" {
		p = "gemini"
	}
	switch p {
	case "gemini":
		key, name := os.Getenv("GEMINI_API_KEY"), os.Getenv("ASSISTANT_MODEL")
		if key == "" || name == "" {
			return nil, errors.New("GEMINI_API_KEY and ASSISTANT_MODEL must both be set")
		}
		return assistant.WithRetry(&gemini.Client{APIKey: key, ModelName: name}, assistant.DefaultRetryPolicy), nil
	}
	return nil, fmt.Errorf("unknown ASSISTANT_PROVIDER %q", p)
}

type priceJSON struct {
	InPerM       float64 `json:"in_per_m"`
	OutPerM      float64 `json:"out_per_m"`
	CachedInPerM float64 `json:"cached_in_per_m"`
}

// PricesFromEnv parses ASSISTANT_PRICES (USD per million tokens, keyed by Model.ID()). Empty is fine.
func PricesFromEnv() (budget.Prices, error) {
	prices := budget.Prices{}
	raw := os.Getenv("ASSISTANT_PRICES")
	if raw == "" {
		return prices, nil
	}
	var m map[string]priceJSON
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("bad ASSISTANT_PRICES: %w", err)
	}
	for id, p := range m {
		prices[id] = budget.Price{InPerM: p.InPerM, OutPerM: p.OutPerM, CachedInPerM: p.CachedInPerM}
	}
	return prices, nil
}
