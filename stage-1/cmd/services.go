// Package cmd Implements the functionality of Stage 1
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
	Repo        RepoSpec
}

type RepoSpec struct {
	URL string
}

func NewStage1(data ProjectInput) Stage1Outcomes {
	return &ProjectInput{
		Name:        data.Name,
		Description: data.Description,
		Prompt:      data.Prompt,
		Autonomy:    data.Autonomy,
		Repo:        data.Repo,
	}
}

func (s *ProjectInput) CreateGoals() error {
	fmt.Println("Creating goals...")
	return s.WriteToDatabase()
}

func (s *ProjectInput) PlanApprove() error {
	fmt.Println("Approving plan...")
	return nil
}

func (s *ProjectInput) EditGoals() error {
	fmt.Println("Edit Goals")
	return nil
}

func (s *ProjectInput) SetupRepo() error {
	fmt.Println("Setting up repository...")
	return nil
}

func (s *ProjectInput) StartTestAgents() error {
	fmt.Println("Starting test agents...")
	return nil
}

func (s *ProjectInput) StartWorkerAgents() error {
	fmt.Println("Starting worker agents...")
	return nil
}

func (s *ProjectInput) WriteToDatabase() error {
	fmt.Println("Writing to database...")
	return nil
}
