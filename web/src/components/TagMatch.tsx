import type { JSX } from 'react'
import type { StreamItem } from '../api/types'

const sources = { mine: 'your tag', ai: 'AI tag', topic: 'topic' }

/** Why a story is in a list filtered by tag. */
export function TagMatch({ match, className = '' }: { match: NonNullable<StreamItem['tag_match']>; className?: string }): JSX.Element {
  const text = `Matches ${sources[match.kind]} ${match.name}`
  return <span data-testid="tag-match" title={text} className={`text-[12px] text-muted ${className}`}>{text}</span>
}
