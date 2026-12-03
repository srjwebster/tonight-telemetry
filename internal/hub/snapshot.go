package hub

import (
	"encoding/json"
	"regexp"
	"strings"
)

const ProtocolVersion = 1

var placeholderRe = regexp.MustCompile(`(?i)^(<=\s*[^>]+?\s*=>|placeholder|uninitialized|sender not found)$`)

type Location struct {
	Hierarchy    []string `json:"hierarchy"`
	Place        *string  `json:"place"`
	Jurisdiction *string  `json:"jurisdiction"`
	Armistice    bool     `json:"armistice"`
}

type Ship struct {
	Name         *string `json:"name"`
	ClassName    *string `json:"className"`
	Manufacturer *string `json:"manufacturer"`
	Type         *string `json:"type"`
}

type Quantum struct {
	State              string   `json:"state"`
	Destination        *string  `json:"destination"`
	EtaSeconds         *float32 `json:"etaSeconds"`
	RemainingDistanceM *float64 `json:"remainingDistanceM"`
}

type Contract struct {
	ContractID          *string `json:"contractId"`
	Title               string  `json:"title"`
	GiverName           *string `json:"giverName"`
	CurrentObjective    *string `json:"currentObjective"`
	ObjectivesCompleted uint32  `json:"objectivesCompleted"`
	ObjectivesTotal     uint32  `json:"objectivesTotal"`
	EndsAtUnixMs        *int64  `json:"endsAtUnixMs"`
}

// Snapshot is the stable, nullable JSON state pushed to the web app.
// Never includes player names or raw internal tokens.
type Snapshot struct {
	Protocol        int       `json:"protocol"`
	HelperVersion   string    `json:"helperVersion"`
	GameConnected   bool      `json:"gameConnected"`
	SchemaWarning   *string   `json:"schemaWarning"`
	UpdatedAt       int64     `json:"updatedAt"`
	GameState       *string   `json:"gameState"`
	GameMode        *string   `json:"gameMode"`
	MenuOpen        *bool     `json:"menuOpen"`
	Location        *Location `json:"location"`
	CrimeStat       *uint32   `json:"crimeStat"`
	UecBalance      *int64    `json:"uecBalance"`
	Locomotion      *string   `json:"locomotion"`
	OperatorMode    *string   `json:"operatorMode"`
	Ship            *Ship     `json:"ship"`
	Quantum         *Quantum  `json:"quantum"`
	TrackedContract *Contract `json:"trackedContract"`
}

func (s Snapshot) semanticKey() string {
	copySnap := s
	copySnap.UpdatedAt = 0
	b, _ := json.Marshal(copySnap)
	return string(b)
}

func cleanText(v string) *string {
	t := strings.TrimSpace(v)
	if t == "" || placeholderRe.MatchString(t) {
		return nil
	}
	return &t
}
