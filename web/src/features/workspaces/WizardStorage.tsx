import type { PersistentVolumeClaim } from './api'
import type { WorkspaceDraft } from './schema'

export function WizardStorage({
  draft,
  onChange,
  volumes,
}: {
  draft: WorkspaceDraft
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
  volumes: PersistentVolumeClaim[]
}) {
  const firstClaim = volumes[0]?.metadata.name
  return (
    <section className="form-panel">
      <h2>存储</h2>
      <label>
        <input
          checked={draft.storage.mode === 'none'}
          onChange={() =>
            onChange({ ...draft, storage: { ...draft.storage, mode: 'none' } }, 'storage.mode')
          }
          type="radio"
        />
        不使用 PVC（最快）
      </label>
      <label>
        <input
          checked={draft.storage.mode === 'new'}
          onChange={() =>
            onChange({ ...draft, storage: { ...draft.storage, mode: 'new' } }, 'storage.mode')
          }
          type="radio"
        />
        新建 PVC
      </label>
      <label>
        <input
          checked={draft.storage.mode === 'existing'}
          onChange={() =>
            onChange(
              {
                ...draft,
                storage: {
                  ...draft.storage,
                  claimName: draft.storage.claimName || firstClaim,
                  mode: 'existing',
                },
              },
              'storage.mode',
            )
          }
          type="radio"
        />
        使用已有 PVC
      </label>
      {draft.storage.mode === 'existing' ? (
        <label>
          已有 PVC
          <select
            onChange={(event) =>
              onChange(
                { ...draft, storage: { ...draft.storage, claimName: event.target.value } },
                'storage.claimName',
              )
            }
            value={draft.storage.claimName ?? firstClaim ?? ''}
          >
            {volumes.map((volume) => (
              <option key={volume.metadata.name} value={volume.metadata.name}>
                {volume.metadata.name}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      {draft.storage.mode === 'new' ? (
        <>
          <label>
            StorageClass
            <input
              onChange={(event) =>
                onChange(
                  {
                    ...draft,
                    storage: { ...draft.storage, storageClassName: event.target.value },
                  },
                  'storage.storageClassName',
                )
              }
              value={draft.storage.storageClassName}
            />
          </label>
          <label>
            容量
            <input
              onChange={(event) =>
                onChange(
                  { ...draft, storage: { ...draft.storage, size: event.target.value } },
                  'storage.size',
                )
              }
              value={draft.storage.size}
            />
          </label>
        </>
      ) : null}
    </section>
  )
}
