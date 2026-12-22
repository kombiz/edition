import { useEffect, useState } from 'react'
import { apiClient } from '../api/client'

interface SubjectFollowButtonProps {
  kind: 'topic' | 'tag'
  subject: number | string
  label: string
  disabled: boolean
}

export function SubjectFollowButton({ kind, subject, label, disabled }: SubjectFollowButtonProps) {
  const [following, setFollowing] = useState<boolean | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState(false)

  useEffect(() => {
    if (disabled) return
    const controller = new AbortController()
    apiClient.getSubjectFollows(controller.signal).then((follows) => {
      if (!controller.signal.aborted) {
        setFollowing(kind === 'topic'
          ? follows.topics.includes(Number(subject))
          : follows.tags.includes(String(subject)))
        setError(false)
      }
    }).catch(() => {
      if (!controller.signal.aborted) setError(true)
    })
    return () => controller.abort()
  }, [kind, subject, disabled])

  async function toggleFollow() {
    if (following === null || saving || disabled) return
    setSaving(true)
    setError(false)
    try {
      await apiClient.setSubjectFollow(kind, subject, !following)
      setFollowing(!following)
    } catch {
      setError(true)
    } finally {
      setSaving(false)
    }
  }

  if (following === null && !error) return null

  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <button
        type="button"
        aria-label={`${following ? 'Unfollow' : 'Follow'} ${kind}: ${label}`}
        aria-pressed={Boolean(following)}
        disabled={disabled || saving || following === null}
        onClick={() => void toggleFollow()}
        className="min-h-11 rounded-lg border border-border bg-canvas px-3 text-sm text-cobalt hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt disabled:opacity-50 sm:min-h-8"
      >
        {following ? 'Following' : `Follow ${kind}`}
      </button>
      {error ? <span role="status" className="text-xs text-crimson">Couldn’t {following === null ? 'load' : 'save'} this follow.</span> : null}
    </span>
  )
}
