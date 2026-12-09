package projects

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/domain"
)

func TestResolveLimits(t *testing.T) {
	t.Parallel()
	s := &Service{
		defaults: domain.Limits{MaxTimeSeconds: 100, MaxCostMicros: 1000, MaxAttemptsPerGoal: 3},
		max:      domain.Limits{MaxTimeSeconds: 200, MaxCostMicros: 2000, MaxAttemptsPerGoal: 5},
	}

	got, err := s.resolveLimits(nil)
	require.NoError(t, err)
	assert.Equal(t, s.defaults, got)

	got, err = s.resolveLimits(&domain.Limits{MaxTimeSeconds: 150, MaxCostMicros: 1500, MaxAttemptsPerGoal: 4})
	require.NoError(t, err)
	assert.Equal(t, domain.Limits{MaxTimeSeconds: 150, MaxCostMicros: 1500, MaxAttemptsPerGoal: 4}, got)

	_, err = s.resolveLimits(&domain.Limits{MaxTimeSeconds: 201})
	assert.True(t, errors.Is(err, ErrInvalidLimits))

	_, err = s.resolveLimits(&domain.Limits{MaxCostMicros: 2001})
	assert.True(t, errors.Is(err, ErrInvalidLimits))

	_, err = s.resolveLimits(&domain.Limits{MaxAttemptsPerGoal: 6})
	assert.True(t, errors.Is(err, ErrInvalidLimits))
}

func TestRequestHash(t *testing.T) {
	t.Parallel()
	in := CreateInput{
		Name:        "hello",
		Description: "a service",
		Prompt:      "build it",
		Autonomy:    domain.AutonomyGated,
		RepoURL:     "https://github.com/example/repo.git",
	}
	limits := domain.Limits{MaxTimeSeconds: 10, MaxCostMicros: 20, MaxAttemptsPerGoal: 1}

	first, err := requestHash(in, limits)
	require.NoError(t, err)
	second, err := requestHash(in, limits)
	require.NoError(t, err)
	assert.Equal(t, first, second)

	in.Prompt = "build something else"
	third, err := requestHash(in, limits)
	require.NoError(t, err)
	assert.NotEqual(t, first, third)
}

func TestValidateRepoURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url string
		ok  bool
	}{
		{"", true},
		{"https://github.com/example/repo.git", true},
		{"ssh://git@github.com/example/repo.git", true},
		{"git@github.com:example/repo.git", true},
		{"http://example.com/repo.git", false},
		{"file:///etc/passwd", false},
		{"https://user:secret@example.com/repo.git", false},
		{"https://example.com/repo\n.git", false},
	}
	for _, tc := range tests {
		err := validateRepoURL(tc.url)
		if tc.ok {
			assert.NoError(t, err, tc.url)
		} else {
			assert.ErrorIs(t, err, ErrInvalidRepo, tc.url)
		}
	}
}

func TestRepoProvider(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "git", repoProvider("https://github.com/example/repo.git"))
	assert.Equal(t, "git", repoProvider("git@github.com:example/repo.git"))
	assert.Equal(t, "git", repoProvider("https://gitlab.com/example/repo.git"))
	assert.Equal(t, "local", repoProvider(""))
}

func TestCursorRoundTrip(t *testing.T) {
	t.Parallel()
	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 123, time.UTC)
	id := uuid.New()
	cursor := encodeCursor(createdAt, id)

	gotTime, gotID, err := decodeCursor(cursor)
	require.NoError(t, err)
	assert.True(t, createdAt.Equal(gotTime))
	assert.Equal(t, id, gotID)
}

func TestDecodeCursorRejectsInvalid(t *testing.T) {
	t.Parallel()
	for _, cursor := range []string{
		"not-base64!",
		encodeRaw("no-separator"),
		encodeRaw("bad-time|" + uuid.NewString()),
		encodeRaw(time.Now().Format(time.RFC3339Nano) + "|not-a-uuid"),
	} {
		_, _, err := decodeCursor(cursor)
		assert.ErrorIs(t, err, ErrInvalidCursor, cursor)
	}
}

func encodeRaw(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}
