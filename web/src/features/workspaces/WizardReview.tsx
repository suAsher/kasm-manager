export function WizardReview({ yaml }: { yaml: string }) {
  return (
    <section className="form-panel">
      <h2>预览</h2>
      <pre className="yaml-preview">{yaml || '点击“生成预览”查看即将创建的 Kubernetes YAML。'}</pre>
    </section>
  )
}
