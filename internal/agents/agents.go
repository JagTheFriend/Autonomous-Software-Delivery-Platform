// Package agents contains the LLM-backed judgment calls. Everything else in
// ASDP is deterministic Go.
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"jagthefriend/ocds/internal/llm"
)

var ErrInvalidOutput = errors.New("invalid agent output")

// extractJSON accepts raw JSON, fenced JSON, or JSON surrounded by prose.
func extractJSON(text string, v any) error {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	start := strings.IndexByte(text, '{')
	end := strings.LastIndexByte(text, '}')
	if start < 0 || end <= start {
		return fmt.Errorf("%w: no JSON object found", ErrInvalidOutput)
	}
	dec := json.NewDecoder(strings.NewReader(text[start : end+1]))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidOutput, err)
	}
	return nil
}

func untrusted(label, body string) string {
	return "<untrusted_input source=\"" + label + "\">\n" + strings.TrimSpace(body) + "\n</untrusted_input>"
}

func complete(ctx context.Context, client llm.Client, system string, maxTokens int, user string) (llm.Response, error) {
	return client.Complete(ctx, llm.Request{
		System:      system,
		Messages:    []llm.Message{{Role: "user", Content: user}},
		MaxTokens:   maxTokens,
		Temperature: 0.2,
	})
}
