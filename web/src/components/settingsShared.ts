const promptButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[34px]'
export const promptPrimaryClass = `${promptButtonClass} bg-cobalt-fill text-white hover:bg-cobalt-fill-hover`
export const promptSecondaryClass = `${promptButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`

export function errorText(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback
}
