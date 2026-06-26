type ResourceRow = {
  label: string
  value?: React.ReactNode
}

export function ResourceTable({ rows }: { rows: ResourceRow[] }) {
  return (
    <dl className="resource-table">
      {rows.map((row) => (
        <div key={row.label}>
          <dt>{row.label}</dt>
          <dd>{row.value || '—'}</dd>
        </div>
      ))}
    </dl>
  )
}
