import type { JSX } from 'react'
import type { ReleaseNoteEntry } from '../lib/changelog'
import { APP_VERSION_TAG } from '../lib/version'

export function ReleasesSettingsPane({
  releaseNotes,
}: {
  releaseNotes: ReadonlyArray<ReleaseNoteEntry>
}): JSX.Element {
  return (
    <div className="mx-auto w-full max-w-2xl space-y-3.5 px-4 py-4 sm:px-5">
      <div>
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="font-serif text-lg font-semibold tracking-[-0.015em] text-ink">Release notes</h3>
          <span
            data-testid="app-version-badge"
            className="inline-flex items-center rounded-full border border-border-subtle bg-surface px-2.5 py-0.5 font-mono text-[11.5px] font-medium tabular-nums text-muted"
          >
            {APP_VERSION_TAG}
          </span>
        </div>
        <p className="mt-1 text-[13px] leading-[1.45] text-muted">What's new in Edition. Bundled locally so release notes work offline too.</p>
      </div>
      <div className="space-y-3">
        {releaseNotes.map((entry, entryIndex) => (
          <article key={`${entry.date}-${entryIndex}`} className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center rounded-full bg-cobalt-soft px-2 py-0.5 font-mono text-[11px] font-medium tabular-nums text-cobalt">{entry.date}</span>
              <h4 className="font-serif text-[17px] font-semibold leading-snug text-ink">{entry.title}</h4>
            </div>
            {entry.sections.map((section, sectionIndex) => (
              <section key={`${section.heading}-${sectionIndex}`} className="mt-3">
                <h5 className="text-[11px] font-semibold uppercase tracking-[0.08em] text-muted">{section.heading}</h5>
                <ul className="mt-1.5 list-disc space-y-1 pl-5 text-[13px] leading-[1.55] text-prose">
                  {section.items.map((segments, itemIndex) => (
                    <li key={itemIndex}>
                      {segments.map((segment, segmentIndex) =>
                        segment.kind === 'strong' ? (
                          <strong key={segmentIndex} className="font-semibold text-ink">{segment.text}</strong>
                        ) : segment.kind === 'code' ? (
                          <code key={segmentIndex} className="rounded border border-border bg-canvas px-1.5 py-0.5 font-mono text-[12px] text-ink">{segment.text}</code>
                        ) : (
                          <span key={segmentIndex}>{segment.text}</span>
                        ),
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </article>
        ))}
      </div>
    </div>
  )
}
