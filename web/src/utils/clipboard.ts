/**
 * Copies text, reporting whether it actually landed in the clipboard.
 *
 * The boolean matters. Both paths here can fail without throwing:
 *
 *   - navigator.clipboard is absent outside a secure context, and a browser
 *     treats an origin whose certificate it does not trust — a self-signed one,
 *     for instance — as insecure.
 *   - document.execCommand returns false rather than throwing when it is called
 *     outside a user gesture, which is exactly where a copy lands when the value
 *     had to be fetched first.
 *
 * Reporting success in either case tells someone their link is on the clipboard
 * when it is not, and they discover it only after pasting nothing to a
 * colleague. Callers are expected to offer the value some other way on false.
 */
export async function copyToClipboard(value: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(value)
      return true
    }
  } catch {
    // Fall through to the legacy path.
  }

  const input = document.createElement('textarea')
  input.value = value
  input.setAttribute('readonly', 'true')
  input.style.left = '-9999px'
  input.style.position = 'fixed'
  document.body.append(input)
  input.select()
  let copied = false
  try {
    copied = document.execCommand('copy')
  } catch {
    copied = false
  }
  input.remove()
  return copied
}
