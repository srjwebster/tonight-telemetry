package hub

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	telemetryv1 "github.com/srjwebster/tonight-telemetry/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type StreamSource interface {
	Stream(ctx context.Context, onFrame func(*telemetryv1.TelemetryStreamResponse)) error
}

type GRPCSource struct {
	Address        string
	PassphraseFunc func() string
}

func (g *GRPCSource) currentPassphrase() string {
	if g.PassphraseFunc == nil {
		return ""
	}
	return strings.TrimSpace(g.PassphraseFunc())
}

func (g *GRPCSource) Stream(ctx context.Context, onFrame func(*telemetryv1.TelemetryStreamResponse)) error {
	conn, err := grpc.NewClient(g.Address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()

	callCtx := ctx
	if pass := g.currentPassphrase(); pass != "" {
		callCtx = metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+pass))
	}

	client := telemetryv1.NewGameTelemetryServiceClient(conn)

	// Probe allowlist first so auth errors or main-menu connections surface immediately.
	// Ignore Unimplemented for older 4.10 servers or minimal test fakes.
	probeCtx, cancelProbe := context.WithTimeout(callCtx, 5*time.Second)
	_, probeErr := client.ListTriggerableActions(probeCtx, &telemetryv1.ListTriggerableActionsRequest{})
	cancelProbe()
	if probeErr != nil && status.Code(probeErr) != codes.Unimplemented {
		return probeErr
	}

	stream, err := client.TelemetryStream(callCtx, &telemetryv1.TelemetryStreamRequest{})
	if err != nil {
		return err
	}

	for {
		frame, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if frame != nil {
			onFrame(frame)
		}
	}
}

type MockSource struct {
	Interval time.Duration
}

