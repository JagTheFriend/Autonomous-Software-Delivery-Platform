package projects

import (
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store/sqlc"
)

func toDomainProject(p sqlc.Project) domain.Project {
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
		PRURL:              p.PrUrl,
		CreatedAt:          p.CreatedAt,
		UpdatedAt:          p.UpdatedAt,
	}
	if p.PausedFromStatus != nil {
		s := domain.ProjectStatus(*p.PausedFromStatus)
		out.PausedFromStatus = &s
	}
	return out
}
