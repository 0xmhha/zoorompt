package plugins

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// forbiddenRunCompletedKeys are unconditionally stripped if a generic map is passed for event/run.completed (F-32, D-10a).
var forbiddenRunCompletedKeys = []string{
	"trace",
	"traceBlob",
	"rawTrace",
	"rawTraceBlob",
	"raw_trace",
	"raw_trace_blob",
	"stderr",
	"stderrBlob",
	"stderr_blob",
	"loaded_list",
	"loadedList",
	"loadedListBlob",
	"loaded_list_blob",
	"private",
}

// BroadcastEvent delivers one of the 7 canonical lifecycle events (F-31) to all active subscribed plugins.
//
// Security guarantees:
//   - event/run.completed exposes ONLY replyBlob, cleanedTraceBlob, and writtenFiles (never raw trace/stderr/loaded_list, F-32, D-10a).
//   - event/prompt.changed never dispatches to plugins with network.allowed=true or llmCalls.allowed=true.
//   - Every candidate delivery is gated through egress.Gate.Prepare (Rows 21–22), running fail-closed D-12
//     redaction for redacted payloads sent to networked or synced-write plugins.
//   - Switching a plugin's dataClass cleanly restarts its process bound to the new ZOOROMPT_DATA_DIR (D-10e).
func (h *Host) BroadcastEvent(ctx context.Context, eventName string, dataClass store.DataClass, payload any) ([]EventDispatchResult, error) {
	if _, ok := validEventNames[eventName]; !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownEvent, eventName)
	}
	if !dataClass.Valid() {
		return nil, fmt.Errorf("%w: invalid dataClass %q", ErrPermissionDenied, dataClass)
	}
	if h.cfg.Store == nil {
		return nil, fmt.Errorf("plugin host store is nil")
	}

	sanitizedPayload, allowedBlobs, err := prepareEventPayload(eventName, payload)
	if err != nil {
		return nil, err
	}
	rawPayload, err := json.Marshal(sanitizedPayload)
	if err != nil {
		return nil, fmt.Errorf("marshal %s payload: %w", eventName, err)
	}

	installed, err := h.cfg.Store.ListPluginsWithState(ctx)
	if err != nil {
		return nil, err
	}

	results := []EventDispatchResult{}
	for _, pws := range installed {
		if !isPluginActiveAction(pws.Action) {
			continue
		}
		manifest, mErr := h.loadManifest(pws.Install.ManifestBlob)
		if mErr != nil {
			continue
		}
		granted := parseGrantedPermissions(pws.GrantedPermissions, manifest.Permissions)
		if !stringSliceContains(granted.Events, eventName) {
			continue
		}

		res := EventDispatchResult{
			InstallID: pws.Install.InstallID,
			PluginID:  pws.Install.PluginID,
		}

		// Defense-in-depth runtime enforcement of F-31 deterministic linter rule.
		if eventName == EventPromptChanged && (granted.Network.Allowed || granted.LLMCalls.Allowed) {
			res.Skipped = true
			res.Err = fmt.Errorf("%w: prompt.changed forbids network/llmCalls", ErrPermissionDenied)
			results = append(results, res)
			continue
		}

		// Skip plugins that were not granted this dataClass.
		if !stringSliceContains(granted.DataClasses, string(dataClass)) {
			res.Skipped = true
			results = append(results, res)
			continue
		}

		hasNetOrSynced := pluginHasNetworkOrSyncedWrite(granted, h.homeDir)
		localOnlyGranted := stringSliceContains(granted.DataClasses, string(store.ClassLocalOnly))

		payloadToSend := rawPayload
		if h.cfg.Gate != nil {
			prepared, prepErr := h.cfg.Gate.Prepare(ctx, egress.Request{
				Actor:                         "host",
				Target:                        "event/" + eventName,
				Destination:                   "plugin:" + pws.Install.PluginID,
				DestKind:                      egress.DestPlugin,
				Purpose:                       egress.PurposePluginEvent,
				DataClass:                     dataClass,
				PluginHasNetworkOrSyncedWrite: hasNetOrSynced,
				PluginLocalOnlyGranted:        localOnlyGranted,
				ContentType:                   "application/json",
			}, rawPayload)
			if prepErr != nil {
				res.Err = prepErr
				results = append(results, res)
				continue
			}
			payloadToSend = prepared.Payload
			res.Redacted = prepared.Redacted
		} else if hasNetOrSynced && (dataClass == store.ClassLocalOnly || dataClass == store.ClassRedacted) {
			// Fail closed even when Gate is nil.
			res.Err = fmt.Errorf("%w: egress gate required for networked/synced plugin on %s data", ErrPermissionDenied, dataClass)
			results = append(results, res)
			continue
		}

		var wireParams any
		if json.Valid(payloadToSend) {
			wireParams = json.RawMessage(payloadToSend)
		} else {
			wireParams = map[string]any{"redactedPayload": string(payloadToSend)}
		}

		proc, _, _, spawnErr := h.ensureProcess(ctx, pws.Install.InstallID, dataClass, "")
		if spawnErr != nil {
			res.Err = spawnErr
			results = append(results, res)
			continue
		}

		// Expose ONLY cleaned blob hashes from the delivered event (if any) without creating an active LLM task.
		if len(allowedBlobs) > 0 && !res.Redacted {
			proc.setLastEventBlobs(allowedBlobs)
		} else {
			proc.setLastEventBlobs(nil)
		}

		if sendErr := h.sendNotification(proc, "event/"+eventName, wireParams); sendErr != nil {
			res.Err = sendErr
			results = append(results, res)
			continue
		}

		res.Delivered = true
		results = append(results, res)
	}

	return results, nil
}