func (m *MockSource) Stream(ctx context.Context, onFrame func(*telemetryv1.TelemetryStreamResponse)) error {
	interval := m.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	step := 0
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		onFrame(mockFrame(step))
		step++
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func mockFrame(step int) *telemetryv1.TelemetryStreamResponse {
	phase := (step / 3) % 4
	inGame := telemetryv1.GameState_GAME_STATE_IN_GAME
	flight := telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_FLIGHT
	mining := telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_MINING
	qtTravel := telemetryv1.QuantumTravelState_QUANTUM_TRAVEL_STATE_TRAVELING
	eta := float32(42)
	dist := 12_400_000.0

	shardName := "us-east-1a-01"
	debug := &telemetryv1.GameDebugInfo{
		Fps:         60,
		FrameTimeMs: 16.6,
		ShardName:   &shardName,
		Server:      &telemetryv1.ServerPerformance{Fps: 24.5},
		Network:     &telemetryv1.NetworkStats{PingMs: 28},
	}

	switch phase {
	case 0:
		return &telemetryv1.TelemetryStreamResponse{
			Game: &telemetryv1.GameFrame{State: inGame, GameMode: "SC_Default", Debug: debug},
			Actor: &telemetryv1.ActorFrame{
				State: &telemetryv1.ActorState{
					Locomotion:   telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_SEATED,
					OperatorMode: &mining,
					UecBalance:   250000,
					CrimeStat:    0,
					PlayerName:   "MockPilotShouldNeverLeak",
					Location: &telemetryv1.ActorLocation{
						Hierarchy: []*telemetryv1.LocationName{
							{Id: "stanton", DisplayName: "Stanton"},
							{Id: "hurston", DisplayName: "Hurston"},
							{Id: "lorville", DisplayName: "Lorville"},
						},
						Jurisdiction:  &telemetryv1.LocationName{Id: "hurston_dynamics", DisplayName: "Hurston Dynamics"},
						ArmisticeZone: true,
					},
					TrackedContract: &telemetryv1.ActorContract{
						Revision: 1,
						Details: &telemetryv1.ContractDetails{
							ContractId:          "mock-c-1",
							Title:               "Clearing the Air",
							GiverName:           "Hurston Security",
							CurrentObjective:    &telemetryv1.ContractObjective{Text: "Eliminate hostiles at HDMS-Oparei"},
							ObjectivesCompleted: 1,
							ObjectivesTotal:     2,
						},
					},
				},
			},
			Vehicle: &telemetryv1.VehicleFrame{
				State: &telemetryv1.VehicleState{
					Name:         "MISC_Prospector_877602860529",
					ClassName:    "MISC_Prospector",
					Manufacturer: "MISC",
					Type:         telemetryv1.VehicleType_VEHICLE_TYPE_SPACESHIP,
				},
			},
		}
	case 1:
		return &telemetryv1.TelemetryStreamResponse{
			Game: &telemetryv1.GameFrame{State: inGame, GameMode: "SC_Default", Debug: debug},
			Actor: &telemetryv1.ActorFrame{
				State: &telemetryv1.ActorState{
					Locomotion:   telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_SEATED,
					OperatorMode: &flight,
					UecBalance:   288000,
					CrimeStat:    0,
					Location: &telemetryv1.ActorLocation{
						Hierarchy: []*telemetryv1.LocationName{
							{Id: "stanton", DisplayName: "Stanton"},
							{Id: "hurston", DisplayName: "Hurston"},
						},
						Jurisdiction:  &telemetryv1.LocationName{Id: "hurston_dynamics", DisplayName: "Hurston Dynamics"},
						ArmisticeZone: false,
					},
					TrackedContract: &telemetryv1.ActorContract{
						Revision: 1,
					},
				},
			},
			Vehicle: &telemetryv1.VehicleFrame{
				State: &telemetryv1.VehicleState{
					Name:         "MISC_Prospector_877602860529",
					ClassName:    "MISC_Prospector",
					Manufacturer: "MISC",
					Type:         telemetryv1.VehicleType_VEHICLE_TYPE_SPACESHIP,
					QuantumTravel: &telemetryv1.VehicleQuantumTravel{
						State:              qtTravel,
						Destination:        &telemetryv1.LocationName{DisplayName: "Everus Harbor"},
						EtaSeconds:         &eta,
						RemainingDistanceM: &dist,
					},
				},
			},
		}
	case 2:
		return &telemetryv1.TelemetryStreamResponse{
			Game: &telemetryv1.GameFrame{State: inGame, GameMode: "SC_Default", Debug: debug},
			Actor: &telemetryv1.ActorFrame{
				State: &telemetryv1.ActorState{
					Locomotion:   telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_SEATED,
					OperatorMode: &flight,
					UecBalance:   288000,
					CrimeStat:    3,
					Location: &telemetryv1.ActorLocation{
						Hierarchy: []*telemetryv1.LocationName{
							{Id: "pyro", DisplayName: "Pyro"},
							{Id: "pyro_ii", DisplayName: "Monox"},
							{Id: "checkmate", DisplayName: "Checkmate Station"},
						},
						Jurisdiction:  &telemetryv1.LocationName{Id: "rough_and_ready", DisplayName: "Rough & Ready"},
						ArmisticeZone: true,
					},
				},
			},
			Vehicle: &telemetryv1.VehicleFrame{
				State: &telemetryv1.VehicleState{
					Name:         "DRAK_Cutlass_Black_123456",
					ClassName:    "DRAK_Cutlass_Black",
					Manufacturer: "Drake Interplanetary",
					Type:         telemetryv1.VehicleType_VEHICLE_TYPE_SPACESHIP,
				},
			},
		}
	default:
		return &telemetryv1.TelemetryStreamResponse{
			Game: &telemetryv1.GameFrame{State: inGame, GameMode: "SC_Default", Debug: debug},
			Actor: &telemetryv1.ActorFrame{
				State: &telemetryv1.ActorState{
					Locomotion: telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_ON_FOOT,
					UecBalance: 288000,
					CrimeStat:  0,
					Location: &telemetryv1.ActorLocation{
						Hierarchy: []*telemetryv1.LocationName{
							{Id: "stanton", DisplayName: "Stanton"},
							{Id: "crusader", DisplayName: "Crusader"},
							{Id: "orison", DisplayName: "Orison"},
						},
						Jurisdiction:  &telemetryv1.LocationName{Id: "crusader_security", DisplayName: "Crusader Security"},
						ArmisticeZone: true,
					},
				},
			},
		}
	}
}

type Options struct {
	HelperVersion string
	StaleAfter    time.Duration
	SilenceAfter  time.Duration
	Throttle      time.Duration
	RetryBackoff  []time.Duration
	Now           func() time.Time
	OnLog         func(string)
}

type Hub struct {
	source       StreamSource
	version      string
	staleAfter   time.Duration
	silenceAfter time.Duration
	throttle     time.Duration
	retryBackoff []time.Duration
	now          func() time.Time
	log          func(string)

	mu              sync.RWMutex
	connected       bool
	schemaWarning   *string
	authError       *string
	actor           *telemetryv1.ActorFrame
	actorAt         time.Time
	contractRev     uint32
	contractDetails *telemetryv1.ContractDetails
	vehicle         *telemetryv1.VehicleFrame
	vehicleAt       time.Time
	weapons         *telemetryv1.WeaponsFrame
	weaponsAt       time.Time
	game            *telemetryv1.GameFrame
	gameAt          time.Time
	lastFrameAt     time.Time

	snapshot      Snapshot
	lastSentKey   string
	lastSentAt    time.Time
	dirty         bool
	subs          map[chan Snapshot]struct{}
	rawSnapshot   RawSnapshot
	rawCount      uint64
	lastRawSentAt time.Time
	rawSubs       map[chan RawSnapshot]struct{}
	subsMu        sync.Mutex
	reconnectCh   chan struct{}
}

func New(source StreamSource, opts Options) *Hub {
	if opts.HelperVersion == "" {
		opts.HelperVersion = "0.1.0"
	}
	if opts.StaleAfter <= 0 {
		opts.StaleAfter = 4 * time.Second
	}
	if opts.SilenceAfter <= 0 {
		opts.SilenceAfter = 10 * time.Second
	}
	if opts.Throttle <= 0 {
		opts.Throttle = 200 * time.Millisecond
	}
	if len(opts.RetryBackoff) == 0 {
		opts.RetryBackoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.OnLog == nil {
		opts.OnLog = func(string) {}
	}
	h := &Hub{
		source:       source,
		version:      opts.HelperVersion,
		staleAfter:   opts.StaleAfter,
		silenceAfter: opts.SilenceAfter,
		throttle:     opts.Throttle,
		retryBackoff: opts.RetryBackoff,
		now:          opts.Now,
		log:          opts.OnLog,
		subs:         make(map[chan Snapshot]struct{}),
		rawSubs:      make(map[chan RawSnapshot]struct{}),
		reconnectCh:  make(chan struct{}, 1),
	}
	h.snapshot = h.buildLocked(h.now())
	h.lastSentKey = h.snapshot.semanticKey()
	return h
}

func (h *Hub) Snapshot() Snapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.snapshot
}

func (h *Hub) RawSnapshot() RawSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.rawSnapshot
}

