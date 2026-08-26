import type { WorkspaceDraft } from './schema'

export function WizardAccess({
  draft,
  onChange,
}: {
  draft: WorkspaceDraft
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
}) {
  return (
    <section className="form-panel">
      <h2>访问</h2>
      <label>
        <input
          checked={draft.access.type === 'Portal'}
          onChange={() =>
            onChange({ ...draft, access: { ...draft.access, type: 'Portal' } }, 'access.type')
          }
          type="radio"
        />
        统一门户（推荐，不占用 NodePort）
      </label>
      <label>
        <input
          checked={draft.access.type === 'NodePort'}
          onChange={() =>
            onChange({ ...draft, access: { ...draft.access, type: 'NodePort' } }, 'access.type')
          }
          type="radio"
        />
        使用 NodePort
      </label>
      <label>
        <input
          checked={draft.access.type === 'Ingress'}
          onChange={() =>
            onChange({ ...draft, access: { ...draft.access, type: 'Ingress' } }, 'access.type')
          }
          type="radio"
        />
        Ingress
      </label>
      <label>
        <input
          checked={draft.access.type === 'LoadBalancer'}
          onChange={() =>
            onChange(
              { ...draft, access: { ...draft.access, type: 'LoadBalancer' } },
              'access.type',
            )
          }
          type="radio"
        />
        LoadBalancer
      </label>
      {draft.access.type === 'NodePort' ? (
        <label>
          NodePort
          <input
            onChange={(event) =>
              onChange(
                {
                  ...draft,
                  access: { ...draft.access, nodePort: Number(event.target.value || 0) },
                },
                'access.nodePort',
              )
            }
            type="number"
            value={draft.access.nodePort ?? ''}
          />
        </label>
      ) : draft.access.type === 'Ingress' ? (
        <>
          <label>
            域名
            <input
              onChange={(event) =>
                onChange(
                  { ...draft, access: { ...draft.access, hostname: event.target.value } },
                  'access.hostname',
                )
              }
              required
              value={draft.access.hostname ?? ''}
            />
          </label>
          <label>
            <input
              checked={draft.access.tlsEnabled}
              onChange={(event) =>
                onChange(
                  {
                    ...draft,
                    access: { ...draft.access, tlsEnabled: event.target.checked },
                  },
                  'access.tlsEnabled',
                )
              }
              type="checkbox"
            />
            启用 TLS
          </label>
          {draft.access.tlsEnabled ? (
            <label>
              TLS Secret
              <input
                onChange={(event) =>
                  onChange(
                    {
                      ...draft,
                      access: { ...draft.access, tlsSecretName: event.target.value },
                    },
                    'access.tlsSecretName',
                  )
                }
                required
                value={draft.access.tlsSecretName ?? ''}
              />
            </label>
          ) : null}
        </>
      ) : null}
    </section>
  )
}
