import type { WorkspaceDraft } from './schema'

export function WizardBasics({
  draft,
  namespaces,
  onChange,
  templates,
}: {
  draft: WorkspaceDraft
  namespaces: Array<{ name: string }>
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
  templates: Array<{ name: string }>
}) {
  const namespaceOptions = namespaces.some((namespace) => namespace.name === draft.metadata.namespace)
    ? namespaces
    : [{ name: draft.metadata.namespace }, ...namespaces]

  return (
    <section className="form-panel">
      <h2>基础</h2>
      {draft.batch.enabled ? (
        <>
          <label>
            名称前缀
            <input
              onChange={(event) =>
                onChange(
                  { ...draft, batch: { ...draft.batch, namePrefix: event.target.value } },
                  'batch.namePrefix',
                )
              }
              placeholder="browser"
              value={draft.batch.namePrefix}
            />
          </label>
          <div className="form-row">
            <label>
              数量
              <input
                min={1}
                max={200}
                onChange={(event) =>
                  onChange(
                    {
                      ...draft,
                      batch: {
                        ...draft.batch,
                        count:
                          event.target.value === ''
                            ? 0
                            : Number.parseInt(event.target.value, 10) || 0,
                      },
                    },
                    'batch.count',
                  )
                }
                type="number"
                value={draft.batch.count || ''}
              />
            </label>
            <label>
              起始序号
              <input
                min={1}
                onChange={(event) =>
                  onChange(
                    {
                      ...draft,
                      batch: {
                        ...draft.batch,
                        startIndex:
                          event.target.value === ''
                            ? 0
                            : Number.parseInt(event.target.value, 10) || 0,
                      },
                    },
                    'batch.startIndex',
                  )
                }
                type="number"
                value={draft.batch.startIndex || ''}
              />
            </label>
          </div>
          <p className="muted">
            将创建 {draft.batch.namePrefix || '前缀'}-{draft.batch.startIndex || 1} 到{' '}
            {draft.batch.namePrefix || '前缀'}-
            {(draft.batch.startIndex || 1) + Math.max(draft.batch.count || 1, 1) - 1}
          </p>
        </>
      ) : (
        <label>
          名称
          <input
            onChange={(event) =>
              onChange(
                { ...draft, metadata: { ...draft.metadata, name: event.target.value } },
                'metadata.name',
              )
            }
            value={draft.metadata.name}
          />
        </label>
      )}
      <label className="checkbox-label">
        <input
          checked={draft.batch.enabled}
          onChange={(event) =>
            onChange(
              {
                ...draft,
                batch: {
                  ...draft.batch,
                  enabled: event.target.checked,
                  namePrefix:
                    event.target.checked && !draft.batch.namePrefix
                      ? draft.metadata.name
                      : draft.batch.namePrefix,
                },
              },
              'batch.enabled',
            )
          }
          type="checkbox"
        />
        批量创建
      </label>
      <label>
        命名空间
        <select
          disabled={draft.metadata.createNamespace}
          onChange={(event) =>
            onChange(
              {
                ...draft,
                metadata: {
                  ...draft.metadata,
                  createNamespace: false,
                  namespace: event.target.value,
                },
              },
              'metadata.namespace',
            )
          }
          value={draft.metadata.namespace}
        >
          {namespaceOptions.map((namespace) => (
            <option key={namespace.name} value={namespace.name}>
              {namespace.name}
            </option>
          ))}
        </select>
      </label>
      <label className="checkbox-label">
        <input
          checked={draft.metadata.createNamespace}
          onChange={(event) =>
            onChange(
              {
                ...draft,
                metadata: { ...draft.metadata, createNamespace: event.target.checked },
              },
              'metadata.createNamespace',
            )
          }
          type="checkbox"
        />
        创建新命名空间
      </label>
      {draft.metadata.createNamespace ? (
        <label>
          新命名空间名称
          <input
            onChange={(event) =>
              onChange(
                { ...draft, metadata: { ...draft.metadata, namespace: event.target.value } },
                'metadata.namespace',
              )
            }
            value={draft.metadata.namespace}
          />
        </label>
      ) : null}
      <label>
        模板
        <select
          onChange={(event) =>
            onChange(
              { ...draft, image: { ...draft.image, templateRef: event.target.value } },
              'image.templateRef',
            )
          }
          value={draft.image.templateRef ?? ''}
        >
          <option value="">不使用模板</option>
          {templates.map((template) => (
            <option key={template.name} value={template.name}>
              {template.name}
            </option>
          ))}
        </select>
      </label>
      <label>
        镜像
        <input
          onChange={(event) =>
            onChange(
              { ...draft, image: { ...draft.image, repository: event.target.value } },
              'image.repository',
            )
          }
          value={draft.image.repository}
        />
      </label>
    </section>
  )
}
