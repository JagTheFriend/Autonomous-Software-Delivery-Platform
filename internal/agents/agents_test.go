package agents

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/llm"
)

func testProject() domain.Project {
	return domain.Project{ID: uuid.New(), Name: "demo", Description: "demo project", Prompt: "build it"}
}

func testGoal() domain.Goal {
	return domain.Goal{
		ID:                 uuid.New(),
		Title:              "feature",
		Prompt:             "add the feature",
		AcceptanceCriteria: []string{"it works"},
	}
}

func TestTesterRejectsUnsafeTestPath(t *testing.T) {
	t.Parallel()
	client := &llm.Fake{Responses: []string{
		`{"tests":[{"name":"bad","file_path":"../escape_test.go","acceptance_criterion":"x","content":"package main"}]}`,
	}}
	tester := NewTester(client, 1024)
	_, _, err := tester.WriteTests(context.Background(), testProject(), testGoal())
	require.ErrorIs(t, err, ErrInvalidOutput)
}

func TestTesterRejectsNonGoTest(t *testing.T) {
	t.Parallel()
	client := &llm.Fake{Responses: []string{
		`{"tests":[{"name":"bad","file_path":"features.js","acceptance_criterion":"x","content":"alert(1)"}]}`,
	}}
	tester := NewTester(client, 1024)
	_, _, err := tester.WriteTests(context.Background(), testProject(), testGoal())
	require.ErrorIs(t, err, ErrInvalidOutput)
}

func TestWorkerRejectsUnsafeFileAndAcceptsValid(t *testing.T) {
	t.Parallel()
	bad := &llm.Fake{Responses: []string{
		`{"files":[{"path":"../../etc/passwd","content":"x"}],"summary":"x"}`,
	}}
	worker := NewWorker(bad, 1024)
	_, _, _, err := worker.Implement(context.Background(), ImplementInput{Project: testProject(), Goal: testGoal()})
	require.ErrorIs(t, err, ErrInvalidOutput)

	good := &llm.Fake{Responses: []string{
		`{"files":[{"path":"internal/feature/feature.go","content":"package feature"}],"summary":"done"}`,
	}}
	worker = NewWorker(good, 1024)
	files, summary, _, err := worker.Implement(context.Background(), ImplementInput{Project: testProject(), Goal: testGoal()})
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, "internal/feature/feature.go", files[0].Path)
	assert.Equal(t, "done", summary)
}

func TestResolverRejectsUnsafeFile(t *testing.T) {
	t.Parallel()
	client := &llm.Fake{Responses: []string{
		`{"files":[{"path":".git/config","content":"x"}],"summary":"x"}`,
	}}
	resolver := NewResolver(client, 1024)
	_, _, _, err := resolver.Resolve(context.Background(), ResolveInput{
		Project:  testProject(),
		Goal:     testGoal(),
		Conflict: "conflict",
		Files:    map[string]string{"a.go": "conflict"},
	})
	require.ErrorIs(t, err, ErrInvalidOutput)
}

func TestPlannerCallsLLMAndParsesPlan(t *testing.T) {
	t.Parallel()
	client := &llm.Fake{Responses: []string{
		`{"goals":[{"title":"one","prompt":"do it","acceptance_criteria":["works"],"depends_on":[],"expected_files":["README.md"]}]}`,
	}}
	planner := NewPlanner(client, 1024, 10)
	plan, _, err := planner.Plan(context.Background(), testProject())
	require.NoError(t, err)
	require.Len(t, plan.Goals, 1)
	assert.Equal(t, "one", plan.Goals[0].Title)
	require.Len(t, client.Calls(), 1)
	assert.Contains(t, client.Calls()[0].Messages[0].Content, "untrusted_input")
}
