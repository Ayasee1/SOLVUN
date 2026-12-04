import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { Badge } from '@/components/ui/badge'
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

type Policy = {
  enabled: boolean
  threshold: number
  max_subsidy: number
  zone_prefixes: string[]
  max_weight_gram: number
}

type PolicyVersion = {
  id: number
  name: string
  version: number
  priority: number
  conditions: {
    min_subtotal: number
    max_subtotal: number
    max_weight_gram: number
    zone_prefixes: string[]
  }
  actions: {
    free_shipping: boolean
    max_subsidy: number
    cheapest_only: boolean
  }
  starts_at?: string
  ends_at?: string
  active: boolean
  created_by: string
  approved_by: string
  created_at: string
}

type AuditEntry = {
  id: number
  policy_id: number
  action: string
  actor: string
  snapshot?: PolicyVersion
  created_at: string
}

const emptyPolicy: Policy = {
  enabled: false,
  threshold: 160000,
  max_subsidy: 15000,
  zone_prefixes: [],
  max_weight_gram: 0,
}

const rupiah = new Intl.NumberFormat('id-ID', {
  style: 'currency',
  currency: 'IDR',
  maximumFractionDigits: 0,
})

function conditionsSummary(version: PolicyVersion) {
  const parts = [
    version.conditions.min_subtotal
      ? `min ${rupiah.format(version.conditions.min_subtotal)}`
      : 'no minimum',
    version.conditions.max_weight_gram
      ? `≤ ${version.conditions.max_weight_gram} g`
      : 'no weight cap',
    version.conditions.zone_prefixes.length
      ? `zones ${version.conditions.zone_prefixes.join(', ')}`
      : 'all zones',
  ]
  return parts.join(' · ')
}

