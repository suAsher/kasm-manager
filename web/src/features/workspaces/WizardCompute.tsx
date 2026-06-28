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
          placeholder="留空不设置 request"
          value={draft.resources.cpuRequest}
        />
      </label>
      <label>
        CPU 限制
        <input
          onChange={(event) =>
            onChange(
              { ...draft, resources: { ...draft.resources, cpuLimit: event.target.value } },
              'resources.cpuLimit',
            )
          }
          placeholder="留空不限制"
          value={draft.resources.cpuLimit}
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
          placeholder="留空不设置 request"
          value={draft.resources.memoryRequest}
        />
      </label>
      <label>
        内存限制
        <input
          onChange={(event) =>
            onChange(
              { ...draft, resources: { ...draft.resources, memoryLimit: event.target.value } },
              'resources.memoryLimit',
            )
          }
          placeholder="留空不限制"
          value={draft.resources.memoryLimit}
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
