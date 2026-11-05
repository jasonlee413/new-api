/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { TFunction } from 'i18next'
import { Copy, X } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'

import type { ModelParseIssue } from '../types'

// 后端记录的价格行缺口形如 "unsupported_condition: 输出 - xxx 且 1080p"：
// 冒号前是固定的缺口代码，冒号后是文件中那一行的原始说明，说明不做翻译。
export function parseIssueReasonLabel(t: TFunction, reason: string): string {
  const separator = reason.indexOf(': ')
  const code = separator === -1 ? reason : reason.slice(0, separator)
  const detail = separator === -1 ? '' : reason.slice(separator + 2)
  switch (code) {
    case 'unsupported_condition':
      return t('Unsupported combined condition: {{detail}}', { detail })
    case 'unknown_desc_type':
      return t('Unrecognized price type: {{detail}}', { detail })
    case 'invalid_time_period':
      return t('Invalid time condition: {{detail}}', { detail })
    case 'time_label_mismatch':
      return t('Inconsistent time range for the same label: {{detail}}', {
        detail,
      })
    case 'expr_compile_failed':
      return t('Pricing expression failed to compile: {{detail}}', { detail })
    case 'no_pricing_produced':
      return t('No pricing rule produced from this file')
    default:
      return reason
  }
}

type CsvParseNoticeProps = {
  title: string
  description: string
  copyText: string
  onDismiss: () => void
  children: ReactNode
}

function CsvParseNotice(props: CsvParseNoticeProps) {
  const { t } = useTranslation()
  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(props.copyText)
      toast.success(t('Copied to clipboard'))
    } catch {
      toast.error(t('Failed to copy'))
    }
  }
  return (
    <section className='bg-muted/40 rounded-md border px-3 py-2 text-xs'>
      <div className='flex items-start gap-1'>
        <p className='flex-1 font-medium'>{props.title}</p>
        <Button
          variant='ghost'
          size='icon-xs'
          aria-label={t('Copy')}
          onClick={handleCopy}
        >
          <Copy aria-hidden />
        </Button>
        <Button
          variant='ghost'
          size='icon-xs'
          aria-label={t('Close')}
          onClick={props.onDismiss}
        >
          <X aria-hidden />
        </Button>
      </div>
      <p className='text-muted-foreground mt-1'>{props.description}</p>
      <div className='text-muted-foreground mt-1 max-h-32 overflow-y-auto'>
        {props.children}
      </div>
    </section>
  )
}

type CsvParseNoticesProps = {
  skippedModels: string[]
  parseIssues: ModelParseIssue[]
  onDismissSkipped: () => void
  onDismissIssues: () => void
}

export function CsvParseNotices(props: CsvParseNoticesProps) {
  const { t } = useTranslation()
  if (!props.skippedModels.length && !props.parseIssues.length) return null
  return (
    <div className='space-y-2'>
      {props.skippedModels.length > 0 && (
        <CsvParseNotice
          title={t(
            'Skipped {{count}} models that are not available in any enabled channel',
            { count: props.skippedModels.length }
          )}
          description={t(
            'Only models that appear in an enabled channel or already have local pricing are matched'
          )}
          copyText={props.skippedModels.join('\n')}
          onDismiss={props.onDismissSkipped}
        >
          <p className='leading-relaxed'>{props.skippedModels.join(', ')}</p>
        </CsvParseNotice>
      )}
      {props.parseIssues.length > 0 && (
        <CsvParseNotice
          title={t('{{count}} models have price rows that need attention', {
            count: props.parseIssues.length,
          })}
          description={t(
            'Rows with combined conditions, unrecognized types or unrecognized units are skipped, so the affected models may keep incomplete pricing'
          )}
          copyText={props.parseIssues
            .map(
              (issue) =>
                `${issue.model}: ${issue.reasons
                  .map((reason) => parseIssueReasonLabel(t, reason))
                  .join('; ')}`
            )
            .join('\n')}
          onDismiss={props.onDismissIssues}
        >
          <div className='space-y-1'>
            {props.parseIssues.map((issue) => (
              <p key={issue.model} className='leading-relaxed'>
                <span className='text-foreground font-medium'>
                  {issue.model}
                </span>{' '}
                {issue.reasons
                  .map((reason) => parseIssueReasonLabel(t, reason))
                  .join('; ')}
              </p>
            ))}
          </div>
        </CsvParseNotice>
      )}
    </div>
  )
}
