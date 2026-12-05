// Package llm is the narrow interface the agents use for judgment calls.
package llm

import (
	"context"
	"errors"
	"math"
)

var ErrEmptyResponse = errors.New("llm returned no text")

type Message struct {
	Role    string
	Content string
}

type Request struct {
	System      string
	Messages    []Message
	MaxTokens   int
	Temperature float64
}

type Usage struct {
	InputTokens  int
	OutputTokens int
	CostMicros   int64
}

type Response struct {
	Text  string
	Usage Usage
}

type Client interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

type Pricing struct {
	InputPerMTok  float64
	OutputPerMTok float64
}

func (p Pricing) CostMicros(inputTokens, outputTokens int) int64 {
	cost := float64(inputTokens)*p.InputPerMTok + float64(outputTokens)*p.OutputPerMTok
	if cost <= 0 {
		return 0
	}
	return int64(math.Round(cost))
}
