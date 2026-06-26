import type { WorkspaceDraft } from './schema'

export function WizardAdvanced({
  draft,
  onChange,
}: {
  draft: WorkspaceDraft
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
}) {
  if (draft.resources.gpuCount <= 0) {
    return null
  }
  return (
    <section className="form-panel">
      <h2>高级调度</h2>
      <label>
        RuntimeClass
        <input
          onChange={(event) =>
            onChange(
              {
                ...draft,
                advanced: { ...draft.advanced, runtimeClassName: event.target.value },
              },
              'advanced.runtimeClassName',
            )
          }
          value={draft.advanced.runtimeClassName ?? ''}
        />
      </label>
      <label>
        节点选择器
        <input
          onChange={(event) =>
            onChange(
              {
                ...draft,
                advanced: { ...draft.advanced, nodeSelector: event.target.value },
              },
              'advanced.nodeSelector',
            )
          }
          placeholder="gpu=true"
          value={draft.advanced.nodeSelector ?? ''}
        />
      </label>
    </section>
  )
}
