package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func decodeStrict(t *testing.T, raw []byte, dst any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("strict decode into %T failed: %v", dst, err)
	}
}

func assertJSONRoundTripEqual(t *testing.T, name string, fixtureBytes []byte, dto any) {
	t.Helper()
	remarshaled, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("%s: marshal DTO: %v", name, err)
	}
	var want, got any
	if err := json.Unmarshal(fixtureBytes, &want); err != nil {
		t.Fatalf("%s: unmarshal fixture: %v", name, err)
	}
	if err := json.Unmarshal(remarshaled, &got); err != nil {
		t.Fatalf("%s: unmarshal remarshaled: %v", name, err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("%s: JSON round-trip mismatch\nwant: %s\ngot:  %s", name, string(fixtureBytes), string(remarshaled))
	}
}

// TestContractGoldenSchemas verifies D-11 single wire schema parity by strictly decoding
// ALL 9 golden JSON fixtures in api/schema/fixtures/*.json with DisallowUnknownFields()
// into Go DTOs and verifying exact round-trip marshaling plus negative F-13 leak guards.
func TestContractGoldenSchemas(t *testing.T) {
	fixturesDir := filepath.Join("..", "..", "api", "schema", "fixtures")

	entries, err := os.ReadDir(fixturesDir)
	if err != nil {
		t.Fatalf("read fixtures dir: %v", err)
	}
	jsonCount := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			jsonCount++
		}
	}
	if jsonCount != 9 {
		t.Fatalf("expected exactly 9 golden JSON fixtures in %s, found %d", fixturesDir, jsonCount)
	}

	readFix := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(fixturesDir, name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		return b
	}

	t.Run("error_envelope.json", func(t *testing.T) {
		raw := readFix("error_envelope.json")
		var dto ErrorEnvelope
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "error_envelope", raw, dto)
	})

	t.Run("auth_exchange.json", func(t *testing.T) {
		raw := readFix("auth_exchange.json")
		var dto AuthExchangeResponse
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "auth_exchange", raw, dto)
	})

	t.Run("health.json", func(t *testing.T) {
		raw := readFix("health.json")
		var dto HealthResponse
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "health", raw, dto)
	})

	t.Run("synced_diff_bundle.json", func(t *testing.T) {
		raw := readFix("synced_diff_bundle.json")
		var dto SyncedDiffBundleDTO
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "synced_diff_bundle", raw, dto)
	})

	t.Run("timeline_and_context.json", func(t *testing.T) {
		raw := readFix("timeline_and_context.json")
		var dto TimelineAndContextFixture
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "timeline_and_context", raw, dto)
	})

	t.Run("blind_pair.json", func(t *testing.T) {
		raw := readFix("blind_pair.json")
		var dto BlindPairDTO
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "blind_pair", raw, dto)

		// Negative F-13 leak guard: injecting arm/versionId/label/shownFirst/runId must FAIL strict decode.
		for _, badField := range []string{"arm", "versionId", "label", "shownFirst", "runId"} {
			var obj map[string]any
			_ = json.Unmarshal(raw, &obj)
			obj[badField] = "LEAKED"
			tampered, _ := json.Marshal(obj)
			var bad BlindPairDTO
			dec := json.NewDecoder(bytes.NewReader(tampered))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&bad); err == nil {
				t.Fatalf("BlindPairDTO accepted forbidden leak field %q", badField)
			}
		}
	})

	t.Run("plugin_scan_report.json", func(t *testing.T) {
		raw := readFix("plugin_scan_report.json")
		var dto PluginScanReportDTO
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "plugin_scan_report", raw, dto)
	})

	t.Run("rule_evidence.json", func(t *testing.T) {
		raw := readFix("rule_evidence.json")
		var dto RuleEvidenceSummaryDTO
		decodeStrict(t, raw, &dto)
		assertJSONRoundTripEqual(t, "rule_evidence", raw, dto)
	})

	t.Run("ws_events.json", func(t *testing.T) {
		raw := readFix("ws_events.json")
		var envelopes []WSEventEnvelope
		decodeStrict(t, raw, &envelopes)
		if len(envelopes) != 12 {
			t.Fatalf("expected all 12 WS event types in ws_events.json, got %d", len(envelopes))
		}
		assertJSONRoundTripEqual(t, "ws_events", raw, envelopes)

		// Strictly decode every single one of the 12 typed event payloads with DisallowUnknownFields().
		seen := make(map[string]bool, 12)
		for _, env := range envelopes {
			seen[env.Type] = true
			var target any
			switch env.Type {
			case "auth_ok":
				target = &WSAuthOkPayload{}
			case "resync_required":
				target = &WSResyncRequiredPayload{}
			case "experiment.status":
				target = &WSExperimentStatusPayload{}
			case "run.context_turn":
				target = &WSRunContextTurnPayload{}
			case "run.timeline_step":
				target = &WSRunTimelineStepPayload{}
			case "run.completed":
				target = &WSRunCompletedPayload{}
			case "verdict.updated":
				target = &WSVerdictUpdatedPayload{}
			case "plugin.progress":
				target = &WSPluginProgressPayload{}
			case "plugin.diagnostics":
				target = &WSPluginDiagnosticsPayload{}
			case "security.alert":
				target = &WSSecurityAlertPayload{}
			case "backup.progress":
				target = &WSBackupProgressPayload{}
			case "sync.progress":
				target = &WSSyncProgressPayload{}
			default:
				t.Fatalf("unexpected WS event type %q in golden fixture", env.Type)
			}
			decodeStrict(t, env.Payload, target)
			assertJSONRoundTripEqual(t, "ws_event:"+env.Type, env.Payload, target)
		}
		if len(seen) != 12 {
			t.Fatalf("expected 12 distinct WS event types, got %d", len(seen))
		}
	})
}
