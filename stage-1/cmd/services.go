package cmd

import "fmt"

type AutonomyLevel string

const (
	AutonomyFull  AutonomyLevel = "full"
	AutonomyGated AutonomyLevel = "gated"
	AutonomyStep  AutonomyLevel = "step"
)

type ProjectInput struct {
	Name        string        `json:"name" validate:"required,min=3,max=100"`
	Description string        `json:"description" validate:"required,min=10,max=1000"`
	Prompt      string        `json:"prompt" validate:"required,min=10,max=5000"`
	Autonomy    AutonomyLevel `json:"autonomy" validate:"required,oneof=full gated step"`
	Repo        RepoSpec      `json:"repo"`
}

type RepoSpec struct {
	URL string `json:"url"`
}

// Stage1 implementation
type Stage1 struct{}

func NewStage1() Stage1Outcomes {
	return &Stage1{}
}

func (s *Stage1) CreateGoals(data ProjectInput) error {
	fmt.Println("Creating goals for:", data.Name)
	fmt.Println("Prompt:", data.Prompt)

	return s.WriteToDatabase(data)
}

func (s *Stage1) PlanApprove(data ProjectInput) error {
	fmt.Println("Approving plan for:", data.Name)
	return nil
}

func (s *Stage1) EditGoals(data ProjectInput) error {
	fmt.Println("Editing goals for:", data.Name)
	return nil
}

func (s *Stage1) SetupRepo(data ProjectInput) error {
	fmt.Println("Setting up repository for:", data.Name)
	return nil
}

func (s *Stage1) StartTestAgents(data ProjectInput) error {
	fmt.Println("Starting test agents for:", data.Name)
	return nil
}

func (s *Stage1) StartWorkerAgents(data ProjectInput) error {
	fmt.Println("Starting worker agents for:", data.Name)
	return nil
}

func (s *Stage1) WriteToDatabase(data ProjectInput) error {
	fmt.Println("Writing project to database:", data.Name)
	return nil
}
