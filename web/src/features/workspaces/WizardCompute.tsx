import type { WorkspaceDraft } from './schema'

export function WizardCompute({
  draft,
  onChange,
}: {
  draft: WorkspaceDraft
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
}) {
  return (
    <section className="form-panel">
      <h2>计算</h2>
      <label>
        CPU 请求
        <input
          onChange={(event) =>
            onChange(
              { ...draft, resources: { ...draft.resources, cpuRequest: event.target.value } },
              'resources.cpuRequest',
            )
          }
          value={draft.resources.cpuRequest}
        />
      </label>
      <label>
        内存请求
        <input
          onChange={(event) =>
            onChange(
              { ...draft, resources: { ...draft.resources, memoryRequest: event.target.value } },
              'resources.memoryRequest',
            )
          }
          value={draft.resources.memoryRequest}
        />
      </label>
      <label>
        GPU 数量
        <input
          min={0}
          onChange={(event) =>
            onChange(
              {
                ...draft,
                resources: { ...draft.resources, gpuCount: Number(event.target.value || 0) },
              },
              'resources.gpuCount',
            )
          }
          type="number"
          value={draft.resources.gpuCount}
        />
      </label>
    </section>
  )
}
