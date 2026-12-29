/**
 * Reviewed browser adapter for opening external Forge/CI URLs safely in a new tab.
 */
export function openExternalUrl(url: string): void {
  if (typeof window === 'undefined') return
  window.open(url, '_blank', 'noopener,noreferrer')
}