func (h *Hub) SubscribeRaw() (<-chan RawSnapshot, func()) {
	ch := make(chan RawSnapshot, 8)
	h.subsMu.Lock()
	h.rawSubs[ch] = struct{}{}
	h.subsMu.Unlock()

	ch <- h.RawSnapshot()

	return ch, func() {
		h.subsMu.Lock()
		if _, ok := h.rawSubs[ch]; ok {
			delete(h.rawSubs, ch)
			close(ch)
		}
		h.subsMu.Unlock()
	}
}

func (h *Hub) Subscribe() (<-chan Snapshot, func()) {
	ch := make(chan Snapshot, 8)
	h.subsMu.Lock()
	h.subs[ch] = struct{}{}
	h.subsMu.Unlock()

	ch <- h.Snapshot()

	return ch, func() {
		h.subsMu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.subsMu.Unlock()
	}
}

// NotifyReconnect wakes a waiting or paused dial loop so it retries immediately.
func (h *Hub) NotifyReconnect() {
	select {
	case h.reconnectCh <- struct{}{}:
	default:
	}
}

func (h *Hub) Run(ctx context.Context) {
	tick := time.NewTicker(minDuration(h.throttle, 500*time.Millisecond))
	defer tick.Stop()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				h.tick()
			}
		}
	}()

	attempt := 0
	for {
		if ctx.Err() != nil {
			return
		}
		attemptCtx, cancelAttempt := context.WithCancel(ctx)
		go h.watchSilence(attemptCtx, cancelAttempt)

		h.mu.Lock()
		h.lastFrameAt = h.now()
		h.mu.Unlock()

		var attemptedPass string
		if g, ok := h.source.(*GRPCSource); ok {
			attemptedPass = g.currentPassphrase()
		}

		err := h.source.Stream(attemptCtx, func(frame *telemetryv1.TelemetryStreamResponse) {
			attempt = 0
			h.onFrame(frame)
		})
		cancelAttempt()

		if ctx.Err() != nil {
			return
		}

		h.onDisconnect(err)

		if err != nil && status.Code(err) == codes.Unauthenticated {
			if !h.waitForPassphraseChange(ctx, attemptedPass) {
				return
			}
			attempt = 0
			continue
		}

		delay := h.retryBackoff[min(attempt, len(h.retryBackoff)-1)]
		if err != nil && status.Code(err) == codes.ResourceExhausted && delay < time.Second {
			delay = time.Second
		}
		attempt++
		select {
		case <-ctx.Done():
			return
		case <-h.reconnectCh:
			attempt = 0
		case <-time.After(delay):
		}
	}
}

