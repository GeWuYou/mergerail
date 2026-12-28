import { useMemo } from 'react'
import { ExternalLink } from 'lucide-react'

interface UpdateReleaseNotesProps {
  releaseNotes?: string
  releaseUrl?: string
  title: string
  viewOnGitHubLabel: string
}

export function UpdateReleaseNotes({ releaseNotes, releaseUrl, title, viewOnGitHubLabel }: UpdateReleaseNotesProps) {
  const noteLines = useMemo(() => {
    return (releaseNotes ?? '')
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean)
      .slice(0, 30)
  }, [releaseNotes])

  if (noteLines.length === 0) return null

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <span className="text-xs font-semibold text-[var(--app-fg-muted)]">{title}</span>
        {releaseUrl && (
          <a
            href={releaseUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-xs text-[var(--app-primary-text)] hover:underline"
          >
            {viewOnGitHubLabel}
            <ExternalLink className="h-3 w-3" />
          </a>
        )}
      </div>
      <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/55 p-3.5 space-y-1.5 text-xs text-[var(--app-fg)] leading-relaxed">
        {noteLines.map((line, i) => {
          const isHeading = line.startsWith('#')
          const clean = line.replace(/^#+\s*/, '').replace(/\*\*(.*?)\*\*/g, '$1')
          const mdLink = clean.match(/^(.*?)\[([^\]]+)\]\((https:\/\/[^\s)]+)\)(.*)$/)
          if (mdLink) {
            return (
              <div key={i} className="text-[var(--app-fg-muted)] break-words">
                {mdLink[1]}
                <a
                  href={mdLink[3]}
                  target="_blank"
                  rel="noreferrer"
                  className="text-[var(--app-primary-text)] hover:underline"
                >
                  {mdLink[2]}
                </a>
                {mdLink[4]}
              </div>
            )
          }
          const bareUrl = clean.match(/^(.*?)(https:\/\/\S+)(.*)$/)
          if (bareUrl) {
            return (
              <div key={i} className="text-[var(--app-fg-muted)] break-words">
                {bareUrl[1]}
                <a
                  href={bareUrl[2]}
                  target="_blank"
                  rel="noreferrer"
                  className="text-[var(--app-primary-text)] hover:underline"
                >
                  {bareUrl[2]}
                </a>
                {bareUrl[3]}
              </div>
            )
          }
          return (
            <div
              key={i}
              className={
                isHeading ? 'font-semibold text-[var(--app-fg)] pt-1' : 'text-[var(--app-fg-muted)] break-words'
              }
            >
              {clean}
            </div>
          )
        })}
      </div>
    </div>
  )
}