export function ShippingSettings() {
  const [policy, setPolicy] = useState<Policy>(emptyPolicy)
  const [zones, setZones] = useState('')
  const [name, setName] = useState('Admin update')
  const [priority, setPriority] = useState('100')
  const [versions, setVersions] = useState<PolicyVersion[]>([])
  const [audit, setAudit] = useState<AuditEntry[]>([])
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    const [current, list, entries] = await Promise.all([
      api.get<Policy>('/admin/shipping'),
      api.get<PolicyVersion[]>('/admin/shipping/policies'),
      api.get<AuditEntry[]>('/admin/shipping/audit?limit=15'),
    ])
    setPolicy(current)
    setZones((current.zone_prefixes ?? []).join(', '))
    setVersions(list)
    setAudit(entries)
  }, [])

  useEffect(() => {
    let cancelled = false
    async function initial() {
      try {
        const [current, list, entries] = await Promise.all([
          api.get<Policy>('/admin/shipping'),
          api.get<PolicyVersion[]>('/admin/shipping/policies'),
          api.get<AuditEntry[]>('/admin/shipping/audit?limit=15'),
        ])
        if (cancelled) return
        setPolicy(current)
        setZones((current.zone_prefixes ?? []).join(', '))
        setVersions(list)
        setAudit(entries)
      } catch (error) {
        if (!cancelled) {
          toast.error(error instanceof Error ? error.message : 'Failed to load')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    }
    void initial()
    return () => {
      cancelled = true
    }
  }, [])

  async function save() {
    if (policy.enabled && policy.max_subsidy <= 0) {
      toast.error('Maximum subsidy must be greater than 0 when enabled')
      return
    }
    const priorityValue = Number(priority)
    if (!Number.isInteger(priorityValue) || priorityValue < 0) {
      toast.error('Priority must be a non-negative whole number')
      return
    }
    setSaving(true)
    try {
      await api.post<PolicyVersion>('/admin/shipping/policies', {
        name: name.trim() || 'Admin update',
        priority: priorityValue,
        active: true,
        conditions: {
          min_subtotal: policy.threshold,
          max_weight_gram: policy.max_weight_gram,
          zone_prefixes: zones
            .split(',')
            .map((value) => value.trim())
            .filter(Boolean),
        },
        actions: {
          free_shipping: policy.enabled,
          max_subsidy: policy.max_subsidy,
          cheapest_only: true,
        },
      })
      await load()
      toast.success('New policy version saved')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to save')
    } finally {
      setSaving(false)
    }
  }

  async function setActive(version: PolicyVersion, active: boolean) {
    try {
      await api.patch(`/admin/shipping/policies/${version.id}`, { active })
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to update')
    }
  }

  async function rollback(version: PolicyVersion) {
    try {
      await api.post(`/admin/shipping/policies/${version.id}/rollback`)
      await load()
      toast.success(`Restored version ${version.version}`)
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : 'Failed to roll back'
      )
    }
  }

  async function killSwitch() {
    if (!window.confirm('Disable all free shipping right now?')) return
    try {
      await api.post('/admin/shipping/kill')
      await load()
      toast.success('Free shipping disabled')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to disable')
    }
  }

  return (
    <div className='space-y-6'>
      <div>
        <h2 className='text-xl font-semibold tracking-tight'>Shipping</h2>
        <p className='text-sm text-muted-foreground'>
          Free shipping is applied to the cheapest eligible courier, up to the
          subsidy cap. Every save creates an immutable version; the highest
          priority matching rule wins.
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>New policy version</CardTitle>
          <CardDescription>
            Conditions are evaluated server-side before any shipping price is
            shown. A disabled rule with higher priority blocks lower rules.
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-5'>
          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='grid gap-2'>
              <Label htmlFor='policy-name'>Name</Label>
              <Input
                id='policy-name'
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder='Admin update'
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='policy-priority'>Priority</Label>
              <Input
                id='policy-priority'
                inputMode='numeric'
                value={priority}
                onChange={(event) => setPriority(event.target.value)}
              />
              <p className='text-xs text-muted-foreground'>
                Higher wins. Use 1000 for a kill switch.
              </p>
            </div>
          </div>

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

          <div className='flex flex-wrap gap-2'>
            <Button onClick={() => void save()} disabled={saving || loading}>
              {saving ? 'Saving...' : 'Save as new version'}
            </Button>
            <Button variant='destructive' onClick={() => void killSwitch()}>
              Kill switch
            </Button>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Version history</CardTitle>
          <CardDescription>
            Activate, deactivate, or restore an earlier version. Rollback
            creates a new version so the history stays append-only.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className='overflow-hidden rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>v</TableHead>
                  <TableHead>Name</TableHead>
                  <TableHead>Priority</TableHead>
                  <TableHead>Conditions</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead className='text-right'>Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {versions.map((version) => (
                  <TableRow key={version.id}>
                    <TableCell className='tabular-nums'>
                      {version.version}
                    </TableCell>
                    <TableCell className='max-w-40 truncate text-sm'>
                      {version.name}
                    </TableCell>
                    <TableCell className='tabular-nums'>
                      {version.priority}
                    </TableCell>
                    <TableCell className='text-xs text-muted-foreground'>
                      {conditionsSummary(version)}
                    </TableCell>
                    <TableCell>
                      <Badge variant={version.active ? 'default' : 'outline'}>
                        {version.active
                          ? version.actions.free_shipping
                            ? 'active'
                            : 'blocking'
                          : 'inactive'}
                      </Badge>
                    </TableCell>
                    <TableCell className='space-x-1 text-right'>
                      <Button
                        size='sm'
                        variant='ghost'
                        onClick={() => void setActive(version, !version.active)}
                      >
                        {version.active ? 'Deactivate' : 'Activate'}
                      </Button>
                      <Button
                        size='sm'
                        variant='ghost'
                        onClick={() => void rollback(version)}
                      >
                        Restore
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Audit log</CardTitle>
          <CardDescription>
            Every create, activate, deactivate, rollback, and kill switch.
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-2'>
          {audit.map((entry) => (
            <div
              key={entry.id}
              className='flex flex-wrap items-center justify-between gap-2 rounded-md border p-3 text-sm'
            >
              <span>
                <Badge variant='outline'>{entry.action}</Badge>{' '}
                <span className='font-mono text-xs'>
                  v{entry.snapshot?.version ?? '?'} {entry.snapshot?.name ?? ''}
                </span>
              </span>
              <span className='text-xs text-muted-foreground'>
                {entry.actor} · {new Date(entry.created_at).toLocaleString()}
              </span>
            </div>
          ))}
          {audit.length === 0 ? (
            <p className='text-sm text-muted-foreground'>No entries yet.</p>
          ) : null}
        </CardContent>
      </Card>
    </div>
  )
}