func (h *Hub) waitForPassphraseChange(ctx context.Context, rejected string) bool {
	// Respect the game's 1s auth throttle window before re-dialing.
	select {
	case <-ctx.Done():
		return false
	case <-time.After(time.Second):
	}

	g, hasGRPC := h.source.(*GRPCSource)
	if hasGRPC && g.currentPassphrase() != rejected {
		return true
	}

	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-h.reconnectCh:
			return true
		case <-poll.C:
			if hasGRPC && g.currentPassphrase() != rejected {
				return true
			}
		}
	}
}

func (h *Hub) watchSilence(ctx context.Context, cancel context.CancelFunc) {
	checkEvery := minDuration(h.silenceAfter/2, time.Second)
	if checkEvery <= 0 {
		checkEvery = 250 * time.Millisecond
	}
	t := time.NewTicker(checkEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.mu.RLock()
			atFrontEnd := h.game != nil && h.game.State == telemetryv1.GameState_GAME_STATE_FRONT_END
			silent := !atFrontEnd && h.now().Sub(h.lastFrameAt) >= h.silenceAfter
			h.mu.RUnlock()
			if silent {
				cancel()
				return
			}
		}
	}
}

func (h *Hub) onFrame(frame *telemetryv1.TelemetryStreamResponse) {
	now := h.now()
	h.mu.Lock()
	if !h.connected {
		h.log("Connected to Star Citizen telemetry stream")
	}
	h.connected = true
	h.schemaWarning = nil
	h.authError = nil
	h.lastFrameAt = now

	if frame.Actor != nil {
		h.actor = frame.Actor
		h.actorAt = now
		if frame.Actor.State != nil {
			tc := frame.Actor.State.TrackedContract
			switch {
			case tc == nil || tc.Revision == 0:
				h.contractRev = 0
				h.contractDetails = nil
			case tc.Details != nil:
				h.contractRev = tc.Revision
				h.contractDetails = tc.Details
			default:
				// Details are sent once per revision; keep latched details until a new revision replaces or clears them.
				h.contractRev = tc.Revision
			}
			if frame.Actor.State.Locomotion != telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_SEATED && frame.Vehicle == nil {
				h.vehicle = nil
				h.weapons = nil
			}
		}
	}
	if frame.Vehicle != nil {
		h.vehicle = frame.Vehicle
		h.vehicleAt = now
	}
	if frame.Weapons != nil {
		h.weapons = frame.Weapons
		h.weaponsAt = now
	}
	if frame.Game != nil {
		h.game = frame.Game
		h.gameAt = now
	}

	h.rawCount++
	rawSnap := buildRawSnapshot(frame, h.rawCount, now)
	h.rawSnapshot = rawSnap
	shouldSendRaw := now.Sub(h.lastRawSentAt) >= h.throttle
	if shouldSendRaw {
		h.lastRawSentAt = now
	}

	next := h.buildLocked(now)
	key := next.semanticKey()
	if key != h.lastSentKey {
		h.snapshot = next
		h.dirty = true
	}
	shouldSend := h.dirty && now.Sub(h.lastSentAt) >= h.throttle
	if shouldSend {
		h.lastSentKey = key
		h.lastSentAt = now
		h.dirty = false
	}
	h.mu.Unlock()

	if shouldSend {
		h.broadcast(next)
	}
	if shouldSendRaw {
		h.broadcastRaw(rawSnap)
	}
}

