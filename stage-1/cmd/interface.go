package cmd

type Stage1Outcomes interface {
	CreateGoals(data ProjectInput) error
	PlanApprove(data ProjectInput) error
	EditGoals(data ProjectInput) error
	SetupRepo(data ProjectInput) error
	StartTestAgents(data ProjectInput) error
	StartWorkerAgents(data ProjectInput) error
	WriteToDatabase(data ProjectInput) error
}
