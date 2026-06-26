import type { WorkspaceDraft } from './schema'

export function WizardBasics({
  draft,
  onChange,
  templates,
}: {
  draft: WorkspaceDraft
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
  templates: Array<{ name: string }>
}) {
  return (
    <section className="form-panel">
      <h2>基础</h2>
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
      <label>
        命名空间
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
