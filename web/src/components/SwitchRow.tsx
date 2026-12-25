import type { JSX } from 'react'

export function SwitchRow({
  id,
  label,
  description,
  checked,
  disabled = false,
  onToggle,
}: {
  id: string
  label: string
  description: string
  checked: boolean
  disabled?: boolean
  onToggle: (checked: boolean) => void
}): JSX.Element {
  return (
    <div className="flex items-center justify-between gap-4 px-4 py-3 sm:px-5">
      <div className="min-w-0">
        <p id={`${id}-label`} className="text-sm font-medium text-ink">{label}</p>
        <p className="mt-0.5 max-w-[60ch] text-[13px] leading-[1.45] text-muted">{description}</p>
      </div>
      <button
        type="button" role="switch" disabled={disabled} aria-checked={checked} aria-labelledby={`${id}-label`}
        onClick={() => onToggle(!checked)}
        className="flex min-h-[44px] min-w-[44px] shrink-0 items-center justify-center rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[36px] sm:min-w-[36px]"
      >
        <span aria-hidden="true" className={`relative inline-flex h-6 w-10 items-center rounded-full transition-colors duration-150 ${checked ? 'bg-cobalt-fill' : 'bg-border'}`}>
          <span className={`inline-block h-[18px] w-[18px] rounded-full bg-canvas dark:bg-ink shadow transition-transform duration-150 ${checked ? 'translate-x-[20px]' : 'translate-x-[3px]'}`} />
        </span>
      </button>
    </div>
  )
}
