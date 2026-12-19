function trimPatchZero(version: string): string {
  return version.replace(/^(\d+\.\d+)\.0$/, '$1')
}

export const bundledAppVersion =
  trimPatchZero((typeof __APP_VERSION__ === 'string' ? __APP_VERSION__ : '').trim()) || '0.0'

export function formatAppVersion(value: unknown): string {
  const version = typeof value === 'string' ? value.trim() : ''
  return trimPatchZero(version || bundledAppVersion)
}
