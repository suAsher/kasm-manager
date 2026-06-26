export type ConfirmDialogProps = {
  confirmLabel?: string
  description: React.ReactNode
  isBusy?: boolean
  onCancel: () => void
  onConfirm: () => void
  title: string
}

export function ConfirmDialog({
  confirmLabel = '确认',
  description,
  isBusy,
  onCancel,
  onConfirm,
  title,
}: ConfirmDialogProps) {
  const titleID = `dialog-${title}`
  return (
    <div className="dialog-backdrop">
      <section aria-labelledby={titleID} aria-modal="true" className="dialog" role="dialog">
        <h2 id={titleID}>{title}</h2>
        <div className="dialog-body">{description}</div>
        <div className="dialog-actions">
          <button className="ghost-button" disabled={isBusy} onClick={onCancel} type="button">
            取消
          </button>
          <button className="danger-button" disabled={isBusy} onClick={onConfirm} type="button">
            {isBusy ? '处理中…' : confirmLabel}
          </button>
        </div>
      </section>
    </div>
  )
}
