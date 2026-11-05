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
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { CsvParseNotices } from '../csv-parse-notices'

afterEach(cleanup)

const skippedModels = ['a-model', 'b-model']
const parseIssues = [
  {
    model: 'doubao-seedance',
    reasons: [
      'unsupported_condition: 输出 - video_input_no_video 且 1080p',
      'no_pricing_produced',
    ],
  },
]

function renderNotices(overrides: Partial<Parameters<typeof CsvParseNotices>[0]>) {
  return render(
    <CsvParseNotices
      skippedModels={skippedModels}
      parseIssues={parseIssues}
      onDismissSkipped={() => {}}
      onDismissIssues={() => {}}
      {...overrides}
    />
  )
}

describe('CsvParseNotices', () => {
  it('列出被跳过的模型与价格行缺口，并把原因代码翻译成可读文案', () => {
    renderNotices({})

    expect(screen.getByText('a-model, b-model')).toBeTruthy()
    expect(screen.getByText('doubao-seedance')).toBeTruthy()
    expect(
      screen.getByText(
        /Unsupported combined condition: 输出 - video_input_no_video 且 1080p/
      )
    ).toBeTruthy()
    expect(
      screen.getByText(/No pricing rule produced from this file/)
    ).toBeTruthy()
  })

  it('两个提示各自关闭', async () => {
    const onDismissSkipped = vi.fn()
    const onDismissIssues = vi.fn()
    renderNotices({ onDismissSkipped, onDismissIssues })

    const closeButtons = screen.getAllByRole('button', { name: 'Close' })
    await userEvent.click(closeButtons[0])
    await userEvent.click(closeButtons[1])

    expect(onDismissSkipped).toHaveBeenCalledTimes(1)
    expect(onDismissIssues).toHaveBeenCalledTimes(1)
  })

  it('没有缺口时不渲染任何面板', () => {
    const { container } = renderNotices({ skippedModels: [], parseIssues: [] })

    expect(container.innerHTML).toBe('')
  })
})
