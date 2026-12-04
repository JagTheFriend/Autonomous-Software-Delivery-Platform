// Package cmd Defines all the methods of Stage 1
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

func (s *Stage1) CreateProject(data ProjectInput) (string, error) {
	fmt.Println("Setting uo project", data.Prompt)
	return "", nil
}

func (s *Stage1) GetProject(data string) (ProjectInput, error) {
	fmt.Println("Get project:", data)
	return ProjectInput{}, nil
}

func (s *Stage1) PlanApprove(id string) error {
	fmt.Println("Approving plan for:", id)
	return nil
}

func (s *Stage1) UpdateProject(data string) error {
	fmt.Println("Updating Project:", data)
	return nil
}
