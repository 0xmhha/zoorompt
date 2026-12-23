import React from "react";
import type { WSConnectionState } from "../api/ws";
import type {
  ActiveRunTelemetry,
  PluginProgressTelemetry,
} from "../state/workspaceReducer";
import { IconStop } from "./Icons";

export interface BottomTelemetryStripProps {
  wsState: WSConnectionState;
  lastSeq: number;
  activeRun: ActiveRunTelemetry | null;
  pluginProgress?: PluginProgressTelemetry | null;
  auditCount: number;
  emergencyStopActive: boolean;
  onEmergencyStop: () => void;
  onOpenAudit: () => void;
}

export const BottomTelemetryStrip: React.FC<BottomTelemetryStripProps> = ({
  wsState,
  lastSeq,
  activeRun,
  pluginProgress = null,
  auditCount,
  emergencyStopActive,
  onEmergencyStop,
  onOpenAudit,
}) => {
  const wsDotClass =
    wsState === "connected"
      ? "dot-pass"
      : wsState === "reconnecting" || wsState === "authenticating"
        ? "dot-warn"
        : "dot-muted";

  return (
    <footer className="statusbar" role="contentinfo">
      <div className="statusbar-group" aria-live="polite">
        <span className="row-inline">
          <span className={`dot ${wsDotClass}`} />
          <span>ws:{wsState}</span>
        </span>
        <span>seq:{lastSeq}</span>
        {activeRun ? (
          <span>
            slot:{activeRun.label} [{activeRun.status}]
          </span>
        ) : (
          <span>slots:idle</span>
        )}
        {pluginProgress && (
          <span>
            plugin:{pluginProgress.pluginId} ({pluginProgress.message}
            {pluginProgress.percentage !== undefined
              ? ` ${Math.round(pluginProgress.percentage)}%`
              : ""}
            )
          </span>
        )}
      </div>

      <div className="statusbar-group">
        <button
          type="button"
          className="statusbar-btn stop-btn"
          onClick={onEmergencyStop}
          title="Emergency Stop: terminate all active runner/plugin process groups (⌘., INF-04)"
        >
          <IconStop size={12} />
          <span>
            {emergencyStopActive ? "Stopped (⌘.)" : "Emergency Stop ⌘."}
          </span>
        </button>

        <button
          type="button"
          className="statusbar-btn"
          onClick={onOpenAudit}
          title="Inspect local egress & security audit log"
        >
          <span>audit:{auditCount}</span>
        </button>
      </div>
    </footer>
  );
};
