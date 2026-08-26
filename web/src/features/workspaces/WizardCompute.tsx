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
        GPU 模式
        <select
          onChange={(event) =>
            onChange(
              {
                ...draft,
                resources: {
                  ...draft.resources,
                  gpuMode: event.target.value as WorkspaceDraft['resources']['gpuMode'],
                },
              },
              'resources.gpuMode',
            )
          }
          value={draft.resources.gpuMode}
        >
          <option value="None">不使用 GPU</option>
          <option value="Shared">共享 GPU（按算力和显存切分）</option>
          <option value="Exclusive">独占整卡</option>
        </select>
      </label>
      {draft.resources.gpuMode === 'Exclusive' ? (
        <label>
          GPU 数量
          <input
            min={1}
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
      ) : null}
      {draft.resources.gpuMode === 'Shared' ? (
        <>
          <label>
            算力占比（1-100，留空用集群默认）
            <input
              max={100}
              min={0}
              onChange={(event) =>
                onChange(
                  {
                    ...draft,
                    resources: { ...draft.resources, gpuCores: Number(event.target.value || 0) },
                  },
                  'resources.gpuCores',
                )
              }
              type="number"
              value={draft.resources.gpuCores || ''}
            />
          </label>
          <label>
            显存 MiB（留空用集群默认）
            <input
              min={0}
              onChange={(event) =>
                onChange(
                  {
                    ...draft,
                    resources: {
                      ...draft.resources,
                      gpuMemoryMiB: Number(event.target.value || 0),
                    },
                  },
                  'resources.gpuMemoryMiB',
                )
              }
              type="number"
              value={draft.resources.gpuMemoryMiB || ''}
            />
          </label>
        </>
      ) : null}
    </section>
  )
}
