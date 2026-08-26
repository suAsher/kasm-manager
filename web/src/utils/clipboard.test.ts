import { afterEach, describe, expect, it, vi } from 'vitest'

import { copyToClipboard } from './clipboard'

afterEach(() => {
  vi.unstubAllGlobals()
  Reflect.deleteProperty(document, 'execCommand')
})

describe('copyToClipboard', () => {
  it('reports success when the Clipboard API accepts the value', async () => {
    // Arrange
    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })

    // Act
    const copied = await copyToClipboard('https://portal.example/d/x?t=1')

    // Assert
    expect(copied).toBe(true)
    expect(writeText).toHaveBeenCalledWith('https://portal.example/d/x?t=1')
  })

  it('reports failure when the legacy path silently refuses', async () => {
    // Arrange: this is the case that mattered in production. The console runs on
    // a self-signed certificate, so the browser withholds the Clipboard API, and
    // execCommand returns false rather than throwing because the copy happens
    // after an awaited network call — outside the user gesture. Reporting
    // success here told people a link was on their clipboard when it was not.
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
    Object.defineProperty(document, 'execCommand', { configurable: true, value: () => false })

    // Act
    const copied = await copyToClipboard('https://portal.example/d/x?t=1')

    // Assert
    expect(copied).toBe(false)
  })

  it('falls back to the legacy path when the Clipboard API rejects', async () => {
    // Arrange
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: () => Promise.reject(new Error('not allowed')) },
    })
    const execCommand = vi.fn(() => true)
    Object.defineProperty(document, 'execCommand', { configurable: true, value: execCommand })

    // Act
    const copied = await copyToClipboard('value')

    // Assert
    expect(copied).toBe(true)
    expect(execCommand).toHaveBeenCalledWith('copy')
  })
})
