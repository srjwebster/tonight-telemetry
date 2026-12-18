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

type Gauge struct {
	Current float32 `json:"current"`
	Max     float32 `json:"max"`
}

type Vitals struct {
	Health       *Gauge   `json:"health"`
	Oxygen       *Gauge   `json:"oxygen"`
	Hunger       *Gauge   `json:"hunger"`
	Thirst       *Gauge   `json:"thirst"`
	BodyTempC    *float32 `json:"bodyTempC"`
	HeartRate    *float32 `json:"heartRate"`
	Intoxication *int32   `json:"intoxication"`
}

type Environment struct {
	ExternalTempC float32 `json:"externalTempC"`
	RadiationRate float32 `json:"radiationRate"`
	Breathable    bool    `json:"breathable"`
}

type ShipPower struct {
	Powerplants      bool `json:"powerplants"`
	Engines          bool `json:"engines"`
	Weapons          bool `json:"weapons"`
	Coolers          bool `json:"coolers"`
	LifeSupport      bool `json:"lifeSupport"`
	Sensors          bool `json:"sensors"`
	ShieldGenerators bool `json:"shieldGenerators"`
}

type ShipFlight struct {
	IsLanded      bool     `json:"isLanded"`
	Gear          *string  `json:"gear"`
	VTOL          *string  `json:"vtol"`
	Speed         *float32 `json:"speed"`
	HydrogenFuel  *float32 `json:"hydrogenFuel"`
	QuantumFuel   *float32 `json:"quantumFuel"`
	RadarAltitude *float32 `json:"radarAltitude"`
	Heading       *float32 `json:"heading"`
}

type ShipSystems struct {
	LightsEnabled *bool       `json:"lightsEnabled"`
	MasterMode    *string     `json:"masterMode"`
	Health        *float32    `json:"health"`
	ShieldLevel   *float32    `json:"shieldLevel"`
	Power         *ShipPower  `json:"power"`
	Flight        *ShipFlight `json:"flight"`
}

type WeaponsSummary struct {
	PresetName *string `json:"presetName"`
	ArmedCount int     `json:"armedCount"`
	TotalCount int     `json:"totalCount"`
	Decoys     *uint32 `json:"decoys"`
	Noise      *uint32 `json:"noise"`
}

type DebugInfo struct {
	FPS            *float32 `json:"fps"`
	FrameTimeMs    *float32 `json:"frameTimeMs"`
	PingMs         *float32 `json:"pingMs"`
	PacketLossPct  *float32 `json:"packetLossPct"`
	ServerFPS      *float32 `json:"serverFps"`
	ServerHitches  *uint32  `json:"serverHitches"`
	ShardID        *string  `json:"shardId"`
	ShardName      *string  `json:"shardName"`
	UniverseTimeMs *int64   `json:"universeTimeMs"`
}

// Snapshot is the stable, nullable JSON state pushed to the web app.
// Never includes player names or raw internal tokens.
type Snapshot struct {
	Protocol        int             `json:"protocol"`
	HelperVersion   string          `json:"helperVersion"`
	GameConnected   bool            `json:"gameConnected"`
	SchemaWarning   *string         `json:"schemaWarning"`
	AuthError       *string         `json:"authError"`
	UpdatedAt       int64           `json:"updatedAt"`
	GameState       *string         `json:"gameState"`
	GameMode        *string         `json:"gameMode"`
	MenuOpen        *bool           `json:"menuOpen"`
	Location        *Location       `json:"location"`
	CrimeStat       *uint32         `json:"crimeStat"`
	UecBalance      *int64          `json:"uecBalance"`
	Locomotion      *string         `json:"locomotion"`
	OperatorMode    *string         `json:"operatorMode"`
	Vitals          *Vitals         `json:"vitals"`
	Environment     *Environment    `json:"environment"`
	Ship            *Ship           `json:"ship"`
	ShipSystems     *ShipSystems    `json:"shipSystems"`
	Weapons         *WeaponsSummary `json:"weapons"`
	Quantum         *Quantum        `json:"quantum"`
	TrackedContract *Contract       `json:"trackedContract"`
	Debug           *DebugInfo      `json:"debug"`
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
