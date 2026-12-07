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
import { createContext, useContext } from 'react'

import {
  formatPricingAmount,
  USD_PRICING_CURRENCY,
  type PricingCurrency,
} from '@/features/model-pricing/currency'
import { formatConditionSummary } from '@/features/pricing/components/dynamic-pricing-breakdown'
import {
  BILLING_PRICING_VARS,
  parseTiersFromExpr,
  splitBillingExprAndRequestRules,
  type TierCondition,
} from '@/features/pricing/lib/billing-expr'
import { formatBillingCondition } from '@/features/pricing/lib/billing-expression/condition-display'
import { tryParseVisualConfig } from '@/features/pricing/lib/tier-expr'

import type { PricingSyncValues } from '../types'
import {
  OFFICIAL_CHANNEL_ID,
  OFFICIAL_CHANNEL_NAME,
  MODELS_DEV_PRESET_ID,
  MODELS_DEV_PRESET_NAME,
} from './constants'

export type PricingSourceSelection = { model: string; source: string }
export type PricingSourceSelections = Record<string, string>

export function getUpstreamDisplayName(
  sourceName: string,
  t: (key: string) => string
): string {
  if (
    sourceName === OFFICIAL_CHANNEL_NAME ||
    sourceName === `${OFFICIAL_CHANNEL_NAME}(${OFFICIAL_CHANNEL_ID})`
  ) {
    return t('Official pricing preset')
  }
  if (
    sourceName === MODELS_DEV_PRESET_NAME ||
    sourceName === `${MODELS_DEV_PRESET_NAME}(${MODELS_DEV_PRESET_ID})`
  ) {
    return t('models.dev pricing preset')
  }
  return sourceName
}

export function getSyncPriceKind(
  values?: PricingSyncValues
): 'expression' | 'request' | 'token' | 'unset' {
  if (
    values?.billing_mode === 'tiered_expr' &&
    typeof values.billing_expr === 'string' &&
    values.billing_expr.trim()
  ) {
    return 'expression'
  }
  if (typeof values?.model_price === 'number') return 'request'
  if (typeof values?.model_ratio === 'number') return 'token'
  return 'unset'
}

export function getSyncPriceDiscount(
  values?: PricingSyncValues
): number | undefined {
  const ratio = values?.model_ratio
  if (
    getSyncPriceKind(values) === 'expression' &&
    typeof ratio === 'number' &&
    ratio > 0 &&
    ratio <= 1
  ) {
    return ratio
  }
}

export function getSyncedPriceDiscount(
  current: PricingSyncValues,
  selected: PricingSyncValues
): number | undefined {
  if (getSyncPriceKind(selected) !== 'expression') return undefined
  return getSyncPriceDiscount(selected) ?? getSyncPriceDiscount(current)
}

export function isDiscountOnlyChange(
  current: PricingSyncValues,
  selected: PricingSyncValues
): boolean {
  if (getSyncPriceKind(current) !== 'expression') return false
  const selectedDiscount = getSyncPriceDiscount(selected)
  if (selectedDiscount === undefined) return false
  const currentDiscount = getSyncPriceDiscount(current) ?? 1
  if (Math.abs(currentDiscount - selectedDiscount) < 1e-9) return false
  const currentWithoutDiscount = { ...current }
  const selectedWithoutDiscount = { ...selected }
  delete currentWithoutDiscount.model_ratio
  delete selectedWithoutDiscount.model_ratio
  return sameSyncPrice(currentWithoutDiscount, selectedWithoutDiscount)
}

export function sameSyncPrice(
  left: PricingSyncValues,
  right: PricingSyncValues
): boolean {
  const fields = new Set([...Object.keys(left), ...Object.keys(right)])
  for (const field of fields) {
    const a = left[field as keyof PricingSyncValues]
    const b = right[field as keyof PricingSyncValues]
    if (typeof a === 'number' && typeof b === 'number') {
      if (Math.abs(a - b) >= 1e-9) return false
    } else if (a !== b) return false
  }
  return true
}

// Upstream prices are USD before group or recharge adjustments, so they are
// converted to the site pricing currency with its exchange rate. Convert the
// raw number in one step: formatting the USD amount first rounds it to 12
// decimals and multiplying afterwards leaves tails such as 96.0000000000011.
function formatSyncPrice(value: unknown, currency: PricingCurrency): string {
  if (value === '' || value === null || value === undefined) return '—'
  const amount = Number(value)
  if (!Number.isFinite(amount)) return '—'
  return formatPricingAmount(amount, currency)
}

// Audio output uses the audio input price as its base, matching realtime quota
// calculation.
export function getSyncPriceLines(
  values: PricingSyncValues,
  t: (key: string) => string,
  currency: PricingCurrency = USD_PRICING_CURRENCY
): Array<{ label: string; value: string }> {
  if (getSyncPriceKind(values) === 'request') {
    return [
      {
        label: t('Per-request'),
        value: formatSyncPrice(values.model_price, currency),
      },
    ]
  }
  if (getSyncPriceKind(values) !== 'token') return []
  const input = Number(values.model_ratio) * 2
  const lines = [{ label: t('Input'), value: formatSyncPrice(input, currency) }]
  const multipliers = [
    ['completion_ratio', t('Output')],
    ['cache_ratio', t('Cache Read')],
    ['create_cache_ratio', t('Cache write')],
    ['image_ratio', t('Image input')],
    ['audio_ratio', t('Audio input')],
    ['audio_completion_ratio', t('Audio output')],
  ] as const
  for (const [field, label] of multipliers) {
    const ratio = values[field]
    if (typeof ratio !== 'number') continue
    let price = input * ratio
    if (field === 'audio_completion_ratio') {
      if (typeof values.audio_ratio !== 'number') {
        lines.push({ label, value: '—' })
        continue
      }
      price *= values.audio_ratio
    }
    lines.push({ label, value: formatSyncPrice(price, currency) })
  }
  return lines
}

