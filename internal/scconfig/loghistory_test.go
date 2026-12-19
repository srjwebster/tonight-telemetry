package scconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanContractTitle(t *testing.T) {
	cases := map[string]string{
		" Small Purchase Order: Hand Mined Materials <EM4>[100 Rep] [BP]*</EM4>: ": "Small Purchase Order: Hand Mined Materials",
		" Junior | <EM3>DIRECT</EM3> Medium Haul | Seraphim Station > August Dunlow Spaceport <EM4>[BP]*</EM4>: ": "Junior | DIRECT Medium Haul | Seraphim Station > August Dunlow Spaceport",
		" Tracker Training Permit Certification <EM4>[50 Rep]</EM4>: ": "Tracker Training Permit Certification",
	}
	for in, want := range cases {
		if got := CleanContractTitle(in); got != want {
			t.Errorf("CleanContractTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScanLogHistoryFiltersPTUAndDeduplicatesInstances(t *testing.T) {
	tmp := t.TempDir()

	// Folder named PTU that actually contains a PUB session (simulating a renamed folder).
	renamedPub := filepath.Join(tmp, "PTU-Game.log")
	pubContent := strings.Join([]string{
		"<2026-12-10T16:48:00.000Z> Log started",
		"<2026-12-10T16:48:01.000Z> [Trace] Environment:   PUB",
		"<2026-12-10T16:48:01.000Z> [Trace] @env_session:  'pub-sc-alpha-4100-13165946'",
		"<2026-12-10T16:50:00.000Z> [Notice] <CLocalMissionPhaseMarker::CreateMarker> Creating objective marker: missionId [11111111-1111-1111-1111-111111111111], generator name [TheCollector], contract [TheCollector_Intro], contractDefinitionId[22222222-2222-2222-2222-222222222222], objectiveId[abc]",
		"<2026-12-10T16:51:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification \"Contract Accepted:  Junior | <EM3>DIRECT</EM3> Medium Haul | A > B <EM4>[BP]*</EM4>: \" [1] to queue. New queue size: 1, MissionId: [33333333-3333-3333-3333-333333333333], ObjectiveId: []",
		"<2026-12-10T16:55:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification \"Contract Complete: Small Purchase Order <EM4>[100 Rep] [BP]*</EM4>: \" [2] to queue. New queue size: 1, MissionId: [11111111-1111-1111-1111-111111111111], ObjectiveId: []",
		"<2026-12-10T16:55:01.000Z> [Notice] <MissionEnded> Received MissionEnded push message for: mission_id 11111111-1111-1111-1111-111111111111 - mission_state MISSION_STATE_COMPLETED",
		"<2026-12-10T16:55:02.000Z> [Notice] <MissionEnded> Received MissionEnded push message for: mission_id 11111111-1111-1111-1111-111111111111 - mission_state MISSION_STATE_COMPLETED",
		"<2026-12-10T16:56:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification \"Received Blueprint: Monde Arms Hiro: \" [3] to queue. New queue size: 1, MissionId: [00000000-0000-0000-0000-000000000000], ObjectiveId: []",
	}, "\n")
	if err := os.WriteFile(renamedPub, []byte(pubContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// Folder/file named LIVE that actually ran PTU (must be ignored).
	renamedPtu := filepath.Join(tmp, "LIVE-Game.log")
	ptuContent := strings.Join([]string{
		"<2026-12-15T10:00:00.000Z> Log started",
		"<2026-12-15T10:00:01.000Z> [Trace] Environment:   PTU",
		"<2026-12-15T10:00:01.000Z> [Trace] @env_session:  'ptu-sc-alpha-500-13400000'",
		"<2026-12-15T10:05:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification \"Contract Complete: PTU Only Contract: \" [1] to queue. New queue size: 1, MissionId: [99999999-9999-9999-9999-999999999999], ObjectiveId: []",
		"<2026-12-15T10:05:01.000Z> [Notice] <MissionEnded> Received MissionEnded push message for: mission_id 99999999-9999-9999-9999-999999999999 - mission_state MISSION_STATE_COMPLETED",
		"<2026-12-15T10:06:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification \"Received Blueprint: PTU Gun: \" [2] to queue. New queue size: 1, MissionId: [00000000-0000-0000-0000-000000000000], ObjectiveId: []",
	}, "\n")
	if err := os.WriteFile(renamedPtu, []byte(ptuContent), 0o644); err != nil {
		t.Fatal(err)
	}

	hist := ScanLogHistoryFromFiles([]string{renamedPub, renamedPtu})
	if hist.LogsFound != 2 || hist.PubLogs != 1 || hist.SkippedNonPubLogs != 1 {
		t.Fatalf("unexpected log counts: %+v", hist)
	}
	if len(hist.Completions) != 1 {
		t.Fatalf("expected 1 completion, got %+v", hist.Completions)
	}
	c := hist.Completions[0]
	if c.Count != 1 || c.DefinitionID != "22222222-2222-2222-2222-222222222222" || c.DebugName != "TheCollector_Intro" || c.Title != "Small Purchase Order" {
		t.Fatalf("unexpected completion entry: %+v", c)
	}
	if len(hist.AcceptedTitles) != 1 || !strings.HasPrefix(hist.AcceptedTitles[0], "Junior | DIRECT Medium Haul") {
		t.Fatalf("unexpected accepted titles: %+v", hist.AcceptedTitles)
	}
	if len(hist.Blueprints) != 1 || hist.Blueprints[0] != "Monde Arms Hiro" {
		t.Fatalf("unexpected blueprints: %+v", hist.Blueprints)
	}
}
