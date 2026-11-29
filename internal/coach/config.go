package coach

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/genai"
)

// FromEnv builds the coach from the settings GEMINI_API_KEY (a secret) and
// COACH_MODEL (the model ID, picked by the eval: config, not code). With
// either one unset the coach is off: on reports false and every analysis
// gets the template fallback.
func FromEnv(ctx context.Context, getenv func(string) string) (c *Coach, on bool, err error) {
	key, id := strings.TrimSpace(getenv("GEMINI_API_KEY")), strings.TrimSpace(getenv("COACH_MODEL"))
	if key == "" || id == "" {
		return &Coach{}, false, nil
	}
	if !strings.HasPrefix(id, "gemini-") {
		return nil, false, fmt.Errorf("coach: COACH_MODEL %q is not a Gemini model ID", id)
	}
	m, err := gemini.NewModel(ctx, id, &genai.ClientConfig{APIKey: key, Backend: genai.BackendGeminiAPI})
	if err != nil {
		return nil, false, fmt.Errorf("coach: %w", err)
	}
	return &Coach{Model: m}, true, nil
}
