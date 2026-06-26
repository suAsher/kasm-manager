import type { WorkspacePhase } from '../features/workspaces/api'

const phaseLabels: Record<string, string> = {
  Degraded: 'Degraded',
  Failed: 'Failed',
  Pending: 'Pending',
  Running: 'Running',
  Stopped: 'Stopped',
}

export function StatusBadge({ phase }: { phase?: WorkspacePhase }) {
  const normalized = phase || 'Pending'
  return (
    <span className={`status-badge status-${normalized.toLowerCase()}`}>
      {phaseLabels[normalized] ?? normalized}
    </span>
  )
}
