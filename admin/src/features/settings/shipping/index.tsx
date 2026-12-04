import { useEffect, useState } from 'react'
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
import { Switch } from '@/components/ui/switch'

type Policy = {
  enabled: boolean
  threshold: number
  max_subsidy: number
  zone_prefixes: string[]
  max_weight_gram: number
}

const emptyPolicy: Policy = {
  enabled: false,
  threshold: 160000,
  max_subsidy: 15000,
  zone_prefixes: [],
  max_weight_gram: 0,
}

export function ShippingSettings() {
  const [policy, setPolicy] = useState<Policy>(emptyPolicy)
  const [zones, setZones] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let cancelled = false
    api
      .get<Policy>('/admin/shipping')
      .then((value) => {
        if (cancelled) return
        setPolicy(value)
        setZones((value.zone_prefixes ?? []).join(', '))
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
  }, [])

  async function save() {
    setSaving(true)
    try {
      const next: Policy = {
        ...policy,
        zone_prefixes: zones
          .split(',')
          .map((value) => value.trim())
          .filter(Boolean),
      }
      const saved = await api.put<Policy>('/admin/shipping', next)
      setPolicy(saved)
      setZones((saved.zone_prefixes ?? []).join(', '))
      toast.success('Shipping policy saved')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to save')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className='space-y-6'>
      <div>
        <h2 className='text-xl font-semibold tracking-tight'>Shipping</h2>
        <p className='text-sm text-muted-foreground'>
          Free shipping is applied to the cheapest eligible courier, up to the
          subsidy cap. The server enforces it at checkout.
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Free shipping rule</CardTitle>
          <CardDescription>
            Leave disabled to charge every order the provider rate.
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-5'>
          <div className='flex items-center justify-between gap-4 rounded-lg border p-4'>
            <div>
              <p className='text-sm font-medium'>Enable free shipping</p>
              <p className='text-xs text-muted-foreground'>
                The cheapest eligible rate is discounted after the threshold.
              </p>
            </div>
            <Switch
              checked={policy.enabled}
              onCheckedChange={(enabled) =>
                setPolicy((current) => ({ ...current, enabled }))
              }
            />
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='grid gap-2'>
              <Label htmlFor='threshold'>Minimum subtotal (IDR)</Label>
              <Input
                id='threshold'
                inputMode='numeric'
                value={String(policy.threshold)}
                onChange={(event) =>
                  setPolicy((current) => ({
                    ...current,
                    threshold: Number(event.target.value) || 0,
                  }))
                }
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='subsidy'>Maximum subsidy per order (IDR)</Label>
              <Input
                id='subsidy'
                inputMode='numeric'
                value={String(policy.max_subsidy)}
                onChange={(event) =>
                  setPolicy((current) => ({
                    ...current,
                    max_subsidy: Number(event.target.value) || 0,
                  }))
                }
              />
            </div>
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='grid gap-2'>
              <Label htmlFor='zones'>Postal prefixes (optional)</Label>
              <Input
                id='zones'
                value={zones}
                onChange={(event) => setZones(event.target.value)}
                placeholder='4, 5, 6'
              />
              <p className='text-xs text-muted-foreground'>
                Comma-separated. Empty means every destination.
              </p>
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='weight'>Maximum cart weight (grams)</Label>
              <Input
                id='weight'
                inputMode='numeric'
                value={String(policy.max_weight_gram)}
                onChange={(event) =>
                  setPolicy((current) => ({
                    ...current,
                    max_weight_gram: Number(event.target.value) || 0,
                  }))
                }
              />
              <p className='text-xs text-muted-foreground'>
                0 means no weight limit.
              </p>
            </div>
          </div>

          <Button onClick={() => void save()} disabled={saving || loading}>
            {saving ? 'Saving...' : 'Save shipping policy'}
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}
