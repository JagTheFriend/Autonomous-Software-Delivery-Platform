package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Fake is a scripted client for tests and ASDP_LLM=fake demos.
type Fake struct {
	mu        sync.Mutex
	Handler   func(Request) (string, error)
	Responses []string
	Requests  []Request
}

func (f *Fake) Complete(_ context.Context, req Request) (Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, req)

	var text string
	var err error
	switch {
	case f.Handler != nil:
		text, err = f.Handler(req)
	case len(f.Responses) > 0:
		text = f.Responses[0]
		f.Responses = f.Responses[1:]
	default:
		err = errors.New("fake llm has no scripted response")
	}
	if err != nil {
		return Response{}, err
	}
	return Response{Text: text, Usage: Usage{}}, nil
}

func (f *Fake) Calls() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.Requests...)
}

// Demo returns a deterministic client for ASDP_LLM=fake. It produces a small
// plan, a failing test, and the file that makes the test pass, so the whole
// pipeline can be exercised without an API key.
func Demo() *Fake {
	return &Fake{Handler: func(req Request) (string, error) {
		switch {
		case strings.Contains(req.System, "TASK:plan"):
			return `{"goals":[{"title":"Implement the requested feature","prompt":"Implement the requested feature in this Go repository.","acceptance_criteria":["The requested behaviour is available"],"depends_on":[],"expected_files":[]}]}`, nil
		case strings.Contains(req.System, "TASK:tests"):
			return `{"tests":[{"name":"feature marker exists","file_path":"feature_test.go","acceptance_criterion":"The requested behaviour is available","content":"package main\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestFeatureMarker(t *testing.T) {\n\tif _, err := os.Stat(\"feature.txt\"); err != nil {\n\t\tt.Fatalf(\"feature.txt is missing: %v\", err)\n\t}\n}\n"}]}`, nil
		case strings.Contains(req.System, "TASK:implement"):
			return `{"files":[{"path":"feature.txt","content":"implemented\n"}],"summary":"Added the feature marker."}`, nil
		case strings.Contains(req.System, "TASK:resolve"):
			return `{"files":[],"summary":"No automated resolution available in demo mode."}`, nil
		default:
			return "", fmt.Errorf("demo llm does not understand request: %s", firstLine(req.System))
		}
	}}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
