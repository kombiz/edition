import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Article } from '../api/types'
import { disabledFeatures, FeaturesContext } from '../state/features'
import { ExpandedArticle } from './ExpandedArticle'

const base: Article = {
  id: 1,
  feed_id: 1,
  feed_title: 'Feed',
  guid: 'g',
  url: 'https://example.com/story',
  title: 'Story',
  published_at: '2026-12-20T10:00:00Z',
  fetched_at: '2026-12-20T10:00:00Z',
  is_read: false,
  is_saved: true,
  is_dimmed: false,
  affinity_score: 0,
  feedback_value: 0,
  topics: [],
}

function show(article: Partial<Article>, enabled = true): void {
  render(
    <FeaturesContext.Provider value={{ ...disabledFeatures, story_copies: enabled }}>
      <ExpandedArticle
        article={{ ...base, ...article }}
        onToggleRead={vi.fn()}
        onToggleSave={vi.fn()}
        onFeedback={vi.fn()}
      />
    </FeaturesContext.Provider>,
  )
}

describe('ExpandedArticle saved text', () => {
  it.each([
    ['Article text kept', { extraction_status: 'ok', extracted_html: '<p>Page</p>', content_html: '<p>Feed</p>' }],
    ['Feed text kept', { extraction_status: 'none', content_html: '<p>Feed</p>' }],
    ['Feed text kept', { extraction_status: 'failed', content_html: '<p>Feed</p>' }],
    ['Link only', { extraction_status: 'failed' }],
  ])('says "%s" for %o', (label, article) => {
    show(article)
    expect(screen.getByTestId('saved-text-kept')).toHaveTextContent(label)
  })

  it('still shows the page text after a later fetch fails', () => {
    show({ extraction_status: 'failed', extracted_html: '<p>Earlier page</p>' })
    expect(screen.getByText('Earlier page')).toBeInTheDocument()
    expect(screen.getByTestId('saved-text-kept')).toHaveTextContent('Article text kept')
    expect(screen.getByTestId('extraction-status-banner')).toHaveTextContent('so it kept the earlier text.')
  })

  it('says nothing for unsaved articles or when the feature is off', () => {
    show({ is_saved: false, content_html: '<p>Feed</p>' })
    show({ content_html: '<p>Feed</p>' }, false)
    expect(screen.queryByTestId('saved-text-kept')).not.toBeInTheDocument()
  })
})
