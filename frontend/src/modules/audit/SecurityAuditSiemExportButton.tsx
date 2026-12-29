import { useState } from 'react'
import { Button } from '@gewuyou/gkit-ui'
import { Download } from 'lucide-react'
import type { SecurityAuditCategory, SecurityAuditResult } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { p2Api } from '@/api/p2'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function SecurityAuditSiemExportButton({
  locale,
  category,
  action,
  result,
  q,
  since,
  until,
}: {
  locale: Locale
  category?: SecurityAuditCategory
  action?: string
  result?: SecurityAuditResult
  q?: string
  since?: string
  until?: string
}) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const [busyFormat, setBusyFormat] = useState<'jsonl' | 'csv' | null>(null)

  async function handleExport(format: 'jsonl' | 'csv') {
    setBusyFormat(format)
    try {
      const { blob, filename } = await p2Api.exportSecurityAuditLogs({
        format,
        category,
        action,
        result,
        q,
        since,
        until,
      })
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = filename
      document.body.appendChild(link)
      link.click()
      link.remove()
      URL.revokeObjectURL(url)
      showToast('success', t.p2.siem.exportedToast.replace('{filename}', filename))
    } catch (err) {
      showToast('error', resolveApiErrorMessage(err as Error, t.apiErrors))
    } finally {
      setBusyFormat(null)
    }
  }

  return (
    <div className="flex items-center gap-1.5">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={busyFormat !== null}
        data-testid="siem-export-jsonl-btn"
        onClick={() => void handleExport('jsonl')}
      >
        <Download className="h-3.5 w-3.5" />
        <span>{busyFormat === 'jsonl' ? t.p2.siem.exporting : t.p2.siem.exportJsonl}</span>
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={busyFormat !== null}
        data-testid="siem-export-csv-btn"
        onClick={() => void handleExport('csv')}
      >
        <Download className="h-3.5 w-3.5" />
        <span>{busyFormat === 'csv' ? t.p2.siem.exporting : t.p2.siem.exportCsv}</span>
      </Button>
    </div>
  )
}
