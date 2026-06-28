import { useState } from 'react'

import { copyToClipboard } from '../utils/clipboard'

export function CopyButton({
  label,
  value,
}: {
  label: string
  value: string | number | undefined
}) {
  const [copied, setCopied] = useState(false)
  const copyValue = String(value ?? '')

  if (!copyValue) {
    return null
  }

  async function handleCopy() {
    await copyToClipboard(copyValue)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }

  return (
    <button
      aria-label={label}
      className="copy-button"
      onClick={() => void handleCopy()}
      type="button"
    >
      {copied ? '已复制' : '复制'}
    </button>
  )
}