function syncTierPriceLines(
  tier: Record<string, unknown>,
  fields: ReadonlyArray<{ tierField: string | null; shortLabel: string }>,
  t: (key: string) => string,
  currency: PricingCurrency
): Array<{ label: string; value: string }> {
  const lines = fields.flatMap((field) => {
    if (field.tierField == null) return []
    const value = Number(tier[field.tierField])
    if (!Number.isFinite(value)) return []
    return [
      { label: t(field.shortLabel), value: formatSyncPrice(value, currency) },
    ]
  })
  if (lines.length === 0 && typeof tier.fixedPrice === 'number') {
    return [
      {
        label: t('Per-request'),
        value: formatSyncPrice(tier.fixedPrice, currency),
      },
    ]
  }
  return lines
}

export function getSyncExpressionPricing(
  expression: string,
  t: (key: string) => string,
  currency: PricingCurrency = USD_PRICING_CURRENCY,
  locale = 'en'
) {
  const { billingExpr, requestRuleExpr } =
    splitBillingExprAndRequestRules(expression)
  const config = tryParseVisualConfig(billingExpr)
  const priceFields = BILLING_PRICING_VARS.filter((field) => field.tierField)
  if (config) {
    // Do not turn malformed or overflowing upstream numbers into free prices.
    const body = billingExpr.replaceAll(/"(?:\\.|[^"\\])*"/g, '')
    for (const match of body.matchAll(/\*\s*([+\-\d.eE]+)/g)) {
      if (!Number.isFinite(Number(match[1])) || Number(match[1]) < 0) {
        return null
      }
    }
    const fields = priceFields.filter((field) =>
      new RegExp(`\\b${field.key}\\s*\\*`).test(body)
    )
    return {
      requestRuleExpr,
      tiers: config.tiers.map((tier) => ({
        label: tier.label,
        condition: formatConditionSummary(
          tier.conditions as TierCondition[],
          t
        ),
        lines: syncTierPriceLines(
          tier as unknown as Record<string, unknown>,
          fields,
          t,
          currency
        ),
      })),
    }
  }
  const tiers = parseTiersFromExpr(billingExpr)
  if (tiers.length === 0) return null
  // ParsedTier carries camelCase price fields (inputPrice, cacheReadPrice...),
  // not the visual-config unit_cost names.
  const parsedFields = priceFields.map((field) => ({
    tierField: field.field,
    shortLabel: field.shortLabel,
  }))
  return {
    requestRuleExpr,
    tiers: tiers.map((tier) => ({
      label: tier.label,
      condition: tier.conditionText
        ? (formatBillingCondition(tier.conditionText, t, locale) ??
          t(tier.conditionText))
        : formatConditionSummary(tier.conditions, t),
      lines: syncTierPriceLines(tier, parsedFields, t, currency),
    })),
  }
}

export function describeSyncPrice(
  values: PricingSyncValues,
  t: (key: string) => string,
  currency: PricingCurrency = USD_PRICING_CURRENCY,
  locale = 'en'
): string {
  const kind = getSyncPriceKind(values)
  if (kind === 'expression') {
    const parsed = getSyncExpressionPricing(
      String(values.billing_expr),
      t,
      currency,
      locale
    )
    if (parsed) {
      return [
        t('Expression pricing'),
        `${currency.label} / ${t('1M token')}`,
        ...parsed.tiers.flatMap((tier) => [
          ...(parsed.tiers.length > 1
            ? [tier.condition || tier.label || t('Default')]
            : []),
          ...tier.lines.map((line) => `${line.label}: ${line.value}`),
        ]),
        ...(parsed.requestRuleExpr
          ? [`${t('Includes request rules')}: ${parsed.requestRuleExpr}`]
          : []),
      ].join('\n')
    }
    return `${t('Expression pricing')}\n${values.billing_expr}`
  }
  if (kind === 'unset') return t('Unset price')
  const unit =
    kind === 'request'
      ? `${currency.label} / ${t('request')}`
      : `${currency.label} / ${t('1M token')}`
  return [
    unit,
    ...getSyncPriceLines(values, t, currency).map(
      (line) => `${line.label}: ${line.value}`
    ),
  ].join('\n')
}

export type SyncPriceSelectionContext = {
  bulkStates: Record<
    string,
    { selections: PricingSourceSelection[]; selectedModels: string[] }
  >
  selectedSources: PricingSourceSelections
  isDisabled: boolean
  onSelectPrices: (selections: PricingSourceSelection[]) => void
  onUnselectPrices: (models: string[]) => void
}
export const SyncPriceContext = createContext<SyncPriceSelectionContext | null>(
  null
)
export function useSyncPriceSelection() {
  const context = useContext(SyncPriceContext)
  if (!context) throw new Error('Sync price selection provider is required')
  return context
}
