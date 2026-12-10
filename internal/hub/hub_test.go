package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	telemetryv1 "github.com/srjwebster/tonight-telemetry/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
)

type fakeTelemetryServer struct {
	telemetryv1.UnimplementedGameTelemetryServiceServer
	handler func(telemetryv1.GameTelemetryService_TelemetryStreamServer) error
}

func (f *fakeTelemetryServer) TelemetryStream(_ *telemetryv1.TelemetryStreamRequest, stream telemetryv1.GameTelemetryService_TelemetryStreamServer) error {
	return f.handler(stream)
}

func startFakeGRPC(t *testing.T, handler func(telemetryv1.GameTelemetryService_TelemetryStreamServer) error) (string, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := grpc.NewServer()
	telemetryv1.RegisterGameTelemetryServiceServer(srv, &fakeTelemetryServer{handler: handler})
	go func() {
		_ = srv.Serve(lis)
	}()
	return lis.Addr().String(), func() {
		srv.Stop()
		_ = lis.Close()
	}
}

func waitFor(t *testing.T, timeout time.Duration, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestHubDecodesSanitizesAndExpiresGRPCStream(t *testing.T) {
	var mu sync.Mutex
	sendVehicles := true

	addr, stop := startFakeGRPC(t, func(stream telemetryv1.GameTelemetryService_TelemetryStreamServer) error {
		inGame := telemetryv1.GameState_GAME_STATE_IN_GAME
		mining := telemetryv1.ActorOperatorMode_ACTOR_OPERATOR_MODE_MINING
		for i := 0; i < 6; i++ {
			mu.Lock()
			sv := sendVehicles
			mu.Unlock()

			frame := &telemetryv1.TelemetryStreamResponse{
				Game: &telemetryv1.GameFrame{State: inGame, GameMode: "PU"},
				Actor: &telemetryv1.ActorFrame{
					State: &telemetryv1.ActorState{
						Locomotion:   telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_SEATED,
						OperatorMode: &mining,
						UecBalance:   412500,
						CrimeStat:    2,
						PlayerName:   "SecretHandleShouldNotAppear",
						Location: &telemetryv1.ActorLocation{
							Hierarchy: []*telemetryv1.LocationName{
								{Id: "stanton", DisplayName: "Stanton"},
								{Id: "hurston", DisplayName: "Hurston"},
								{Id: "bad", DisplayName: "<= UNINITIALIZED =>"},
								{Id: "lorville", DisplayName: "Lorville"},
							},
							Jurisdiction:  &telemetryv1.LocationName{DisplayName: "PLACEHOLDER"},
							ArmisticeZone: true,
						},
						TrackedContract: &telemetryv1.ActorContract{
							Revision: 1,
							Details: &telemetryv1.ContractDetails{
								ContractId:          "c-1",
								Title:               "Clearing the Air",
								GiverName:           "<= PLACEHOLDER =>",
								CurrentObjective:    &telemetryv1.ContractObjective{Text: "Clear bunker"},
								ObjectivesCompleted: 1,
								ObjectivesTotal:     3,
							},
						},
					},
				},
			}
			if sv {
				frame.Vehicle = &telemetryv1.VehicleFrame{
					State: &telemetryv1.VehicleState{
						Name:         "MISC_Prospector_123",
						ClassName:    "MISC_Prospector",
						Manufacturer: "MISC",
						Type:         telemetryv1.VehicleType_VEHICLE_TYPE_SPACESHIP,
					},
				}
			} else {
				frame.Actor.State.Locomotion = telemetryv1.ActorLocomotionState_ACTOR_LOCOMOTION_STATE_ON_FOOT
			}
			if err := stream.Send(frame); err != nil {
				return err
			}
			time.Sleep(25 * time.Millisecond)
		}
		<-stream.Context().Done()
		return nil
	})
	defer stop()

	h := New(&GRPCSource{Address: addr}, Options{
		HelperVersion: "0.1.0-test",
		StaleAfter:    150 * time.Millisecond,
		SilenceAfter:  time.Second,
		Throttle:      10 * time.Millisecond,
		RetryBackoff:  []time.Duration{20 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx)

	waitFor(t, 2*time.Second, func() bool {
		s := h.Snapshot()
		return s.GameConnected && s.Location != nil && s.Ship != nil
	})

	snap := h.Snapshot()
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if strings.Contains(string(raw), "SecretHandleShouldNotAppear") {
		t.Fatalf("player_name leaked into snapshot JSON: %s", raw)
	}
	if strings.Contains(string(raw), "UNINITIALIZED") || strings.Contains(string(raw), "PLACEHOLDER") {
		t.Fatalf("placeholder string leaked into snapshot JSON: %s", raw)
	}
	if snap.Location == nil || len(snap.Location.Hierarchy) != 3 || *snap.Location.Place != "Lorville" {
		t.Fatalf("unexpected location: %+v", snap.Location)
	}
	if snap.Location.Jurisdiction != nil {
		t.Fatalf("expected placeholder jurisdiction to be nil, got %q", *snap.Location.Jurisdiction)
	}
	if snap.CrimeStat == nil || *snap.CrimeStat != 2 {
		t.Fatalf("unexpected crimeStat: %v", snap.CrimeStat)
	}
	if snap.UecBalance == nil || *snap.UecBalance != 412500 {
		t.Fatalf("unexpected uecBalance: %v", snap.UecBalance)
	}
	if snap.TrackedContract == nil || snap.TrackedContract.Title != "Clearing the Air" || snap.TrackedContract.GiverName != nil {
		t.Fatalf("unexpected trackedContract: %+v", snap.TrackedContract)
	}

	// Stepping out of seat clears ship immediately when vehicle stops arriving.
	mu.Lock()
	sendVehicles = false
	mu.Unlock()
	waitFor(t, 2*time.Second, func() bool {
		return h.Snapshot().Ship == nil
	})
}

func TestHubHandlesPartialOlderBuildAndSchemaError(t *testing.T) {
	// 4.10-style partial frame: only vehicle and uec_balance, no location/game/tracked_contract.
	addr, stop := startFakeGRPC(t, func(stream telemetryv1.GameTelemetryService_TelemetryStreamServer) error {
		_ = stream.Send(&telemetryv1.TelemetryStreamResponse{
			Actor: &telemetryv1.ActorFrame{
				State: &telemetryv1.ActorState{
					UecBalance: 90000,
				},
			},
			Vehicle: &telemetryv1.VehicleFrame{
				State: &telemetryv1.VehicleState{
					ClassName: "ANVL_Hornet_F7C",
				},
			},
		})
		<-stream.Context().Done()
		return nil
	})
	defer stop()

	h := New(&GRPCSource{Address: addr}, Options{
		StaleAfter:   time.Second,
		SilenceAfter: time.Second,
		Throttle:     10 * time.Millisecond,
		RetryBackoff: []time.Duration{20 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx)

	waitFor(t, 2*time.Second, func() bool {
		return h.Snapshot().GameConnected
	})
	s := h.Snapshot()
	if s.Location != nil || s.TrackedContract != nil || s.GameState != nil {
		t.Fatalf("expected omitted sections to remain nil, got %+v", s)
	}
	if s.Ship == nil || *s.Ship.ClassName != "ANVL_Hornet_F7C" {
		t.Fatalf("expected vehicle className, got %+v", s.Ship)
	}
	if s.SchemaWarning != nil {
		t.Fatalf("unexpected schemaWarning on partial frame: %q", *s.SchemaWarning)
	}

	// Incompatible server response sets schemaWarning without crashing.
	h2 := New(&failingSource{err: status.Error(codes.Unimplemented, "unknown service")}, Options{
		Throttle:     10 * time.Millisecond,
		RetryBackoff: []time.Duration{20 * time.Millisecond},
	})
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	go h2.Run(ctx2)

	waitFor(t, 2*time.Second, func() bool {
		return h2.Snapshot().SchemaWarning != nil
	})
}

type failingSource struct {
	err error
}

func (f *failingSource) Stream(_ context.Context, _ func(*telemetryv1.TelemetryStreamResponse)) error {
	return errors.Join(f.err)
}

func TestBuildRawSnapshotRedactsPlayerNameAndDecodesUnknown(t *testing.T) {
	frame := &telemetryv1.TelemetryStreamResponse{
		Actor: &telemetryv1.ActorFrame{
			State: &telemetryv1.ActorState{
				UecBalance: 12345,
				PlayerName: "SecretHandleShouldNotAppear",
			},
		},
	}
	var unk []byte
	unk = protowire.AppendTag(unk, 42, protowire.BytesType)
	unk = protowire.AppendString(unk, "extra-field-value")
	frame.ProtoReflect().SetUnknown(unk)

	raw := buildRawSnapshot(frame, 7, time.UnixMilli(1700000000000))
	if !raw.GameConnected || raw.FrameCount != 7 {
		t.Fatalf("unexpected raw header: %+v", raw)
	}
	if strings.Contains(string(raw.Frame), "SecretHandleShouldNotAppear") {
		t.Fatalf("player_name leaked into raw frame: %s", raw.Frame)
	}
	if !strings.Contains(string(raw.Frame), `"uec_balance":"12345"`) && !strings.Contains(string(raw.Frame), `"uec_balance":12345`) {
		t.Fatalf("expected uec_balance in raw frame: %s", raw.Frame)
	}
	if len(raw.UnknownFields) != 1 || raw.UnknownFields[0].FieldNum != 42 || raw.UnknownFields[0].Preview != "extra-field-value" {
		t.Fatalf("expected decoded unknown field 42, got %+v", raw.UnknownFields)
	}
}
