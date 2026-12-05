package agents

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckPlanReturnsTopologicalOrder(t *testing.T) {
	t.Parallel()
	plan := Plan{Goals: []GoalSpec{
		{Title: "third", Prompt: "c", AcceptanceCriteria: []string{"done"}, DependsOn: []int{1}},
		{Title: "second", Prompt: "b", AcceptanceCriteria: []string{"done"}, DependsOn: []int{2}},
		{Title: "first", Prompt: "a", AcceptanceCriteria: []string{"done"}},
	}}
	ordered, err := CheckPlan(plan, 10)
	require.NoError(t, err)
	require.Len(t, ordered, 3)
	assert.Equal(t, "first", ordered[0].Title)
	assert.Equal(t, "second", ordered[1].Title)
	assert.Equal(t, "third", ordered[2].Title)
}

func TestCheckPlanRejectsInvalidPlans(t *testing.T) {
	t.Parallel()
	valid := GoalSpec{Title: "one", Prompt: "do it", AcceptanceCriteria: []string{"works"}}
	cases := map[string]struct {
		plan Plan
		max  int
	}{
		"no goals":           {Plan{}, 10},
		"too many goals":     {Plan{Goals: []GoalSpec{valid, valid}}, 1},
		"empty title":        {Plan{Goals: []GoalSpec{{Prompt: "x", AcceptanceCriteria: []string{"x"}}}}, 10},
		"duplicate title":    {Plan{Goals: []GoalSpec{valid, valid}}, 10},
		"empty prompt":       {Plan{Goals: []GoalSpec{{Title: "x", AcceptanceCriteria: []string{"x"}}}}, 10},
		"no criteria":        {Plan{Goals: []GoalSpec{{Title: "x", Prompt: "x"}}}, 10},
		"empty criterion":    {Plan{Goals: []GoalSpec{{Title: "x", Prompt: "x", AcceptanceCriteria: []string{" "}}}}, 10},
		"unsafe expected":    {Plan{Goals: []GoalSpec{{Title: "x", Prompt: "x", AcceptanceCriteria: []string{"x"}, ExpectedFiles: []string{"../escape"}}}}, 10},
		"unknown dependency": {Plan{Goals: []GoalSpec{{Title: "x", Prompt: "x", AcceptanceCriteria: []string{"x"}, DependsOn: []int{4}}}}, 10},
		"self dependency":    {Plan{Goals: []GoalSpec{{Title: "x", Prompt: "x", AcceptanceCriteria: []string{"x"}, DependsOn: []int{0}}}}, 10},
		"duplicate dependency": {Plan{Goals: []GoalSpec{
			valid,
			{Title: "two", Prompt: "x", AcceptanceCriteria: []string{"x"}, DependsOn: []int{0, 0}},
		}}, 10},
		"cycle": {Plan{Goals: []GoalSpec{
			{Title: "a", Prompt: "x", AcceptanceCriteria: []string{"x"}, DependsOn: []int{1}},
			{Title: "b", Prompt: "x", AcceptanceCriteria: []string{"x"}, DependsOn: []int{0}},
		}}, 10},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := CheckPlan(tc.plan, tc.max)
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrInvalidOutput)
		})
	}
}

func TestExtractJSON(t *testing.T) {
	t.Parallel()
	type payload struct {
		Value string `json:"value"`
	}
	cases := []string{
		`{"value":"ok"}`,
		"```json\n{\"value\":\"ok\"}\n```",
		"Here is the result:\n{\"value\":\"ok\"}\nThanks.",
	}
	for _, raw := range cases {
		var got payload
		require.NoError(t, extractJSON(raw, &got))
		assert.Equal(t, "ok", got.Value)
	}

	var got payload
	err := extractJSON(`{"value":"ok","extra":true}`, &got)
	require.ErrorIs(t, err, ErrInvalidOutput)
	assert.True(t, strings.Contains(err.Error(), "unknown field"))
}

func TestExtractJSONWithoutObject(t *testing.T) {
	t.Parallel()
	var got map[string]any
	err := extractJSON("no json here", &got)
	require.ErrorIs(t, err, ErrInvalidOutput)
}