func (h *Hub) onDisconnect(err error) {
	now := h.now()
	h.mu.Lock()
	wasConnected := h.connected
	h.connected = false
	h.actor = nil
	h.contractRev = 0
	h.contractDetails = nil
	h.vehicle = nil
	h.weapons = nil
	h.game = nil

	if err != nil && !errors.Is(err, context.Canceled) {
		code := status.Code(err)
		if code == codes.Unauthenticated {
			msg := "Wrong or missing telemetry passphrase. Copy it from Options > Comms, FOIP, VR & Head Tracking, or let the helper read your profile."
			h.authError = &msg
			h.schemaWarning = nil
		} else {
			h.authError = nil
			if code == codes.Unimplemented || code == codes.InvalidArgument || code == codes.Internal {
				msg := "Telemetry format differs from this helper version (" + code.String() + ")."
				h.schemaWarning = &msg
			}
		}
	} else {
		h.authError = nil
	}
	if wasConnected {
		h.log("Star Citizen telemetry stream disconnected; waiting for game")
	}

	h.rawSnapshot = RawSnapshot{
		GameConnected: false,
		ReceivedAt:    now.UnixMilli(),
		FrameCount:    h.rawCount,
	}
	rawSnap := h.rawSnapshot
	h.lastRawSentAt = now

	next := h.buildLocked(now)
	key := next.semanticKey()
	changed := key != h.lastSentKey
	if changed {
		h.snapshot = next
		h.lastSentKey = key
		h.lastSentAt = now
		h.dirty = false
	}
	h.mu.Unlock()

	if changed {
		h.broadcast(next)
	}
	if wasConnected {
		h.broadcastRaw(rawSnap)
	}
}

func (h *Hub) tick() {
	now := h.now()
	h.mu.Lock()
	if h.actor != nil && now.Sub(h.actorAt) >= h.staleAfter {
		h.actor = nil
		h.contractRev = 0
		h.contractDetails = nil
	}
	if h.vehicle != nil && now.Sub(h.vehicleAt) >= h.staleAfter {
		h.vehicle = nil
	}
	if h.weapons != nil && now.Sub(h.weaponsAt) >= h.staleAfter {
		h.weapons = nil
	}
	if h.game != nil && now.Sub(h.gameAt) >= h.staleAfter {
		h.game = nil
	}

	next := h.buildLocked(now)
	key := next.semanticKey()
	if key != h.lastSentKey {
		h.snapshot = next
		h.dirty = true
	}
	shouldSend := h.dirty && now.Sub(h.lastSentAt) >= h.throttle
	if shouldSend {
		h.lastSentKey = key
		h.lastSentAt = now
		h.dirty = false
	}
	h.mu.Unlock()

	if shouldSend {
		h.broadcast(next)
	}
}

func (h *Hub) broadcast(s Snapshot) {
	broadcastTo(&h.subsMu, h.subs, s)
}

func (h *Hub) broadcastRaw(s RawSnapshot) {
	broadcastTo(&h.subsMu, h.rawSubs, s)
}

func broadcastTo[T any](mu *sync.Mutex, subs map[chan T]struct{}, v T) {
	mu.Lock()
	defer mu.Unlock()
	for ch := range subs {
		select {
		case ch <- v:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- v:
			default:
			}
		}
	}
}

