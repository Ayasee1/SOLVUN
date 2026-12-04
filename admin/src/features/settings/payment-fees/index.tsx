import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

type FeeRule = { percent_bps: number; flat: number }
type Rules = { methods: Record<string, FeeRule> }

const methods = [
  { key: 'qris', label: 'QRIS' },
  { key: 'bank_transfer', label: 'Bank transfer / VA' },
  { key: 'echannel', label: 'Mandiri biller' },
  { key: 'cstore', label: 'Convenience store' },
  { key: 'credit_card', label: 'Credit card' },
  { key: 'gopay', label: 'GoPay' },
  { key: 'shopeepay', label: 'ShopeePay' },
  { key: 'default', label: 'Default (unlisted methods)' },
]

type FormRow = { percent: string; flat: string }

function toRows(rules: Rules): Record<string, FormRow> {
  const rows: Record<string, FormRow> = {}
  for (const method of methods) {
    const rule = rules.methods?.[method.key]
    rows[method.key] = {
      percent: rule ? (rule.percent_bps / 100).toString() : '0',
      flat: rule ? rule.flat.toString() : '0',
    }
  }
  return rows
}

export function PaymentFeeSettings() {
  const [rows, setRows] = useState<Record<string, FormRow>>(() =>
    toRows({ methods: {} })
  )
  const [extra, setExtra] = useState<Record<string, FeeRule>>({})
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  const known = useMemo(() => new Set(methods.map((method) => method.key)), [])

  useEffect(() => {
    let cancelled = false
    api
      .get<Rules>('/admin/payment-fees')
      .then((value) => {
        if (cancelled) return
        setRows(toRows(value))
        const rest: Record<string, FeeRule> = {}
        for (const [key, rule] of Object.entries(value.methods ?? {})) {
          if (!known.has(key)) rest[key] = rule
        }
        setExtra(rest)
      })
      .catch((error) => {
        if (!cancelled) {
          toast.error(error instanceof Error ? error.message : 'Failed to load')
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [known])

  function updateRow(key: string, field: keyof FormRow, value: string) {
    setRows((current) => ({
      ...current,
      [key]: { ...current[key], [field]: value },
    }))
  }

  async function save() {
    const next: Record<string, FeeRule> = { ...extra }
    for (const method of methods) {
      const row = rows[method.key] ?? { percent: '0', flat: '0' }
      const percent = Number(row.percent || '0')
      const flat = Number(row.flat || '0')
      if (!Number.isFinite(percent) || percent < 0 || percent > 100) {
        toast.error(`${method.label}: percent must be between 0 and 100`)
        return
      }
      if (!Number.isInteger(flat) || flat < 0) {
        toast.error(`${method.label}: flat fee must be a whole rupiah amount`)
        return
      }
      const percentBps = Math.round(percent * 100)
      if (percentBps === 0 && flat === 0 && method.key !== 'default') {
        delete next[method.key]
      } else {
        next[method.key] = { percent_bps: percentBps, flat }
      }
    }
    setSaving(true)
    try {
      const saved = await api.put<Rules>('/admin/payment-fees', {
        methods: next,
      })
      setRows(toRows(saved))
      toast.success('Payment fees saved')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to save')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className='flex w-full flex-col gap-6'>
      <div className='space-y-1'>
        <h2 className='text-xl font-semibold'>Payment fees</h2>
        <p className='text-sm text-muted-foreground'>
          Estimated gateway cost per payment method. The fee is snapshotted on
          the order when it is paid, so changing this schedule never rewrites
          history. Leave a method at zero if you do not want to estimate it.
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Fee schedule</CardTitle>
          <CardDescription>
            Percent is charged on the order total; the flat fee is added after.
            For example 0.7% + Rp0 on QRIS.
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          {loading ? (
            <p className='text-sm text-muted-foreground'>Loading...</p>
          ) : (
            methods.map((method) => (
              <div
                key={method.key}
                className='grid items-end gap-3 sm:grid-cols-[1fr_120px_160px]'
              >
                <div className='space-y-1'>
                  <Label>{method.label}</Label>
                  <p className='font-mono text-xs text-muted-foreground'>
                    {method.key}
                  </p>
                </div>
                <div className='space-y-1'>
                  <Label htmlFor={`fee-percent-${method.key}`}>Percent</Label>
                  <Input
                    id={`fee-percent-${method.key}`}
                    inputMode='decimal'
                    value={rows[method.key]?.percent ?? '0'}
                    onChange={(event) =>
                      updateRow(method.key, 'percent', event.target.value)
                    }
                  />
                </div>
                <div className='space-y-1'>
                  <Label htmlFor={`fee-flat-${method.key}`}>Flat (Rp)</Label>
                  <Input
                    id={`fee-flat-${method.key}`}
                    inputMode='numeric'
                    value={rows[method.key]?.flat ?? '0'}
                    onChange={(event) =>
                      updateRow(method.key, 'flat', event.target.value)
                    }
                  />
                </div>
              </div>
            ))
          )}
          <Button onClick={() => void save()} disabled={saving || loading}>
            {saving ? 'Saving...' : 'Save fees'}
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}
