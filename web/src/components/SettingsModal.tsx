import { useEffect, useMemo, useRef, useState, type JSX, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import type { FeedPatch } from '../api/client'
import type {
  APIToken,
  AuthStatus,
  Category,
  ConnectBlueskyInput,
  ConnectFeedbackInput,
  ConnectJSONFeedInput,
  CreateTokenResult,
  DiscoveredFeed,
  PasskeyRecord,
  PromptSetting,
  SidebarFeed,
  SocialAccount,
  SocialSource,
  SocialSourcesResponse,
  UpdateSocialSourceInput,
} from '../api/types'
import type { ReleaseNoteEntry } from '../lib/changelog'
import { useFeatures } from '../state/features'
import type {
  CardViewPreference,
  CollapseSourcesPreference,
  DuoGutterPreference,
  SwipeAction,
  TextSizePreference,
  ThemePreference,
  UxSettings,
} from '../lib/uxSettings'
import { AccountSettingsPane, useAccountSettings } from './AccountSettingsPane'
import { CaptureSettingsPane, useCaptureSettings } from './CaptureSettingsPane'
import { FeedsSettingsPane, type FeedsSettingsPaneHandle } from './FeedsSettingsPane'
import { PromptsSettingsPane, usePromptsSettings } from './PromptsSettingsPane'
import { ReleasesSettingsPane } from './ReleasesSettingsPane'
import { SocialSettingsPane, type SocialSettingsPaneHandle } from './SocialSettingsPane'

import { TagReviewPane } from './TagReviewPane'

export type SettingsTab =
  | 'feeds'
  | 'social'
  | 'ux'
  | 'prompts'
  | 'tag-review'
  | 'capture'
  | 'account'
  | 'releases'

export interface SettingsModalProps {
  open: boolean
  settings: UxSettings
  onChange: (patch: Partial<UxSettings>) => void
  onReset: () => void
  onClose: () => void
  isOffline?: boolean
  onTagRuleSaved?: () => void
  initialTab?: SettingsTab
  initialEditFeedId?: number | null
  initialAddFeedOpen?: boolean
  feeds?: SidebarFeed[]
  categories?: Category[]
  exportOPMLUrl?: string
  onDiscover?: (url: string) => Promise<DiscoveredFeed[]>
  onCreateFeed?: (input: {
    url: string
    title?: string
    category_id?: number | null
  }) => Promise<void>
  onUpdateFeed?: (id: number, patch: FeedPatch) => Promise<void>
  onDeleteFeed?: (id: number) => Promise<void>
  onImportOPML?: (file: File) => Promise<void>
  onLoadSocialSources?: () => Promise<SocialSourcesResponse>
  onConnectFeedback?: (input: ConnectFeedbackInput) => Promise<SocialSource>
  onConnectBluesky?: (input: ConnectBlueskyInput) => Promise<SocialSource>
  onConnectJSONFeed?: (input: ConnectJSONFeedInput) => Promise<SocialSource>
  onUpdateSocialSource?: (
    id: number,
    patch: UpdateSocialSourceInput,
  ) => Promise<SocialSource>
  onDisconnectSocialSource?: (id: number) => Promise<void>
  onSyncSocialSource?: (id: number) => Promise<void>
  onSetSocialAccountMuted?: (
    id: number,
    muted: boolean,
  ) => Promise<SocialAccount>
  onLoadPrompts?: () => Promise<PromptSetting[]>
  onSavePrompt?: (key: string, prompt: string) => Promise<PromptSetting>
  onResetPrompt?: (key: string) => Promise<PromptSetting>
  onLoadTokens?: () => Promise<APIToken[]>
  onCreateToken?: (name: string) => Promise<CreateTokenResult>
  onDeleteToken?: (id: number) => Promise<void>
  auth?: AuthStatus | null
  onLoadPasskeys?: () => Promise<PasskeyRecord[]>
  onRegisterPasskey?: (name: string) => Promise<PasskeyRecord>
  onDeletePasskey?: (id: number) => Promise<void>
  onChangePassword?: (currentPassword: string, newPassword: string) => Promise<void>
  onLogout?: () => Promise<void> | void
  onLogoutAll?: () => Promise<void> | void
  releaseNotes?: ReadonlyArray<ReleaseNoteEntry>
}

interface PillOption<T extends string> {
  value: T
  label: string
}

type PendingDiscardAction =
  | { type: 'close' }
  | { type: 'tab'; tab: SettingsTab }

const SWIPE_OPTIONS: ReadonlyArray<PillOption<SwipeAction>> = [
  { value: 'read', label: 'Mark read' }, { value: 'save', label: 'Save' },
  { value: 'mute', label: 'Less like this' }, { value: 'off', label: 'Off' },
]

const GUTTER_OPTIONS: ReadonlyArray<PillOption<DuoGutterPreference>> = [
  { value: 'auto', label: 'Auto (Duo gutter)' }, { value: 'right', label: 'Right gutter' },
  { value: 'left', label: 'Left gutter' }, { value: 'bottom', label: 'Bottom bar' },
]

const TEXT_SIZE_OPTIONS: ReadonlyArray<PillOption<TextSizePreference>> = [
  { value: 'standard', label: 'Standard' }, { value: 'large', label: 'Large' },
]

const CARD_VIEW_OPTIONS: ReadonlyArray<PillOption<CardViewPreference>> = [
  { value: 'auto', label: 'Auto (mobile)' }, { value: 'compact', label: 'Compact' },
  { value: 'full', label: 'Full' },
]

const COLLAPSE_SOURCES_OPTIONS: ReadonlyArray<PillOption<CollapseSourcesPreference>> = [
  { value: 'mobile', label: 'Mobile only' }, { value: 'always', label: 'Always' },
  { value: 'never', label: 'Never' },
]

const THEME_OPTIONS: ReadonlyArray<PillOption<ThemePreference>> = [
  { value: 'system', label: 'Match device' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
]

const headingClass =
  'border-b border-border-subtle bg-surface/60 px-4 py-2 text-[11px] font-semibold uppercase tracking-[0.09em] text-muted sm:px-5'
const footerButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[36px]'
const pillClass =
  'inline-flex min-h-[44px] items-center justify-center rounded-full border px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[34px]'
const confirmButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[36px]'
const tabButtonClass = (active: boolean): string =>
  `inline-flex min-h-[44px] shrink-0 items-center justify-center gap-2 whitespace-nowrap rounded-lg px-3 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt md:min-h-[36px] md:w-full md:justify-between md:px-2.5 ${
    active
      ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.08)] dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)] ring-1 ring-border/80'
      : 'text-muted hover:bg-surface-hover hover:text-ink'
  }`

const TAB_IDS: Record<SettingsTab, string> = {
  feeds: 'settings-tab-feeds',
  social: 'settings-tab-social',
  ux: 'settings-tab-ux',
  prompts: 'settings-tab-prompts',
  'tag-review': 'settings-tab-tag-review',
  capture: 'settings-tab-capture',
  account: 'settings-tab-account',
  releases: 'settings-tab-releases',
}

const PANEL_IDS: Record<SettingsTab, string> = {
  feeds: 'settings-panel-feeds',
  social: 'settings-panel-social',
  ux: 'settings-panel-ux',
  prompts: 'settings-panel-prompts',
  'tag-review': 'settings-panel-tag-review',
  capture: 'settings-panel-capture',
  account: 'settings-panel-account',
  releases: 'settings-panel-releases',
}

const TAB_LABELS: Record<SettingsTab, string> = {
  feeds: 'Feeds',
  social: 'Social',
  ux: 'Reading',
  prompts: 'Prompts',
  'tag-review': 'Tag review',
  capture: 'Capture',
  account: 'Account',
  releases: 'Releases',
}

function resolveInitialTab(
  visibleTabs: SettingsTab[],
  opts: {
    initialTab?: SettingsTab
    initialEditFeedId?: number | null
    initialAddFeedOpen?: boolean
  },
): SettingsTab {
  if (
    (opts.initialEditFeedId != null || opts.initialAddFeedOpen) &&
    visibleTabs.includes('feeds')
  ) {
    return 'feeds'
  }
  if (opts.initialTab && visibleTabs.includes(opts.initialTab)) {
    return opts.initialTab
  }
  return 'ux'
}

const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary:not([tabindex="-1"]), [tabindex]:not([tabindex="-1"])'

function isHiddenInClosedDetails(el: HTMLElement): boolean {
  let current: HTMLElement | null = el
  while (current) {
    const closedDetails: HTMLDetailsElement | null = current.closest('details:not([open])')
    if (!closedDetails) return false
    if (
      current.tagName === 'SUMMARY' &&
      current.parentElement === closedDetails
    ) {
      current = closedDetails.parentElement
      continue
    }
    return true
  }
  return false
}

function SwitchRow({
  id,
  label,
  description,
  checked,
  onToggle,
}: {
  id: string
  label: string
  description: string
  checked: boolean
  onToggle: (checked: boolean) => void
}): JSX.Element {
  return (
    <div className="flex items-center justify-between gap-4 px-4 py-3 sm:px-5">
      <div className="min-w-0">
        <p id={`${id}-label`} className="text-sm font-medium text-ink">{label}</p>
        <p className="mt-0.5 max-w-[60ch] text-[13px] leading-[1.45] text-muted">{description}</p>
      </div>
      <button
        type="button" role="switch" aria-checked={checked} aria-labelledby={`${id}-label`}
        onClick={() => onToggle(!checked)}
        className="flex min-h-[44px] min-w-[44px] shrink-0 items-center justify-center rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[36px] sm:min-w-[36px]"
      >
        <span aria-hidden="true" className={`relative inline-flex h-6 w-10 items-center rounded-full transition-colors duration-150 ${checked ? 'bg-cobalt-fill' : 'bg-border'}`}>
          <span className={`inline-block h-[18px] w-[18px] rounded-full bg-canvas dark:bg-ink shadow transition-transform duration-150 ${checked ? 'translate-x-[20px]' : 'translate-x-[3px]'}`} />
        </span>
      </button>
    </div>
  )
}

function PillGroup<T extends string>({
  label,
  description,
  value,
  options,
  onChange,
}: {
  label: string
  description?: string
  value: T
  options: ReadonlyArray<PillOption<T>>
  onChange: (value: T) => void
}): JSX.Element {
  return (
    <div className="px-4 py-3 sm:px-5">
      <p className="text-sm font-medium text-ink">{label}</p>
      {description ? <p className="mt-0.5 max-w-[60ch] text-[13px] leading-[1.45] text-muted">{description}</p> : null}
      <div role="group" aria-label={label} className="mt-2 flex flex-wrap gap-1.5">
        {options.map((option) => (
          <button
            key={option.value} type="button" aria-pressed={option.value === value} onClick={() => onChange(option.value)}
            className={`${pillClass} ${option.value === value ? 'border-cobalt/40 bg-cobalt-soft text-cobalt' : 'border-border bg-canvas text-muted hover:bg-surface-hover hover:text-ink'}`}
          >
            {option.label}
          </button>
        ))}
      </div>
    </div>
  )
}

export function SettingsModal({
  open,
  settings,
  onChange,
  onReset,
  onClose,
  isOffline = false,
  initialTab,
  initialEditFeedId = null,
  initialAddFeedOpen = false,
  feeds,
  categories,
  exportOPMLUrl,
  onDiscover,
  onCreateFeed,
  onUpdateFeed,
  onDeleteFeed,
  onImportOPML,
  onLoadSocialSources,
  onConnectFeedback,
  onConnectBluesky,
  onConnectJSONFeed,
  onUpdateSocialSource,
  onDisconnectSocialSource,
  onSyncSocialSource,
  onSetSocialAccountMuted,
  onLoadPrompts,
  onTagRuleSaved,
  onSavePrompt,
  onResetPrompt,
  onLoadTokens,
  onCreateToken,
  onDeleteToken,
  auth,
  onLoadPasskeys,
  onRegisterPasskey,
  onDeletePasskey,
  onChangePassword,
  onLogout,
  onLogoutAll,
  releaseNotes,
}: SettingsModalProps): JSX.Element | null {
  const { story_graph, tag_taxonomy: hasTagReviewTab } = useFeatures()
  const hasFeedsTab = Boolean(
    onDiscover && onCreateFeed && onUpdateFeed && onDeleteFeed && onImportOPML,
  )
  const hasSocialTab = Boolean(onLoadSocialSources)
  const hasPromptsTab = Boolean(onLoadPrompts)
  const hasCaptureTab = Boolean(onLoadTokens)
  const hasAccountTab = Boolean(onLoadPasskeys || onLogout)
  const hasReleasesTab = Boolean(releaseNotes && releaseNotes.length > 0)

  const visibleTabs = useMemo<SettingsTab[]>(() => {
    const tabs: SettingsTab[] = []
    if (hasFeedsTab) tabs.push('feeds')
    if (hasSocialTab) tabs.push('social')
    tabs.push('ux')
    if (hasPromptsTab) tabs.push('prompts')
    if (hasTagReviewTab) tabs.push('tag-review')
    if (hasCaptureTab) tabs.push('capture')
    if (hasAccountTab) tabs.push('account')
    if (hasReleasesTab) tabs.push('releases')
    return tabs
  }, [hasFeedsTab, hasSocialTab, hasPromptsTab, hasTagReviewTab, hasCaptureTab, hasAccountTab, hasReleasesTab])

  const dialogRef = useRef<HTMLDivElement>(null)
  const feedsPaneRef = useRef<FeedsSettingsPaneHandle>(null)
  const socialPaneRef = useRef<SocialSettingsPaneHandle>(null)
  const previousFocusRef = useRef<HTMLElement | null>(null)
  const handleEscapeRef = useRef<() => void>(() => onClose())

  const [activeTab, setActiveTab] = useState<SettingsTab>(() =>
    resolveInitialTab(visibleTabs, { initialTab, initialEditFeedId, initialAddFeedOpen }),
  )
  const promptsState = usePromptsSettings({
    open,
    active: activeTab === 'prompts',
    isOffline,
    onLoadPrompts,
    onSavePrompt,
    onResetPrompt,
  })
  const captureState = useCaptureSettings({
    open,
    active: activeTab === 'capture',
    isOffline,
    onLoadTokens,
    onCreateToken,
    onDeleteToken,
  })
  const accountState = useAccountSettings({
    open,
    active: activeTab === 'account',
    isOffline,
    auth,
    onLoadPasskeys,
    onRegisterPasskey,
    onDeletePasskey,
    onChangePassword,
    onClose,
  })
  const { hasUnsavedDrafts } = promptsState
  const [pendingDiscardAction, setPendingDiscardAction] = useState<PendingDiscardAction | null>(null)

  const feedIssueCount = useMemo(
    () =>
      (feeds ?? []).filter(
        (feed) => feed.kind !== 'social' && feed.kind !== 'manual' && feed.error_count > 0,
      ).length,
    [feeds],
  )

  useEffect(() => {
    handleEscapeRef.current = handleEscape
  })

  useEffect(() => {
    if (open) return
    setActiveTab('ux')
    setPendingDiscardAction(null)
  }, [open])

  useEffect(() => {
    if (!open) return
    setActiveTab(
      resolveInitialTab(visibleTabs, {
        initialTab,
        initialEditFeedId,
        initialAddFeedOpen,
      }),
    )
    promptsState.clearSaved()
    setPendingDiscardAction(null)
    // Route when opening or when explicit initial routing props change; keep user's selected tab across live feed refreshes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialTab, initialEditFeedId, initialAddFeedOpen])

  useEffect(() => {
    if (!open) return
    if (!visibleTabs.includes(activeTab)) {
      setActiveTab('ux')
    }
  }, [open, activeTab, visibleTabs])

  useEffect(() => {
    if (!hasUnsavedDrafts) setPendingDiscardAction(null)
  }, [hasUnsavedDrafts])

  useEffect(() => {
    if (!open) return
    previousFocusRef.current =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null
    if (!dialogRef.current?.contains(document.activeElement)) {
      dialogRef.current?.focus()
    }

    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        handleEscapeRef.current()
        return
      }
      if (event.key !== 'Tab') return
      const dialog = dialogRef.current
      if (!dialog) return
      const focusable = Array.from(
        dialog.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR),
      ).filter((el) => !isHiddenInClosedDetails(el))
      if (focusable.length === 0) {
        event.preventDefault()
        dialog.focus()
        return
      }
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (!dialog.contains(document.activeElement)) {
        event.preventDefault()
        const target = event.shiftKey ? last : first
        target.focus()
        return
      }
      if (event.shiftKey) {
        if (
          document.activeElement === first ||
          document.activeElement === dialog
        ) {
          event.preventDefault()
          last.focus()
        }
      } else if (document.activeElement === last) {
        event.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('keydown', handleKeyDown)
      const previousFocus = previousFocusRef.current
      if (previousFocus?.isConnected) previousFocus.focus()
    }
  }, [open])

  const showTabs = visibleTabs.length > 1

  function applySelectTab(tab: SettingsTab): void {
    setPendingDiscardAction(null)
    setActiveTab(tab)
    promptsState.clearSaved()
  }

  function requestTabChange(tab: SettingsTab, moveFocus = false): void {
    if (tab === activeTab) {
      if (moveFocus) focusTab(tab)
      return
    }
    if (activeTab === 'prompts' && hasUnsavedDrafts) {
      setPendingDiscardAction({ type: 'tab', tab })
      return
    }
    applySelectTab(tab)
    if (moveFocus) focusTab(tab)
  }

  function requestClose(): void {
    if (hasUnsavedDrafts) {
      setPendingDiscardAction({ type: 'close' })
      return
    }
    onClose()
  }

  function handleEscape(): void {
    if (activeTab === 'feeds' && feedsPaneRef.current?.handleEscape()) {
      return
    }
    if (activeTab === 'social' && socialPaneRef.current?.handleEscape()) {
      return
    }
    requestClose()
  }

  function confirmDiscard(): void {
    const action = pendingDiscardAction
    setPendingDiscardAction(null)
    if (!action || action.type === 'close') {
      onClose()
      return
    }
    promptsState.discardDrafts()
    applySelectTab(action.tab)
  }

  function focusTab(tab: SettingsTab): void {
    document.getElementById(TAB_IDS[tab])?.focus()
  }

  function handleTabArrow(event: ReactKeyboardEvent<HTMLButtonElement>): void {
    let step = 0
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') step = 1
    else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') step = -1
    else return

    event.preventDefault()
    const index = Math.max(visibleTabs.indexOf(activeTab), 0)
    const next = visibleTabs[(index + step + visibleTabs.length) % visibleTabs.length]
    requestTabChange(next, true)
  }

  if (!open) return null

  const dialogFrame = showTabs
    ? 'sm:h-[88dvh] sm:max-h-[820px] sm:max-w-5xl'
    : 'sm:h-auto sm:max-h-[86dvh] sm:max-w-lg'
  const showUxPanel = !showTabs || activeTab === 'ux'
  const showPaneFooter = activeTab !== 'feeds' && activeTab !== 'social'
  const isCustomPane = activeTab === 'feeds' || activeTab === 'social'

  return (
    <div
      data-testid="settings-backdrop"
      className="fixed inset-0 z-50 flex max-w-full items-center justify-center overflow-x-hidden bg-scrim safe-modal-backdrop backdrop-blur-[2px]"
      onClick={(event) => {
        if (event.target === event.currentTarget) requestClose()
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Settings"
        tabIndex={-1}
        className={`flex h-full w-full max-w-full min-w-0 flex-col overflow-hidden bg-canvas outline-none safe-modal-sheet shadow-2xl sm:rounded-xl sm:border sm:border-border ${dialogFrame}`}
      >
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-border px-4 py-3.5 sm:px-5">
          <h2 className="text-base font-semibold tracking-[-0.015em] text-ink">
            Settings
          </h2>
          <button
            type="button"
            aria-label="Close settings"
            onClick={requestClose}
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-lg leading-none text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:h-8 sm:w-8"
          >
            &times;
          </button>
        </div>

        <div className="flex min-h-0 flex-1 flex-col md:flex-row">
          {showTabs ? (
            <aside className="shrink-0 border-b border-border bg-surface/50 px-3 py-2 md:flex md:w-44 md:flex-col md:border-b-0 md:border-r md:px-2.5 md:py-3 lg:w-48">
              <div
                role="tablist"
                aria-label="Settings sections"
                className="no-scrollbar flex flex-row items-center gap-1 overflow-x-auto scroll-px-4 md:flex-col md:items-stretch md:gap-0.5 md:overflow-x-visible md:overflow-y-auto"
              >
                {visibleTabs.map((tab) => {
                  const active = activeTab === tab
                  return (
                    <button
                      key={tab}
                      type="button"
                      role="tab"
                      id={TAB_IDS[tab]}
                      aria-selected={active}
                      aria-controls={PANEL_IDS[tab]}
                      tabIndex={active ? 0 : -1}
                      onClick={() => requestTabChange(tab)}
                      onKeyDown={handleTabArrow}
                      className={tabButtonClass(active)}
                    >
                      <span>{TAB_LABELS[tab]}</span>
                      {tab === 'feeds' && feedIssueCount > 0 ? (
                        <span
                          aria-hidden="true"
                          data-testid="settings-feeds-issue-dot"
                          className="h-1.5 w-1.5 shrink-0 rounded-full bg-crimson"
                        />
                      ) : null}
                    </button>
                  )
                })}
              </div>
            </aside>
          ) : null}

          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            <div
              role={showTabs ? 'tabpanel' : undefined}
              id={showTabs ? PANEL_IDS[activeTab] : undefined}
              aria-labelledby={showTabs ? TAB_IDS[activeTab] : undefined}
              className={
                isCustomPane
                  ? 'flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden'
                  : 'min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto'
              }
            >
              {activeTab === 'feeds' && hasFeedsTab ? (
                <FeedsSettingsPane
                  ref={feedsPaneRef}
                  feeds={feeds ?? []}
                  categories={categories ?? []}
                  initialEditFeedId={initialEditFeedId}
                  initialAddFeedOpen={initialAddFeedOpen}
                  exportOPMLUrl={exportOPMLUrl}
                  isOffline={isOffline}
                  onDiscover={onDiscover!}
                  onCreateFeed={onCreateFeed!}
                  onUpdateFeed={onUpdateFeed!}
                  onDeleteFeed={onDeleteFeed!}
                  onImportOPML={onImportOPML!}
                />
              ) : activeTab === 'social' && hasSocialTab ? (
                <SocialSettingsPane
                  ref={socialPaneRef}
                  isOffline={isOffline}
                  onLoadSocialSources={onLoadSocialSources!}
                  onConnectFeedback={onConnectFeedback}
                  onConnectBluesky={onConnectBluesky}
                  onConnectJSONFeed={onConnectJSONFeed}
                  onUpdateSocialSource={onUpdateSocialSource}
                  onDisconnectSocialSource={onDisconnectSocialSource}
                  onSyncSocialSource={onSyncSocialSource}
                  onSetSocialAccountMuted={onSetSocialAccountMuted}
                />
              ) : showUxPanel ? (
                <>
                  <section aria-label="Appearance">
                    <h3 className={headingClass}>Appearance</h3>
                    <div className="divide-y divide-border-subtle">
                      <PillGroup label="Theme"
                        description="Match device follows your system light and dark appearance automatically."
                        value={settings.theme} options={THEME_OPTIONS}
                        onChange={(theme) => onChange({ theme })} />
                    </div>
                  </section>

                  <section aria-label="Reading" className="border-t border-border">
                    <h3 className={headingClass}>Reading</h3>
                    <div className="divide-y divide-border-subtle">
                      <SwitchRow id="settings-mark-read" label="Mark read on scroll"
                        description="Automatically mark posts read as you scroll past them."
                        checked={settings.autoMarkReadOnScroll}
                        onToggle={(autoMarkReadOnScroll) => onChange({ autoMarkReadOnScroll })} />
                      <PillGroup label="Card view"
                        description="Compact view shows a 5-line preview with a small thumbnail on the right. Auto uses compact on phones and full on tablet and desktop."
                        value={settings.cardView} options={CARD_VIEW_OPTIONS}
                        onChange={(cardView) => onChange({ cardView })} />
                      {!story_graph ? (
                        <PillGroup label="Collapse articles & social"
                          description="Keep cluster articles and social commentary closed until you expand them."
                          value={settings.collapseSources} options={COLLAPSE_SOURCES_OPTIONS}
                          onChange={(collapseSources) => onChange({ collapseSources })} />
                      ) : null}
                    </div>
                  </section>

                  <section aria-label="Swipe gestures" className="border-t border-border">
                    <h3 className={headingClass}>Swipe gestures</h3>
                    <div className="divide-y divide-border-subtle">
                      <PillGroup label="Swipe right" value={settings.swipeRightAction}
                        options={SWIPE_OPTIONS} onChange={(swipeRightAction) => onChange({ swipeRightAction })} />
                      <PillGroup label="Swipe left" value={settings.swipeLeftAction}
                        options={SWIPE_OPTIONS} onChange={(swipeLeftAction) => onChange({ swipeLeftAction })} />
                    </div>
                  </section>

                  <section aria-label="iPhone Duo & layout" className="border-t border-border">
                    <h3 className={headingClass}>iPhone Duo &amp; layout</h3>
                    <div className="divide-y divide-border-subtle">
                      <PillGroup label="Navigation buttons"
                        description="Moves mobile navigation buttons into the side gutter on the iPhone Duo cover screen."
                        value={settings.duoGutterMode} options={GUTTER_OPTIONS}
                        onChange={(duoGutterMode) => onChange({ duoGutterMode })} />
                      <PillGroup label="Reading text size" value={settings.textSize}
                        options={TEXT_SIZE_OPTIONS} onChange={(textSize) => onChange({ textSize })} />
                    </div>
                  </section>
                </>
              ) : activeTab === 'tag-review' ? (
                <TagReviewPane isOffline={isOffline} onRuleSaved={onTagRuleSaved} />
              ) : activeTab === 'prompts' ? (
                <PromptsSettingsPane state={promptsState} isOffline={isOffline} />
              ) : activeTab === 'capture' ? (
                <CaptureSettingsPane state={captureState} isOffline={isOffline} />
              ) : activeTab === 'releases' && releaseNotes ? (
                <ReleasesSettingsPane releaseNotes={releaseNotes} />
              ) : (
                <AccountSettingsPane
                  state={accountState}
                  auth={auth}
                  isOffline={isOffline}
                  showPasskeys={Boolean(onLoadPasskeys)}
                  showChangePassword={Boolean(onChangePassword)}
                  onLogout={onLogout}
                  onLogoutAll={onLogoutAll}
                />
              )}
            </div>

            {showPaneFooter ? (
              <div className={`flex shrink-0 flex-wrap items-center gap-2 border-t border-border bg-surface/40 px-4 py-3 sm:px-5 ${showUxPanel ? 'justify-between' : 'justify-end'}`}>
                {pendingDiscardAction ? (
                  <div role="status" className="flex w-full flex-wrap items-center justify-between gap-2 rounded-lg border border-border-subtle bg-surface/70 px-3 py-2 text-[13px] leading-[1.45] text-muted">
                    <p>You have unsaved prompt changes.</p>
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        onClick={() => setPendingDiscardAction(null)}
                        className={`${confirmButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`}
                      >
                        Keep editing
                      </button>
                      <button
                        type="button"
                        onClick={confirmDiscard}
                        className={`${confirmButtonClass} bg-cobalt-fill text-white hover:bg-cobalt-fill-hover`}
                      >
                        {pendingDiscardAction.type === 'tab' ? 'Discard & switch' : 'Discard & close'}
                      </button>
                    </div>
                  </div>
                ) : null}
                {showUxPanel ? (
                  <button
                    type="button"
                    onClick={onReset}
                    className={`${footerButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`}
                  >
                    Reset to defaults
                  </button>
                ) : null}
                <button
                  type="button"
                  onClick={requestClose}
                  className={`${footerButtonClass} bg-cobalt-fill px-4 text-white hover:bg-cobalt-fill-hover`}
                >
                  Done
                </button>
              </div>
            ) : null}
          </div>
        </div>
      </div>
    </div>
  )
}
