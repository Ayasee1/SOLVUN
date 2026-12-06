import { api } from '@/lib/api'

export type AnalyticsSummary = {
  days: number
  funnel: {
    views: number
    add_to_cart: number
    checkout_started: number
    orders: number
    paid: number
  }
  paid_orders: number
  revenue: number
  cogs: number
  shipping_cost: number
  provider_fee: number
  fee_difference: number
  subsidy: number
  refunds: number
  payment_fee: number
  payment_fee_orders: number
  provider_fee_orders: number
  provider_cost: number
  cm_provisional: boolean
  gross_margin: number
  cm: number
  aov: number
  cm_per_order: number
  paid_lines: number
  priced_lines: number
  cogs_coverage_pct: number
  units: number
  units_per_order: number
  paid_sessions: number
  paid_sessions_with_view: number
  paid_sessions_with_checkout: number
  view_to_paid_pct: number
  checkout_to_paid_pct: number
  subsidy_pct: number
  refunded_orders: number
}

export type ShippingBreakdown = {
  key: string
  orders: number
  paid: number
  shipping_charged: number
  subsidy: number
  provider_fee: number
  fee_orders: number
  fee_difference: number
  refund_amount: number
  net_shipping: number
}

export type ShippingEconomics = {
  days: number
  by_courier: ShippingBreakdown[]
  by_zone: ShippingBreakdown[]
}

export function fetchAnalytics(days = 30) {
  return api.get<AnalyticsSummary>(`/admin/analytics?days=${days}`)
}

export type ProductFunnelRow = {
  product_id: number
  name: string
  views: number
  added: number
  paid_orders: number
  units: number
  revenue: number
}

export type ProductFunnelReport = {
  days: number
  products: ProductFunnelRow[]
  unattributed_views: number
  unattributed_adds: number
}

export function fetchProductFunnel(days = 30) {
  return api.get<ProductFunnelReport>(`/admin/analytics/funnel?days=${days}`)
}

export function fetchShippingEconomics(days = 90) {
  return api.get<ShippingEconomics>(`/admin/analytics/shipping?days=${days}`)
}

export type ShippingCostBucket = {
  zone: string
  weight_bucket: string
  orders: number
  fee_orders: number
  cost_p50: number
  cost_p90: number
  charged_p50: number
  subsidy_p50: number
  net_p50: number
  recommended_max_subsidy: number
  low_sample: boolean
}

export type ShippingCostModel = {
  days: number
  buckets: ShippingCostBucket[]
}

export type VariantPerformance = {
  variant_id: number
  variant_name: string
  units: number
  revenue: number
  cogs: number
  gross_margin: number
  orders: number
  paid_lines: number
  priced_lines: number
}

export type ProductPerformance = {
  product_id: number
  name: string
  units: number
  revenue: number
  cogs: number
  gross_margin: number
  orders: number
  paid_lines: number
  priced_lines: number
  variants: VariantPerformance[]
}

export type ProductPerformanceReport = {
  days: number
  products: ProductPerformance[]
}

export function fetchProductPerformance(days = 90) {
  return api.get<ProductPerformanceReport>(
    `/admin/analytics/products?days=${days}`
  )
}

export function fetchShippingCostModel(days = 365) {
  return api.get<ShippingCostModel>(
    `/admin/analytics/shipping-model?days=${days}`
  )
}