func (h *Hub) buildLocked(now time.Time) Snapshot {
	snap := Snapshot{
		Protocol:      ProtocolVersion,
		HelperVersion: h.version,
		GameConnected: h.connected,
		SchemaWarning: h.schemaWarning,
		AuthError:     h.authError,
		UpdatedAt:     now.UnixMilli(),
	}
	if !h.connected {
		return snap
	}

	if h.game != nil {
		if gs := gameStateString(h.game.State); gs != "" {
			snap.GameState = &gs
		}
		snap.GameMode = cleanText(h.game.GameMode)
		menu := h.game.MenuOpen
		snap.MenuOpen = &menu
		if h.game.Debug != nil {
			snap.Debug = buildDebugInfo(h.game.Debug)
		}
	}

	if h.actor != nil {
		if h.actor.Vitals != nil {
			snap.Vitals = buildVitals(h.actor.Vitals)
		}
		if h.actor.Environment != nil {
			snap.Environment = buildEnvironment(h.actor.Environment)
		}
		if h.actor.State != nil {
			st := h.actor.State
			cs := st.CrimeStat
			snap.CrimeStat = &cs
			uec := st.UecBalance
			snap.UecBalance = &uec
			if loc := locomotionString(st.Locomotion); loc != "" {
				snap.Locomotion = &loc
			}
			if st.OperatorMode != nil {
				if op := operatorModeString(*st.OperatorMode); op != "" {
					snap.OperatorMode = &op
				}
			}
			if st.Location != nil {
				snap.Location = buildLocation(st.Location)
			}
			if st.TrackedContract != nil && st.TrackedContract.Revision != 0 && h.contractDetails != nil {
				snap.TrackedContract = buildContract(h.contractDetails)
			}
		}
	}

	if h.vehicle != nil && h.vehicle.State != nil {
		vs := h.vehicle.State
		ship := &Ship{
			Name:         cleanText(vs.Name),
			ClassName:    cleanText(vs.ClassName),
			Manufacturer: cleanText(vs.Manufacturer),
		}
		if vt := vehicleTypeString(vs.Type); vt != "" {
			ship.Type = &vt
		}
		if ship.Name != nil || ship.ClassName != nil || ship.Manufacturer != nil || ship.Type != nil {
			snap.Ship = ship
		}
		snap.ShipSystems = buildShipSystems(vs)
		if vs.QuantumTravel != nil {
			snap.Quantum = buildQuantum(vs.QuantumTravel)
		}
	}
	if h.weapons != nil {
		snap.Weapons = buildWeapons(h.weapons)
	}

	return snap
}

func cleanLocationName(n *telemetryv1.LocationName) *string {
	if n == nil {
		return nil
	}
	if strings.TrimSpace(n.DisplayName) != "" {
		return cleanText(n.DisplayName)
	}
	return cleanText(n.Id)
}

func buildLocation(loc *telemetryv1.ActorLocation) *Location {
	hierarchy := make([]string, 0, len(loc.Hierarchy))
	for _, n := range loc.Hierarchy {
		if txt := cleanLocationName(n); txt != nil {
			hierarchy = append(hierarchy, *txt)
		}
	}
	var place *string
	if len(hierarchy) > 0 {
		p := hierarchy[len(hierarchy)-1]
		place = &p
	}
	jur := cleanLocationName(loc.Jurisdiction)
	if len(hierarchy) == 0 && jur == nil {
		return nil
	}
	return &Location{
		Hierarchy:    hierarchy,
		Place:        place,
		Jurisdiction: jur,
		Armistice:    loc.ArmisticeZone,
	}
}

func buildDebugInfo(d *telemetryv1.GameDebugInfo) *DebugInfo {
	if d == nil {
		return nil
	}
	fps := d.Fps
	ft := d.FrameTimeMs
	out := &DebugInfo{
		FPS:         &fps,
		FrameTimeMs: &ft,
	}
	if d.UniverseTimeUnixMs != 0 {
		ut := d.UniverseTimeUnixMs
		out.UniverseTimeMs = &ut
	}
	if d.ShardId != nil {
		out.ShardID = cleanText(*d.ShardId)
	}
	if d.ShardName != nil {
		out.ShardName = cleanText(*d.ShardName)
	}
	if d.Network != nil {
		ping := d.Network.PingMs
		loss := d.Network.PacketLossPercent
		out.PingMs = &ping
		out.PacketLossPct = &loss
	}
	if d.Server != nil {
		sfps := d.Server.Fps
		hitches := d.Server.HitchCount
		out.ServerFPS = &sfps
		out.ServerHitches = &hitches
	}
	return out
}

func buildContract(d *telemetryv1.ContractDetails) *Contract {
	title := cleanText(d.Title)
	if title == nil {
		return nil
	}
	var obj *string
	if d.CurrentObjective != nil {
		obj = cleanText(d.CurrentObjective.Text)
	}
	var endsAt *int64
	if d.EndsAtUnixMs != nil {
		v := *d.EndsAtUnixMs
		endsAt = &v
	}
	return &Contract{
		ContractID:          cleanText(d.ContractId),
		Title:               *title,
		GiverName:           cleanText(d.GiverName),
		CurrentObjective:    obj,
		ObjectivesCompleted: d.ObjectivesCompleted,
		ObjectivesTotal:     d.ObjectivesTotal,
		EndsAtUnixMs:        endsAt,
	}
}

