package cmd

type Stage1Outcomes interface {
	CreateGoals() error
	PlanApprove() error
	EditGoals() error
	// SetupRepo() error
	// StartTestAgents() error
	// StartWorkerAgents() error
	// WriteToDatabase() error
}