func prepareEventPayload(eventName string, payload any) (any, map[string]struct{}, error) {
	allowedBlobs := map[string]struct{}{}
	if eventName != EventRunCompleted {
		return payload, allowedBlobs, nil
	}

	// Strongly typed RunCompletedEventPayload guarantees zero raw trace/stderr/loaded_list fields.
	switch p := payload.(type) {
	case RunCompletedEventPayload:
		if p.WrittenFiles == nil {
			p.WrittenFiles = []WrittenFileRef{}
		}
		collectRunCompletedBlobs(p.ReplyBlob, p.CleanedTraceBlob, p.WrittenFiles, allowedBlobs)
		return p, allowedBlobs, nil
	case *RunCompletedEventPayload:
		if p == nil {
			return RunCompletedEventPayload{WrittenFiles: []WrittenFileRef{}}, allowedBlobs, nil
		}
		cp := *p
		if cp.WrittenFiles == nil {
			cp.WrittenFiles = []WrittenFileRef{}
		}
		collectRunCompletedBlobs(cp.ReplyBlob, cp.CleanedTraceBlob, cp.WrittenFiles, allowedBlobs)
		return cp, allowedBlobs, nil
	}

	// Fallback for generic maps/structs: marshal to map and unconditionally scrub forbidden raw-artifact keys.
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, fmt.Errorf("run.completed payload must be an object: %w", err)
	}
	for _, badKey := range forbiddenRunCompletedKeys {
		delete(m, badKey)
	}

	if v, ok := m["replyBlob"].(string); ok {
		if norm, err := store.NormalizeBlobHash(v); err == nil {
			allowedBlobs[norm] = struct{}{}
		}
	}
	if v, ok := m["cleanedTraceBlob"].(string); ok {
		if norm, err := store.NormalizeBlobHash(v); err == nil {
			allowedBlobs[norm] = struct{}{}
		}
	}
	if wfs, ok := m["writtenFiles"].([]any); ok {
		for _, item := range wfs {
			if obj, ok := item.(map[string]any); ok {
				if b, ok := obj["blob"].(string); ok {
					if norm, err := store.NormalizeBlobHash(b); err == nil {
						allowedBlobs[norm] = struct{}{}
					}
				}
			}
		}
	}
	return m, allowedBlobs, nil
}

func collectRunCompletedBlobs(replyBlob, cleanedTraceBlob string, written []WrittenFileRef, out map[string]struct{}) {
	if norm, err := store.NormalizeBlobHash(replyBlob); err == nil {
		out[norm] = struct{}{}
	}
	if norm, err := store.NormalizeBlobHash(cleanedTraceBlob); err == nil {
		out[norm] = struct{}{}
	}
	for _, wf := range written {
		if norm, err := store.NormalizeBlobHash(wf.Blob); err == nil {
			out[norm] = struct{}{}
		}
	}
}

func pluginHasNetworkOrSyncedWrite(granted Permissions, homeDir string) bool {
	if granted.Network.Allowed {
		return true
	}
	for _, wScope := range granted.Files.Write {
		res, err := osx.IsRemoteOrSyncedPath(wScope, homeDir)
		if err != nil || res.IsRemote {
			return true
		}
	}
	return false
}
