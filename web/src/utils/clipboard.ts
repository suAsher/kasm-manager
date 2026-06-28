export async function copyToClipboard(value: string) {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(value)
      return
    }
  } catch {
    // Fall back below. Clipboard API can be unavailable on plain HTTP.
  }

  const input = document.createElement('textarea')
  input.value = value
  input.setAttribute('readonly', 'true')
  input.style.left = '-9999px'
  input.style.position = 'fixed'
  document.body.append(input)
  input.select()
  document.execCommand('copy')
  input.remove()
}
