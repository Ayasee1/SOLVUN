import { useEffect, useState } from 'react'
import { FlaskConical, Play, Square } from 'lucide-react'
import { toast } from 'sonner'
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
import { ConfigDrawer } from '@/components/config-drawer'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import {
  createExperiment,
  fetchExperimentReport,
  fetchExperiments,
  updateExperimentStatus,
  type Experiment,
  type ExperimentReport,
} from './api'

const rupiah = new Intl.NumberFormat('id-ID', {
  style: 'currency',
  currency: 'IDR',
  maximumFractionDigits: 0,
})

function parseParams(raw: string): Record<string, unknown> | null {
  try {
    const value: unknown = JSON.parse(raw || '{}')
    if (!value || typeof value !== 'object' || Array.isArray(value)) return null
    return value as Record<string, unknown>
  } catch {
    return null
  }
}

export function Experiments() {
  const [experiments, setExperiments] = useState<Experiment[]>([])
  const [report, setReport] = useState<ExperimentReport | null>(null)
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [control, setControl] = useState('50')
  const [treatment, setTreatment] = useState('50')
  const [controlParams, setControlParams] = useState('{}')
  const [treatmentParams, setTreatmentParams] = useState(
    '{\n  "threshold": 75000\n}'
  )
  const [busy, setBusy] = useState(false)

  async function load() {
    try {
      setExperiments(await fetchExperiments())
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to load')
    }
  }

  useEffect(() => {
    let active = true
    fetchExperiments()
      .then((items) => {
        if (active) setExperiments(items)
      })
      .catch((error) => {
        if (active) {
          toast.error(error instanceof Error ? error.message : 'Failed to load')
        }
      })
    return () => {
      active = false
    }
  }, [])

  async function create() {
    const controlWeight = Number(control)
    const treatmentWeight = Number(treatment)
    if (!key.trim() || !name.trim()) {
      toast.error('Key and name are required')
      return
    }
    if (
      !Number.isInteger(controlWeight) ||
      !Number.isInteger(treatmentWeight) ||
      controlWeight <= 0 ||
      treatmentWeight <= 0 ||
      controlWeight + treatmentWeight !== 100
    ) {
      toast.error('Weights must be positive and add up to 100')
      return
    }
    const controlConfig = parseParams(controlParams)
    const treatmentConfig = parseParams(treatmentParams)
    if (!controlConfig || !treatmentConfig) {
      toast.error('Variant params must be JSON objects')
      return
    }
    setBusy(true)
    try {
      await createExperiment({
        key: key.trim(),
        name: name.trim(),
        status: 'draft',
        primary_metric: 'cm_per_visitor',
        variants: [
          { key: 'control', weight: controlWeight, params: controlConfig },
          {
            key: 'treatment',
            weight: treatmentWeight,
            params: treatmentConfig,
          },
        ],
      })
      setControlParams('{}')
      setKey('')
      setName('')
      await load()
      toast.success('Experiment created')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to create')
    } finally {
      setBusy(false)
    }
  }

  async function setStatus(
    experiment: Experiment,
    status: 'running' | 'stopped'
  ) {
    try {
      await updateExperimentStatus(experiment.key, status)
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to update')
    }
  }

  async function openReport(experiment: Experiment) {
    try {
      setReport(await fetchExperimentReport(experiment.key, 30))
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : 'Failed to load report'
      )
    }
  }

  return (
    <>
      <Header>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ConfigDrawer />
        <ProfileDropdown />
      </Header>
      <Main>
        <div className='space-y-1'>
          <h1 className='flex items-center gap-2 text-3xl font-medium tracking-tight'>
            <FlaskConical className='size-6' />
            Experiments
          </h1>
          <p className='max-w-2xl text-sm text-muted-foreground'>
            Test one shipping rule before it becomes policy. Sessions are split
            deterministically; the report compares CM per visitor, not raw
            revenue.
          </p>
        </div>

        <div className='mt-6 grid divide-y divide-border/70 overflow-hidden rounded-xl border border-border/70 md:grid-cols-4 md:divide-x md:divide-y-0'>
          {[
            ['01', 'Pick a rule', 'Change a threshold or subsidy cap'],
            ['02', 'Split sessions', 'Server assigns control or treatment'],
            ['03', 'Read CM per visitor', 'Wait for 30 sessions per arm'],
            ['04', 'Apply or stop', 'Save the winner or keep control'],
          ].map(([step, title, body]) => (
            <div key={step} className='p-5'>
              <p className='font-mono text-xs text-muted-foreground'>{step}</p>
              <p className='mt-2 text-sm font-medium'>{title}</p>
              <p className='mt-1 text-xs text-muted-foreground'>{body}</p>
            </div>
          ))}
        </div>

        <Card className='mt-8'>
          <CardHeader>
            <CardTitle>New shipping test</CardTitle>
            <CardDescription>
              The control keeps the current policy. The treatment overrides the
              threshold in the variant params. A draft must be started before it
              collects sessions.
            </CardDescription>
          </CardHeader>
          <CardContent className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            <div className='grid gap-2'>
              <Label htmlFor='exp-key'>Key</Label>
              <Input
                id='exp-key'
                value={key}
                onChange={(event) => setKey(event.target.value)}
                placeholder='shipping-threshold'
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='exp-name'>Name</Label>
              <Input
                id='exp-name'
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder='Shipping threshold'
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='exp-control'>Control weight</Label>
              <Input
                id='exp-control'
                inputMode='numeric'
                value={control}
                onChange={(event) => setControl(event.target.value)}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='exp-treatment'>Treatment weight</Label>
              <Input
                id='exp-treatment'
                inputMode='numeric'
                value={treatment}
                onChange={(event) => setTreatment(event.target.value)}
              />
            </div>
            <div className='grid gap-2 sm:col-span-2'>
              <Label htmlFor='exp-control-params'>Control params (JSON)</Label>
              <Input
                id='exp-control-params'
                value={controlParams}
                onChange={(event) => setControlParams(event.target.value)}
                placeholder='{}'
              />
            </div>
            <div className='grid gap-2 sm:col-span-2'>
              <Label htmlFor='exp-treatment-params'>
                Treatment params (JSON)
              </Label>
              <Input
                id='exp-treatment-params'
                value={treatmentParams}
                onChange={(event) => setTreatmentParams(event.target.value)}
                placeholder='{"threshold": 75000}'
              />
            </div>
            <p className='text-xs text-muted-foreground sm:col-span-2 lg:col-span-4'>
              For the shipping test, use key{' '}
              <code className='font-mono'>shipping-threshold</code> and set{' '}
              <code className='font-mono'>threshold</code> or{' '}
              <code className='font-mono'>max_subsidy</code> in the variant
              params. The same threshold is used in the cart and at checkout.
            </p>
            <Button
              className='lg:col-span-4'
              onClick={() => void create()}
              disabled={busy}
            >
              {busy ? 'Creating...' : 'Create experiment'}
            </Button>
          </CardContent>
        </Card>

        <div className='mt-6 space-y-3'>
          {experiments.length === 0 ? (
            <div className='rounded-xl border border-border/70 p-6'>
              <p className='text-sm font-medium'>No experiment yet</p>
              <p className='mt-1 max-w-2xl text-sm text-muted-foreground'>
                Start with the shipping threshold: control keeps the current
                policy, treatment lowers the minimum. It runs as a draft until
                you start it.
              </p>
              <Button
                className='mt-4'
                size='sm'
                variant='outline'
                onClick={() => {
                  setKey('shipping-threshold')
                  setName('Shipping threshold')
                  setControlParams('{}')
                  setTreatmentParams('{\n  "threshold": 75000\n}')
                  setControl('50')
                  setTreatment('50')
                }}
              >
                Use suggested test
              </Button>
            </div>
          ) : (
            experiments.map((experiment) => (
              <Card key={experiment.key}>
                <CardContent className='flex flex-wrap items-center gap-3 p-4'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex items-center gap-2'>
                      <p className='font-medium'>{experiment.name}</p>
                      <Badge variant='outline'>{experiment.status}</Badge>
                    </div>
                    <p className='font-mono text-xs text-muted-foreground'>
                      {experiment.key} ·{' '}
                      {experiment.variants
                        .map((variant) => `${variant.key} ${variant.weight}%`)
                        .join(' / ')}
                    </p>
                  </div>
                  {experiment.status === 'running' ? (
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => void setStatus(experiment, 'stopped')}
                    >
                      <Square className='size-3.5' />
                      Stop
                    </Button>
                  ) : (
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => void setStatus(experiment, 'running')}
                    >
                      <Play className='size-3.5' />
                      Start
                    </Button>
                  )}
                  <Button
                    size='sm'
                    variant='ghost'
                    onClick={() => void openReport(experiment)}
                  >
                    Report
                  </Button>
                </CardContent>
              </Card>
            ))
          )}
        </div>

        {report ? (
          <Card className='mt-6'>
            <CardHeader>
              <CardTitle>
                {report.experiment.name} — last {report.days} days
              </CardTitle>
              <CardDescription>
                {report.cm_inference_ready
                  ? report.variants.some(
                      (variant) =>
                        variant.key !== 'control' && variant.cm_diff_reliable
                    )
                    ? 'Treatment differs at 5%; check every guardrail before applying.'
                    : 'No reliable CM difference at 5%; keep control or run longer.'
                  : `Collecting data: ${report.min_exposed} of 30 sessions in the smallest arm.`}{' '}
                Chi-square {report.chi_square.toFixed(2)}
                {report.srm_suspect
                  ? ' · SRM suspect: exposure split does not match the weights'
                  : ' · exposure split looks healthy'}
                <br />
                Paid-conversion power: baseline {report.baseline_rate_pct}%,
                need {report.required_per_variant} per variant for a{' '}
                {report.mde_relative_pct}% relative lift; smallest arm has{' '}
                {report.min_exposed}.{' '}
                {report.enough_data
                  ? 'Enough conversion data to read.'
                  : 'Still collecting conversion data.'}
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-3 md:grid-cols-2'>
              {report.variants.map((variant) => (
                <div key={variant.key} className='rounded-xl border p-4'>
                  <div className='flex items-center gap-2'>
                    <p className='font-mono text-sm font-medium'>
                      {variant.key}
                    </p>
                    {variant.cm_provisional ? (
                      <Badge variant='outline'>CM provisional</Badge>
                    ) : null}
                  </div>
                  <div className='mt-2 grid grid-cols-2 gap-x-4 gap-y-1 text-xs text-muted-foreground'>
                    <span>Exposed</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.exposed}
                    </span>
                    <span>Paid orders</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.paid}
                    </span>
                    <span>Expired unpaid</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.expired}
                    </span>
                    <span>Refunded</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.refunded} ({rupiah.format(variant.refund_amount)}
                      )
                    </span>
                    <span>Failed shipments</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.shipment_failed}
                    </span>
                    <span>Shipping subsidy</span>
                    <span className='text-foreground tabular-nums'>
                      {rupiah.format(variant.subsidy)}
                    </span>
                    <span>Payment fee</span>
                    <span className='text-foreground tabular-nums'>
                      {rupiah.format(variant.payment_fee)}
                    </span>
                    <span>Provider fee known</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.provider_fee_orders}/{variant.paid}
                    </span>
                    <span>HPP lines</span>
                    <span className='text-foreground tabular-nums'>
                      {variant.priced_lines}/{variant.paid_lines}
                    </span>
                    <span>AOV</span>
                    <span className='text-foreground tabular-nums'>
                      {rupiah.format(variant.aov)}
                    </span>
                    <span>CM</span>
                    <span className='text-foreground tabular-nums'>
                      {rupiah.format(variant.cm)}
                    </span>
                    <span>CM / visitor</span>
                    <span className='text-foreground tabular-nums'>
                      {rupiah.format(variant.cm_per_visitor)}
                    </span>
                    {report.cm_inference_ready ? (
                      <>
                        <span>CM 95% CI</span>
                        <span className='text-foreground tabular-nums'>
                          {rupiah.format(variant.cm_ci95_low)} –{' '}
                          {rupiah.format(variant.cm_ci95_high)}
                        </span>
                      </>
                    ) : (
                      <>
                        <span>CM inference</span>
                        <span className='text-foreground tabular-nums'>
                          needs 30 sessions/arm
                        </span>
                      </>
                    )}
                  </div>
                </div>
              ))}
            </CardContent>
          </Card>
        ) : null}

        {report && report.cm_inference_ready
          ? report.variants
              .filter((variant) => variant.key !== 'control')
              .map((variant) => (
                <Card key={`diff-${variant.key}`} className='mt-4'>
                  <CardHeader>
                    <CardTitle>
                      {variant.key} vs control: CM per visitor
                    </CardTitle>
                    <CardDescription>
                      Fixed-horizon large-sample 95% CI. This is not a
                      sequential test; do not treat repeated peeks as
                      independent.
                    </CardDescription>
                  </CardHeader>
                  <CardContent className='flex flex-wrap items-center gap-4 text-sm'>
                    <span className='font-semibold tabular-nums'>
                      {rupiah.format(variant.cm_diff)}
                    </span>
                    <span className='text-muted-foreground tabular-nums'>
                      CI {rupiah.format(variant.cm_diff_ci95_low)} –{' '}
                      {rupiah.format(variant.cm_diff_ci95_high)}
                    </span>
                    <span className='text-muted-foreground tabular-nums'>
                      p ={' '}
                      {variant.cm_diff_p_value < 0.001
                        ? '< 0.001'
                        : variant.cm_diff_p_value.toFixed(3)}
                    </span>
                    {variant.cm_diff_reliable ? (
                      <Badge>significant at 5%</Badge>
                    ) : (
                      <Badge variant='outline'>not significant at 5%</Badge>
                    )}
                  </CardContent>
                </Card>
              ))
          : null}
      </Main>
    </>
  )
}
