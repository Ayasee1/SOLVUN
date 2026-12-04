import { api } from '@/lib/api'

export type ExperimentVariant = {
  key: string
  weight: number
  params?: Record<string, unknown>
}

export type Experiment = {
  key: string
  name: string
  status: 'draft' | 'running' | 'stopped'
  primary_metric: string
  variants: ExperimentVariant[]
  created_at: string
  updated_at: string
}

export type VariantReport = {
  key: string
  exposed: number
  orders: number
  paid: number
  expired: number
  provider_fee_orders: number
  paid_lines: number
  priced_lines: number
  cm_provisional: boolean
  revenue: number
  cogs: number
  subsidy: number
  payment_fee: number
  refunded: number
  refund_amount: number
  shipment_failed: number
  cm: number
  aov: number
  cm_per_visitor: number
  cm_stderr: number
  cm_ci95_low: number
  cm_ci95_high: number
  cm_diff: number
  cm_diff_ci95_low: number
  cm_diff_ci95_high: number
  cm_diff_p_value: number
  cm_diff_significant: boolean
  cm_diff_reliable: boolean
}

export type ExperimentReport = {
  experiment: Experiment
  days: number
  variants: VariantReport[]
  chi_square: number
  srm_suspect: boolean
  baseline_rate_pct: number
  mde_relative_pct: number
  required_per_variant: number
  min_exposed: number
  enough_data: boolean
  cm_inference_ready: boolean
}

export function fetchExperiments() {
  return api.get<Experiment[]>('/admin/experiments')
}

export function createExperiment(body: {
  key: string
  name: string
  status: 'draft' | 'running'
  primary_metric: string
  variants: ExperimentVariant[]
}) {
  return api.post<Experiment>('/admin/experiments', body)
}

export function updateExperimentStatus(
  key: string,
  status: 'draft' | 'running' | 'stopped'
) {
  return api.patch<Experiment>(`/admin/experiments/${key}`, { status })
}

export function fetchExperimentReport(key: string, days = 30) {
  return api.get<ExperimentReport>(
    `/admin/experiments/${key}/report?days=${days}`
  )
}