func buildQuantum(q *telemetryv1.VehicleQuantumTravel) *Quantum {
	qt := &Quantum{
		State:       quantumStateString(q.State),
		Destination: cleanLocationName(q.Destination),
	}
	if q.EtaSeconds != nil {
		v := *q.EtaSeconds
		qt.EtaSeconds = &v
	}
	if q.RemainingDistanceM != nil {
		v := *q.RemainingDistanceM
		qt.RemainingDistanceM = &v
	}
	return qt
}

func buildGauge(g *telemetryv1.Gauge) *Gauge {
	if g == nil {
		return nil
	}
	return &Gauge{Current: g.Current, Max: g.Max}
}

func buildVitals(v *telemetryv1.ActorVitals) *Vitals {
	hr := v.HeartRate
	intox := v.IntoxicationLevel
	bt := (*float32)(nil)
	if v.BodyTemperature != nil {
		val := v.BodyTemperature.Current
		bt = &val
	}
	return &Vitals{
		Health:       buildGauge(v.Health),
		Oxygen:       buildGauge(v.Oxygen),
		Hunger:       buildGauge(v.Hunger),
		Thirst:       buildGauge(v.Thirst),
		BodyTempC:    bt,
		HeartRate:    &hr,
		Intoxication: &intox,
	}
}

func buildEnvironment(e *telemetryv1.ActorEnvironment) *Environment {
	return &Environment{
		ExternalTempC: e.ExternalTemperature,
		RadiationRate: e.AmbientRadiationRate,
		Breathable:    e.BreathableAtmosphere,
	}
}

func buildShipSystems(vs *telemetryv1.VehicleState) *ShipSystems {
	lights := vs.LightsEnabled
	sys := &ShipSystems{
		LightsEnabled: &lights,
	}
	if vs.Health != nil {
		v := *vs.Health
		sys.Health = &v
	}
	if vs.Shields != nil {
		v := vs.Shields.Level
		sys.ShieldLevel = &v
	}
	if vs.MasterMode != nil {
		if m := masterModeString(vs.MasterMode.Mode); m != "" {
			sys.MasterMode = &m
		}
	}
	if vs.Power != nil {
		p := vs.Power
		sys.Power = &ShipPower{
			Powerplants:      p.Powerplants,
			Engines:          p.Engines,
			Weapons:          p.Weapons,
			Coolers:          p.Coolers,
			LifeSupport:      p.LifeSupport,
			Sensors:          p.Sensors,
			ShieldGenerators: p.ShieldGenerators,
		}
	}
	if vs.Flight != nil {
		f := &ShipFlight{}
		if vs.Flight.State != nil {
			f.IsLanded = vs.Flight.State.IsLanded
			if vs.Flight.State.Gear != nil {
				if g := deploymentStateString(*vs.Flight.State.Gear); g != "" {
					f.Gear = &g
				}
			}
			if vs.Flight.State.Vtol != nil {
				if v := deploymentStateString(*vs.Flight.State.Vtol); v != "" {
					f.VTOL = &v
				}
			}
		}
		if vs.Flight.Instruments != nil {
			ins := vs.Flight.Instruments
			spd, h2, radAlt, hdg := ins.Speed, ins.HydrogenFuel, ins.RadarAltitude, ins.Heading
			f.Speed = &spd
			f.HydrogenFuel = &h2
			f.RadarAltitude = &radAlt
			f.Heading = &hdg
			if ins.QuantumFuel != nil {
				qf := *ins.QuantumFuel
				f.QuantumFuel = &qf
			}
		}
		sys.Flight = f
	}
	return sys
}

