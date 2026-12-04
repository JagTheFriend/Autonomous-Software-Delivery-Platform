package cmd

type Stage1Outcomes interface {
	CreateProject(data ProjectInput) (string, error)
	GetProject(id string) (ProjectInput, error)
	PlanApprove(id string) error
	UpdateProject(id string) error
}
