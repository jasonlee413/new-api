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
import { describe, expect, test } from 'vitest'

import { formatPricingAmount } from '@/features/model-pricing/currency'

import { formatPricingNumber } from '../pricing-format'
import { getSyncPriceLines } from '../upstream-ratio-sync-helpers'

const CNY = { label: 'CNY', symbol: '¥', exchangeRate: 7.3 }

describe('pricing display', () => {
  test('吸附汇率往返留下的浮点尾巴', () => {
    expect(formatPricingNumber(96.0000000000011)).toBe('96')
    expect(formatPricingNumber(2.4000000000024)).toBe('2.4')
    expect(formatPricingNumber(0.0059999999984)).toBe('0.006')
    expect(formatPricingNumber(0.0599999999986)).toBe('0.06')
  })

  test('保留有效小数位', () => {
    expect(formatPricingNumber(13.15)).toBe('13.15')
    expect(formatPricingNumber(0.123456789)).toBe('0.123456789')
    expect(formatPricingNumber(1.0000001)).toBe('1.0000001')
  })

  test('美元单价乘回汇率仍是文件里的元价', () => {
    expect(formatPricingAmount(96 / 7.3, CNY)).toBe('¥96')
    expect(formatPricingAmount(2.4 / 7.3, CNY)).toBe('¥2.4')
    expect(formatPricingAmount(0.006 / 7.3, CNY)).toBe('¥0.006')
    expect(formatPricingAmount(2 / 7.3, CNY)).toBe('¥2')
  })

  test('请求计费行直接换算元价，不再先格式化美元金额', () => {
    const lines = getSyncPriceLines({ model_price: 96 / 7.3 }, (key) => key, CNY)
    expect(lines).toEqual([{ label: 'Per-request', value: '¥96' }])
  })
})