func buildWeapons(w *telemetryv1.WeaponsFrame) *WeaponsSummary {
	armed := 0
	for _, wp := range w.Weapons {
		if wp.IsPowered && wp.ReadyToFire {
			armed++
		}
	}
	var decoys, noise *uint32
	for _, cm := range w.Countermeasures {
		amt := cm.Amount
		switch cm.Type {
		case telemetryv1.Countermeasures_COUNTERMEASURE_TYPE_DECOY:
			decoys = &amt
		case telemetryv1.Countermeasures_COUNTERMEASURE_TYPE_NOISE:
			noise = &amt
		}
	}
	return &WeaponsSummary{
		PresetName: cleanText(w.PresetName),
		ArmedCount: armed,
		TotalCount: len(w.Weapons),
		Decoys:     decoys,
		Noise:      noise,
	}
}

func deploymentStateString(s telemetryv1.VehicleComponentDeploymentState) string {
	switch s {
	case telemetryv1.VehicleComponentDeploymentState_VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTED:
		return "retracted"
	case telemetryv1.VehicleComponentDeploymentState_VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYING:
		return "deploying"
	case telemetryv1.VehicleComponentDeploymentState_VEHICLE_COMPONENT_DEPLOYMENT_STATE_DEPLOYED:
		return "deployed"
	case telemetryv1.VehicleComponentDeploymentState_VEHICLE_COMPONENT_DEPLOYMENT_STATE_RETRACTING:
		return "retracting"
	default:
		return ""
	}
}

func masterModeString(m telemetryv1.VehicleMasterMode) string {
	switch m {
	case telemetryv1.VehicleMasterMode_VEHICLE_MASTER_MODE_NAVIGATION:
		return "navigation"
	case telemetryv1.VehicleMasterMode_VEHICLE_MASTER_MODE_SCM:
		return "scm"
	case telemetryv1.VehicleMasterMode_VEHICLE_MASTER_MODE_STEALTH:
		return "stealth"
	default:
		return ""
	}
}

func gameStateString(s telemetryv1.GameState) string {
	switch s {
	case telemetryv1.GameState_GAME_STATE_FRONT_END:
		return "front_end"
	case telemetryv1.GameState_GAME_STATE_LOADING:
		return "loading"
	case telemetryv1.GameState_GAME_STATE_IN_GAME:
		return "in_game"
	default:
		return ""
	}
}

func locomotionString(s telemetryv1.ActorLocomotionState) string {
	switch s {
	case telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_ON_FOOT:
		return "on_foot"
	case telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_EVA:
		return "eva"
	case telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_SEATED:
		return "seated"
	default:
		return ""
	}
}

func operatorModeString(m telemetryv1.ActorOperatorMode) string {
	switch m {
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_INACTIVE:
		return "inactive"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_FLIGHT:
		return "flight"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_COMBAT:
		return "combat"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_TURRET:
		return "turret"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_MISSILE:
		return "missile"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_SCANNING:
		return "scanning"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_MINING:
		return "mining"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_QUANTUM_NAVIGATION:
		return "quantum_navigation"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_REFUEL:
		return "refuel"
	case telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_SALVAGE:
		return "salvage"
	default:
		return ""
	}
}

func vehicleTypeString(t telemetryv1.VehicleType) string {
	switch t {
	case telemetryv1.VehicleType_VEHICLE_TYPE_SPACESHIP:
		return "spaceship"
	case telemetryv1.VehicleType_VEHICLE_TYPE_GROUND:
		return "ground"
	case telemetryv1.VehicleType_VEHICLE_TYPE_GRAVLEV:
		return "gravlev"
	case telemetryv1.VehicleType_VEHICLE_TYPE_BOAT:
		return "boat"
	default:
		return ""
	}
}

func quantumStateString(s telemetryv1.QuantumTravelState) string {
	switch s {
	case telemetryv1.QuantumTravelState_QUANTUM_TRAVEL_STATE_OFF:
		return "off"
	case telemetryv1.QuantumTravelState_QUANTUM_TRAVEL_STATE_IDLE:
		return "idle"
	case telemetryv1.QuantumTravelState_QUANTUM_TRAVEL_STATE_ALIGNING:
		return "aligning"
	case telemetryv1.QuantumTravelState_QUANTUM_TRAVEL_STATE_TRAVELING:
		return "traveling"
	case telemetryv1.QuantumTravelState_QUANTUM_TRAVEL_STATE_COOLDOWN:
		return "cooldown"
	default:
		return "unknown"
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
