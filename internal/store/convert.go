package store

import (
	"encoding/json"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store/sqlc"
)

func ProjectFromRow(p sqlc.Project) domain.Project {
	out := domain.Project{
		ID:                 p.ID,
		OwnerID:            p.OwnerID,
		Name:               p.Name,
		Description:        p.Description,
		Prompt:             p.Prompt,
		Autonomy:           domain.AutonomyLevel(p.AutonomyLevel),
		Status:             domain.ProjectStatus(p.Status),
		Stage:              int(p.Stage),
		MaxTimeSeconds:     p.MaxTimeSeconds,
		MaxCostMicros:      p.MaxCostMicros,
		MaxAttemptsPerGoal: int(p.MaxAttemptsPerGoal),
		CostMicros:         p.CostMicros,
		IdempotencyKey:     p.IdempotencyKey,
		RequestHash:        p.RequestHash,
		StartedAt:          p.StartedAt,
		CompletedAt:        p.CompletedAt,
		PausedAt:           p.PausedAt,
		PausedSeconds:      p.PausedSeconds,
		PRURL:              p.PrUrl,
		ArtifactURL:        p.ArtifactUrl,
		LastError:          p.LastError,
		CreatedAt:          p.CreatedAt,
		UpdatedAt:          p.UpdatedAt,
	}
	if p.PausedFromStatus != nil {
		s := domain.ProjectStatus(*p.PausedFromStatus)
		out.PausedFromStatus = &s
	}
	return out
}

func GoalFromRow(g sqlc.Goal) domain.Goal {
	out := domain.Goal{
		ID:            g.ID,
		ProjectID:     g.ProjectID,
		Title:         g.Title,
		Prompt:        g.Prompt,
		DependsOn:     g.DependsOn,
		ExpectedFiles: g.ExpectedFiles,
		Status:        domain.GoalStatus(g.Status),
		Attempts:      int(g.Attempts),
		ExtraAttempts: int(g.ExtraAttempts),
		Guidance:      g.Guidance,
		BranchName:    g.BranchName,
		WorktreePath:  g.WorktreePath,
		LastError:     g.LastError,
		Position:      int(g.Position),
		CreatedAt:     g.CreatedAt,
		UpdatedAt:     g.UpdatedAt,
	}
	_ = json.Unmarshal(g.AcceptanceCriteria, &out.AcceptanceCriteria)
	if out.AcceptanceCriteria == nil {
		out.AcceptanceCriteria = []string{}
	}
	return out
}

func HumanTaskFromRow(t sqlc.HumanTask) domain.HumanTask {
	out := domain.HumanTask{
		ID:         t.ID,
		ProjectID:  t.ProjectID,
		GoalID:     t.GoalID,
		Kind:       domain.HumanTaskKind(t.Kind),
		Status:     domain.HumanTaskStatus(t.Status),
		ExpiresAt:  t.ExpiresAt,
		OnExpire:   t.OnExpire,
		ResolvedBy: t.ResolvedBy,
		Decision:   t.Decision,
		CreatedAt:  t.CreatedAt,
		UpdatedAt:  t.UpdatedAt,
	}
	_ = json.Unmarshal(t.Context, &out.Context)
	_ = json.Unmarshal(t.Options, &out.Options)
	if out.Context == nil {
		out.Context = map[string]any{}
	}
	if out.Options == nil {
		out.Options = []string{}
	}
	return out
}

func TestCaseFromRow(t sqlc.TestCase) domain.TestCase {
	return domain.TestCase{
		ID:                  t.ID,
		GoalID:              t.GoalID,
		Name:                t.Name,
		FilePath:            t.FilePath,
		AcceptanceCriterion: t.AcceptanceCriterion,
		CreatedAt:           t.CreatedAt,
	}
}

func TestRunFromRow(t sqlc.TestRun) domain.TestRun {
	out := domain.TestRun{
		ID:         t.ID,
		GoalID:     t.GoalID,
		TestCaseID: t.TestCaseID,
		Status:     domain.TestStatus(t.Status),
		ExitCode:   t.ExitCode,
		DurationMs: t.DurationMs,
		CreatedAt:  t.CreatedAt,
	}
	if t.Output != nil {
		out.Output = *t.Output
	}
	return out
}

func RepositoryFromRow(r sqlc.Repository) domain.Repository {
	return domain.Repository{
		ID:            r.ID,
		ProjectID:     r.ProjectID,
		Provider:      r.Provider,
		URL:           r.Url,
		DefaultBranch: r.DefaultBranch,
		CredentialRef: r.CredentialRef,
	}
}

func EventFromRow(e sqlc.Event) domain.EventRecord {
	return domain.EventRecord{
		ID:        e.ID,
		ProjectID: e.ProjectID,
		GoalID:    e.GoalID,
		ActorType: domain.ActorType(e.ActorType),
		ActorID:   e.ActorID,
		Type:      e.Type,
		Payload:   e.Payload,
		CreatedAt: e.CreatedAt,
	}
}
