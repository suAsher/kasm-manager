import type { WorkspaceDraft } from './schema'

export function WizardCredentials({
  draft,
  onChange,
}: {
  draft: WorkspaceDraft
  onChange: (draft: WorkspaceDraft, dirtyField?: string) => void
}) {
  return (
    <section className="form-panel">
      <h2>密码</h2>
      <label className="checkbox-label">
        <input
          checked={draft.credentials.mode === 'random'}
          name="credential-mode"
          onChange={() =>
            onChange(
              {
                ...draft,
                credentials: { ...draft.credentials, mode: 'random', password: '' },
              },
              'credentials.mode',
            )
          }
          type="radio"
        />
        随机密码
      </label>
      <p className="muted">每个工作区生成独立随机密码，适合按人隔离。</p>

      <label className="checkbox-label">
        <input
          checked={draft.credentials.mode === 'custom'}
          name="credential-mode"
          onChange={() =>
            onChange(
              {
                ...draft,
                credentials: { ...draft.credentials, mode: 'custom' },
              },
              'credentials.mode',
            )
          }
          type="radio"
        />
        统一密码
      </label>
      <p className="muted">单个或批量创建时，所有工作区使用同一个 Kasm 登录密码。</p>

      {draft.credentials.mode === 'custom' ? (
        <label>
          Kasm 访问密码
          <input
            autoComplete="new-password"
            minLength={8}
            onChange={(event) =>
              onChange(
                {
                  ...draft,
                  credentials: { ...draft.credentials, password: event.target.value },
                },
                'credentials.password',
              )
            }
            type="password"
            value={draft.credentials.password}
          />
        </label>
      ) : null}
      <p className="muted">密码只会在创建时写入 Kubernetes Secret，不会出现在预览 YAML。</p>
    </section>
  )
}
