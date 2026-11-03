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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import dayjs from '@/lib/dayjs'

import { resetTokenQuota } from '../api'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const tokenQuotaResetSchema = z.object({
  token_setting: z.object({
    quota_reset_enabled: z.boolean(),
    quota_reset_period: z.string(),
  }),
})

type TokenQuotaResetFormValues = z.output<typeof tokenQuotaResetSchema>
type TokenQuotaResetFormInput = z.input<typeof tokenQuotaResetSchema>

type TokenQuotaResetSectionProps = {
  defaultValues: {
    'token_setting.quota_reset_enabled': boolean
    'token_setting.quota_reset_period': string
    'token_setting.quota_reset_last_time': number
  }
}

const PERIOD_OPTIONS = [
  { value: 'never', labelKey: 'Never' },
  { value: 'daily', labelKey: 'Daily' },
  { value: 'weekly', labelKey: 'Weekly' },
  { value: 'monthly', labelKey: 'Monthly' },
  { value: 'quarterly', labelKey: 'Quarterly' },
  { value: 'yearly', labelKey: 'Yearly' },
] as const

const buildFormDefaults = (
  defaults: TokenQuotaResetSectionProps['defaultValues']
): TokenQuotaResetFormInput => ({
  token_setting: {
    quota_reset_enabled: defaults['token_setting.quota_reset_enabled'],
    quota_reset_period: defaults['token_setting.quota_reset_period'],
  },
})

export function TokenQuotaResetSection({
  defaultValues,
}: TokenQuotaResetSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const queryClient = useQueryClient()

  const form = useForm<TokenQuotaResetFormInput, unknown, TokenQuotaResetFormValues>({
    resolver: zodResolver(tokenQuotaResetSchema),
    mode: 'onChange',
    defaultValues: buildFormDefaults(defaultValues),
  })

  useEffect(() => {
    form.reset(buildFormDefaults(defaultValues))
  }, [defaultValues, form])

  const resetMutation = useMutation({
    mutationFn: resetTokenQuota,
    onSuccess: (data) => {
      if (data.success) {
        queryClient.invalidateQueries({ queryKey: ['system-options'] })
        toast.success(t('Token quota reset completed'))
      } else {
        toast.error(data.message || t('Failed to reset token quota'))
      }
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to reset token quota'))
    },
  })

  const onSubmit = async (values: TokenQuotaResetFormValues) => {
    const updates: Array<{ key: string; value: string | boolean }> = []
    if (
      values.token_setting.quota_reset_enabled !==
      defaultValues['token_setting.quota_reset_enabled']
    ) {
      updates.push({
        key: 'token_setting.quota_reset_enabled',
        value: values.token_setting.quota_reset_enabled,
      })
    }
    if (
      values.token_setting.quota_reset_period !==
      defaultValues['token_setting.quota_reset_period']
    ) {
      updates.push({
        key: 'token_setting.quota_reset_period',
        value: values.token_setting.quota_reset_period,
      })
    }
    if (updates.length === 0) {
      toast.info(t('No changes to save'))
      return
    }
    for (const update of updates) {
      await updateOption.mutateAsync({ key: update.key, value: update.value })
    }
  }

  const lastResetTime = defaultValues['token_setting.quota_reset_last_time']
  const lastResetLabel =
    lastResetTime > 0
      ? dayjs(lastResetTime * 1000).format('YYYY-MM-DD HH:mm:ss')
      : t('Never reset')

  return (
    <SettingsSection title={t('API Key Quota Reset')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save quota reset settings'
          />
          <FormField
            control={form.control}
            name='token_setting.quota_reset_enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable quota reset')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Automatically restore every limited API key to its quota limit on a fixed schedule.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />

          <FormField
            control={form.control}
            name='token_setting.quota_reset_period'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Reset period')}</FormLabel>
                <Select
                  items={PERIOD_OPTIONS.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey),
                  }))}
                  onValueChange={field.onChange}
                  value={field.value}
                >
                  <FormControl>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {PERIOD_OPTIONS.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {t(option.labelKey)}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <FormDescription>
                  {t(
                    'Resets at the start of each period: daily at 00:00, weekly on Monday, monthly on the 1st, quarterly on the first day of each quarter, yearly on January 1st. Unused quota is discarded and used quota is kept.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />

          <FormItem>
            <FormLabel>{t('Last reset time')}</FormLabel>
            <div className='text-sm text-muted-foreground'>{lastResetLabel}</div>
            <FormDescription>
              {t(
                'The quota limit of each key equals the quota set when creating or editing it.'
              )}
            </FormDescription>
          </FormItem>

          <FormItem>
            <div className='flex items-center gap-2'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={resetMutation.isPending}
                onClick={() => resetMutation.mutate()}
              >
                <RefreshCw data-icon='inline-start' />
                <span>{t('Reset now')}</span>
              </Button>
            </div>
            <FormDescription>
              {t(
                'Immediately restore every limited API key to its quota limit, without waiting for the next period.'
              )}
            </FormDescription>
          </FormItem>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
