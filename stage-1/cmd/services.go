// Package cmd Implements the functionality of Stage 1
package cmd

import "fmt"

type AutonomyLevel string

const (
	AutonomyFull  AutonomyLevel = "full"
	AutonomyGated AutonomyLevel = "gated"
	AutonomyStep  AutonomyLevel = "step"
)

type RepoSpec struct {
	URL string // Repo URL
}

type ProjectInput struct {
	Name        string
	Description string
	Repo        RepoSpec
	Autonomy    AutonomyLevel
}

func NewStage1(data ProjectInput) Stage1Outcomes {
	return &ProjectInput{
		Name:        data.Name,
		Description: data.Description,
		Repo:        data.Repo,
		Autonomy:    data.Autonomy,
	}
}

func (s *ProjectInput) CreateGoals() error {
	fmt.Println("Creating goals...")
	return nil
}

func (s *ProjectInput) PlanApprove() error {
	fmt.Println("Approving plan...")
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
