import type { JSX } from 'react'
import type { StreamItem } from '../api/types'
import { safeExternalUrl } from '../lib/url'

/** The comment that put a story in the search results. */
export function CommentMatch({ match, className = '' }: { match: NonNullable<StreamItem['match']>; className?: string }): JSX.Element {
  const label = `Comment by @${match.author.replace(/^@/, '')}`
  const href = safeExternalUrl(match.url)
  return (
    <p data-testid="comment-match" className={`break-words text-[13px] leading-[1.45] text-prose ${className}`}>
      {href ? (
        // List covers each row with its headline button, so the link sits above it.
        <a href={href} target="_blank" rel="noreferrer" className="relative z-10 text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt">{label}</a>
      ) : label}
      : {match.snippet}
    </p>
  )
}
