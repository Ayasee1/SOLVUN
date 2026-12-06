import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import { queryWithToast } from '@/lib/query'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfigDrawer } from '@/components/config-drawer'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import {
  fetchAnalytics,
  fetchProductFunnel,
  fetchProductPerformance,
  fetchShippingCostModel,
  fetchShippingEconomics,
  type ShippingBreakdown,
  type ShippingCostBucket,
} from './api'
import { ProductPerformanceTable } from './product-table'

const rupiah = new Intl.NumberFormat('id-ID', {
  style: 'currency',
  currency: 'IDR',
  maximumFractionDigits: 0,
})

const number = new Intl.NumberFormat('id-ID')

function signedRupiah(value: number) {
  if (value === 0) return rupiah.format(0)
  return `${value < 0 ? '−' : ''}${rupiah.format(Math.abs(value))}`
}

function ChainStep({
  index,
  label,
  value,
  hint,
}: {
  index: number
  label: string
  value: string
  hint: string
}) {
  return (
    <div className='p-5'>
      <div className='flex items-center gap-2 text-xs text-muted-foreground'>
        <span className='font-mono'>{String(index).padStart(2, '0')}</span>
        <span>{label}</span>
      </div>
      <p className='mt-3 text-2xl font-medium tabular-nums'>{value}</p>
      <p className='mt-1 text-xs text-muted-foreground'>{hint}</p>
    </div>
  )
}

function MoneyRow({
  label,
  value,
  width,
  hint,
  total,
}: {
  label: string
  value: number
  width: number
  hint?: string
  total?: boolean
}) {
  return (
    <div className='space-y-2'>
      <div className='flex items-baseline justify-between gap-4'>
        <span
          className={cn(
            'text-sm',
            total ? 'font-medium text-foreground' : 'text-muted-foreground'
          )}
        >
          {label}
        </span>
        <span
          className={cn(
            'text-sm tabular-nums',
            total
              ? 'font-medium text-emerald-700 dark:text-emerald-400'
              : 'text-foreground'
          )}
        >
          {signedRupiah(value)}
        </span>
      </div>
      <div className='h-1.5 overflow-hidden rounded-full bg-muted'>
        <div
          className={cn(
            'h-full rounded-full',
            total ? 'bg-emerald-600/70' : 'bg-foreground/20'
          )}
          style={{ width: `${Math.max(1, width)}%` }}
        />
      </div>
      {hint ? <p className='text-xs text-muted-foreground'>{hint}</p> : null}
    </div>
  )
}

function ShippingTable({
  rows,
  mode,
}: {
  rows: ShippingBreakdown[]
  mode: string
}) {
  if (rows.length === 0) {
    return (
      <p className='text-sm text-muted-foreground'>
        No paid orders in this window.
      </p>
    )
  }
  return (
    <div className='overflow-hidden rounded-lg border border-border/70'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{mode === 'courier' ? 'Courier' : 'Zone'}</TableHead>
            <TableHead className='text-right'>Paid</TableHead>
            <TableHead className='text-right'>Charged</TableHead>
            <TableHead className='text-right'>Subsidy</TableHead>
            <TableHead className='text-right'>Courier cost</TableHead>
            <TableHead className='text-right'>Net</TableHead>
            <TableHead className='text-right'>Fee known</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.key}>
              <TableCell className='font-mono text-xs'>{row.key}</TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.paid}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {rupiah.format(row.shipping_charged)}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {rupiah.format(row.subsidy)}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.fee_orders > 0 ? rupiah.format(row.provider_fee) : '—'}
              </TableCell>
              <TableCell
                className={cn(
                  'text-right tabular-nums',
                  row.fee_orders > 0 && row.net_shipping < 0
                    ? 'text-red-600 dark:text-red-400'
                    : ''
                )}
              >
                {row.fee_orders > 0 ? signedRupiah(row.net_shipping) : '—'}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.fee_orders}/{row.paid}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

function CostTable({ rows }: { rows: ShippingCostBucket[] }) {
  return (
    <div className='overflow-x-auto rounded-lg border border-border/70'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Zone</TableHead>
            <TableHead>Weight</TableHead>
            <TableHead className='text-right'>Fee / orders</TableHead>
            <TableHead className='text-right'>Cost p50</TableHead>
            <TableHead className='text-right'>Cost p90</TableHead>
            <TableHead className='text-right'>Charged p50</TableHead>
            <TableHead className='text-right'>Net p50</TableHead>
            <TableHead className='text-right'>Suggested cap</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={`${row.zone}-${row.weight_bucket}`}>
              <TableCell className='font-mono text-xs'>{row.zone}</TableCell>
              <TableCell>{row.weight_bucket}</TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.fee_orders}/{row.orders}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.fee_orders > 0 ? rupiah.format(row.cost_p50) : '—'}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.fee_orders > 0 ? rupiah.format(row.cost_p90) : '—'}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {rupiah.format(row.charged_p50)}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.fee_orders > 0 ? signedRupiah(row.net_p50) : '—'}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {row.low_sample ? (
                  <Badge variant='outline'>low sample</Badge>
                ) : (
                  rupiah.format(row.recommended_max_subsidy)
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

export function Analytics() {
  const [shippingMode, setShippingMode] = useState<'courier' | 'zone'>(
    'courier'
  )
  const query = useQuery({
    queryKey: ['analytics', 30],
    queryFn: () => queryWithToast(() => fetchAnalytics(30)),
    retry: false,
  })
  const shippingQuery = useQuery({
    queryKey: ['analytics', 'shipping', 90],
    queryFn: () => queryWithToast(() => fetchShippingEconomics(90)),
    retry: false,
  })
  const modelQuery = useQuery({
    queryKey: ['analytics', 'shipping-model', 365],
    queryFn: () => queryWithToast(() => fetchShippingCostModel(365)),
    retry: false,
  })
  const productsQuery = useQuery({
    queryKey: ['analytics', 'products', 90],
    queryFn: () => queryWithToast(() => fetchProductPerformance(90)),
    retry: false,
  })
  const funnelQuery = useQuery({
    queryKey: ['analytics', 'funnel', 30],
    queryFn: () => queryWithToast(() => fetchProductFunnel(30)),
    retry: false,
  })
  const data = query.data
  const shipping = shippingQuery.data
  const model = modelQuery.data
  const products = productsQuery.data?.products ?? []
  const funnel = funnelQuery.data

  const shippingRows =
    shippingMode === 'courier'
      ? (shipping?.by_courier ?? [])
      : (shipping?.by_zone ?? [])
  const buckets = model?.buckets ?? []
  const feeOrders = buckets.reduce((sum, bucket) => sum + bucket.fee_orders, 0)
  const bucketOrders = buckets.reduce((sum, bucket) => sum + bucket.orders, 0)
  const allLowSample = buckets.length > 0 && buckets.every((b) => b.low_sample)

  const revenue = data?.revenue ?? 0
  const bridge = data
    ? [
        {
          label: 'Revenue',
          value: data.revenue,
          width: 100,
        },
        {
          label: 'HPP',
          value: -data.cogs,
          width: revenue ? (data.cogs / revenue) * 100 : 1,
        },
        {
          label: 'Shipping cost in CM (known + placeholder)',
          value: -data.provider_cost,
          width: revenue ? (data.provider_cost / revenue) * 100 : 1,
        },
        {
          label: 'Refunds',
          value: -data.refunds,
          width: revenue ? (data.refunds / revenue) * 100 : 1,
        },
        {
          label: 'Payment fee',
          value: -data.payment_fee,
          width: revenue ? (data.payment_fee / revenue) * 100 : 1,
        },
      ]
    : []

  return (
    <>
      <Header>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ConfigDrawer />
        <ProfileDropdown />
      </Header>
      <Main>
        <div className='flex flex-wrap items-start justify-between gap-4'>
          <div>
            <h1 className='text-3xl font-medium tracking-tight'>Insights</h1>
            <p className='mt-2 max-w-2xl text-sm text-muted-foreground'>
              Last 30 days. From sessions to contribution margin, then decide
              whether the shipping policy should change
            </p>
          </div>
          {data ? (
            <Badge variant='outline'>
              {data.cm_provisional ? 'CM provisional' : 'CM ready'}
            </Badge>
          ) : null}
        </div>

        {query.isLoading ? (
          <p className='mt-8 text-sm text-muted-foreground'>Loading...</p>
        ) : !data ? (
          <p className='mt-8 text-sm text-muted-foreground'>
            Could not load analytics.
          </p>
        ) : (
          <div className='mt-8 space-y-8'>
            {data.cm_provisional ? (
              <div className='rounded-xl border border-amber-500/40 bg-amber-500/[0.04] p-5'>
                <div className='flex flex-wrap items-start justify-between gap-4'>
                  <div className='max-w-2xl'>
                    <p className='text-sm font-medium text-amber-800 dark:text-amber-300'>
                      Fix the cost data before trusting CM
                    </p>
                    <p className='mt-1 text-sm text-muted-foreground'>
                      HPP covers {data.priced_lines}/{data.paid_lines} paid
                      lines, provider fee {data.provider_fee_orders}/
                      {data.paid_orders} orders, payment fee{' '}
                      {data.payment_fee_orders}/{data.paid_orders} orders.
                      Missing provider fees use the customer-paid shipping as a
                      neutral placeholder, which can still overstate CM.
                    </p>
                  </div>
                  <div className='flex flex-wrap gap-2'>
                    <Button asChild size='sm' variant='outline'>
                      <Link to='/products'>Add product costs</Link>
                    </Button>
                    <Button asChild size='sm' variant='outline'>
                      <Link to='/settings/payment-fees'>Payment fees</Link>
                    </Button>
                  </div>
                </div>
              </div>
            ) : null}

            <section>
              <div className='flex flex-wrap items-end justify-between gap-3'>
                <div>
                  <h2 className='text-base font-medium'>The chain</h2>
                  <p className='mt-1 text-sm text-muted-foreground'>
                    Each step counts unique sessions unless it says orders
                  </p>
                </div>
                <p className='text-xs text-muted-foreground'>
                  Paid sessions linked: {number.format(data.paid_sessions)}
                </p>
              </div>

              <div className='mt-4 grid divide-y divide-border/70 overflow-hidden rounded-xl border border-border/70 md:grid-cols-4 md:divide-x md:divide-y-0'>
                <ChainStep
                  index={1}
                  label='Product views'
                  value={number.format(data.funnel.views)}
                  hint='sessions'
                />
                <ChainStep
                  index={2}
                  label='Added to cart'
                  value={number.format(data.funnel.add_to_cart)}
                  hint='sessions'
                />
                <ChainStep
                  index={3}
                  label='Checkout started'
                  value={number.format(data.funnel.checkout_started)}
                  hint='sessions'
                />
                <ChainStep
                  index={4}
                  label='Paid'
                  value={number.format(data.funnel.paid)}
                  hint='orders'
                />
              </div>

              <div className='mt-3 flex flex-wrap gap-x-6 gap-y-1 text-xs text-muted-foreground'>
                <span>
                  View to paid: {data.view_to_paid_pct}% (
                  {data.paid_sessions_with_view} sessions)
                </span>
                <span>
                  Checkout to paid: {data.checkout_to_paid_pct}% (
                  {data.paid_sessions_with_checkout} sessions)
                </span>
                {data.paid_sessions === 0 ? (
                  <span>
                    These are independent counts, not a conversion funnel, until
                    new orders carry a session
                  </span>
                ) : null}
              </div>

              <div className='mt-6'>
                <div className='flex flex-wrap items-end justify-between gap-3'>
                  <div>
                    <h3 className='text-sm font-medium'>Which products</h3>
                    <p className='mt-1 text-xs text-muted-foreground'>
                      Unique sessions per product, matched to paid orders.
                      Revenue is item value before shipping. Checkout started
                      stays session-level, so it is not attributed here.
                    </p>
                  </div>
                  <p className='text-xs text-muted-foreground'>
                    Last {funnel?.days ?? 30} days
                  </p>
                </div>

                <div className='mt-3 overflow-hidden rounded-xl border border-border/70'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Product</TableHead>
                        <TableHead className='text-right'>Views</TableHead>
                        <TableHead className='text-right'>Added</TableHead>
                        <TableHead className='text-right'>View → add</TableHead>
                        <TableHead className='text-right'>
                          Paid orders
                        </TableHead>
                        <TableHead className='text-right'>Units</TableHead>
                        <TableHead className='text-right'>Revenue</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(funnel?.products ?? []).map((row) => (
                        <TableRow key={row.product_id}>
                          <TableCell className='font-medium'>
                            {row.name || `Product #${row.product_id}`}
                          </TableCell>
                          <TableCell className='text-right tabular-nums'>
                            {number.format(row.views)}
                          </TableCell>
                          <TableCell className='text-right tabular-nums'>
                            {number.format(row.added)}
                          </TableCell>
                          <TableCell className='text-right tabular-nums'>
                            {row.views > 0
                              ? `${Math.round((row.added / row.views) * 100)}%`
                              : '—'}
                          </TableCell>
                          <TableCell className='text-right tabular-nums'>
                            {number.format(row.paid_orders)}
                          </TableCell>
                          <TableCell className='text-right tabular-nums'>
                            {number.format(row.units)}
                          </TableCell>
                          <TableCell className='text-right tabular-nums'>
                            {rupiah.format(row.revenue)}
                          </TableCell>
                        </TableRow>
                      ))}
                      {(funnel?.products ?? []).length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={7}
                            className='py-6 text-center text-sm text-muted-foreground'
                          >
                            No product-attributed sessions yet.
                          </TableCell>
                        </TableRow>
                      ) : null}
                    </TableBody>
                  </Table>
                </div>
                {funnel &&
                (funnel.unattributed_views > 0 ||
                  funnel.unattributed_adds > 0) ? (
                  <p className='mt-2 text-xs text-muted-foreground'>
                    {number.format(funnel.unattributed_views)} view and{' '}
                    {number.format(funnel.unattributed_adds)} add-to-cart
                    sessions carried no product id and are not in this table.
                  </p>
                ) : null}
              </div>
            </section>

            <section className='grid gap-6 lg:grid-cols-[1.6fr_1fr]'>
              <div className='rounded-xl border border-border/70 p-6'>
                <div>
                  <h2 className='text-base font-medium'>
                    Where the money goes
                  </h2>
                  <p className='mt-1 text-sm text-muted-foreground'>
                    Revenue down to contribution margin for the last 30 days
                  </p>
                </div>

                <div className='mt-6 space-y-5'>
                  {bridge.map((row) => (
                    <MoneyRow
                      key={row.label}
                      label={row.label}
                      value={row.value}
                      width={row.width}
                      hint={
                        row.label.startsWith('Shipping cost')
                          ? `${data.provider_fee_orders}/${data.paid_orders} orders known · ${rupiah.format(data.provider_fee)} known · ${rupiah.format(data.provider_cost - data.provider_fee)} placeholder`
                          : undefined
                      }
                    />
                  ))}
                  <div className='border-t border-border/70 pt-5'>
                    <MoneyRow
                      label='Contribution margin'
                      value={data.cm}
                      width={revenue ? (data.cm / revenue) * 100 : 1}
                      total
                    />
                  </div>
                </div>
              </div>

              <div className='rounded-xl border border-border/70 p-6'>
                <h2 className='text-base font-medium'>Unit economics</h2>
                <dl className='mt-5 space-y-4'>
                  {[
                    ['AOV', rupiah.format(data.aov)],
                    [
                      'Units sold',
                      `${number.format(data.units)} (${data.units_per_order}/order)`,
                    ],
                    [
                      'Shipping subsidy',
                      `${rupiah.format(data.subsidy)} (${data.subsidy_pct}% of revenue)`,
                    ],
                    [
                      'Payment fee',
                      `${rupiah.format(data.payment_fee)} (${data.payment_fee_orders}/${data.paid_orders} orders)`,
                    ],
                    ['Refunded orders', number.format(data.refunded_orders)],
                    ['CM per paid order', rupiah.format(data.cm_per_order)],
                  ].map(([label, value]) => (
                    <div
                      key={label}
                      className='flex items-baseline justify-between gap-4 border-b border-border/60 pb-3 last:border-0 last:pb-0'
                    >
                      <dt className='text-sm text-muted-foreground'>{label}</dt>
                      <dd className='text-sm tabular-nums'>{value}</dd>
                    </div>
                  ))}
                </dl>
              </div>
            </section>

            <section>
              <div className='flex flex-wrap items-end justify-between gap-3'>
                <div>
                  <h2 className='text-base font-medium'>Shipping economics</h2>
                  <p className='mt-1 text-sm text-muted-foreground'>
                    Last 90 days. Net is what the customer paid minus the
                    courier cost. Red means the store lost money on delivery.
                  </p>
                </div>
                <div
                  className='inline-flex w-fit rounded-lg border border-border/80 p-0.5'
                  role='group'
                  aria-label='Shipping grouping'
                >
                  {(
                    [
                      ['courier', 'By courier'],
                      ['zone', 'By zone'],
                    ] as const
                  ).map(([value, label]) => (
                    <button
                      key={value}
                      type='button'
                      onClick={() => setShippingMode(value)}
                      aria-pressed={shippingMode === value}
                      className={cn(
                        'h-7 rounded-md px-2.5 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none',
                        shippingMode === value
                          ? 'bg-foreground text-background'
                          : 'text-muted-foreground hover:text-foreground'
                      )}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </div>
              <div className='mt-4'>
                <ShippingTable rows={shippingRows} mode={shippingMode} />
              </div>
            </section>

            <section>
              <div>
                <h2 className='text-base font-medium'>What sells</h2>
                <p className='mt-1 text-sm text-muted-foreground'>
                  Last 90 days by product and size, using the price and HPP
                  snapshotted on each order. Gross margin excludes shipping and
                  gateway fees, which are order-level.
                </p>
              </div>
              <div className='mt-4'>
                <ProductPerformanceTable products={products} />
              </div>
            </section>

            <section>
              <div>
                <h2 className='text-base font-medium'>Expected courier cost</h2>
                <p className='mt-1 text-sm text-muted-foreground'>
                  Shadow model by zone and weight. It suggests a subsidy cap; it
                  never changes checkout by itself.
                </p>
              </div>
              <div className='mt-4'>
                {allLowSample ? (
                  <div className='rounded-xl border border-border/70 p-5'>
                    <p className='text-sm font-medium'>Still collecting data</p>
                    <p className='mt-1 text-sm text-muted-foreground'>
                      Needs at least 5 fee-bearing orders per zone and weight
                      bucket before recommending a cap. Currently {feeOrders} of{' '}
                      {bucketOrders} paid orders have a courier fee.
                    </p>
                    <details className='mt-4'>
                      <summary className='cursor-pointer text-xs text-muted-foreground'>
                        Show current buckets
                      </summary>
                      <div className='mt-3'>
                        <CostTable rows={buckets} />
                      </div>
                    </details>
                  </div>
                ) : (
                  <CostTable rows={buckets} />
                )}
              </div>
            </section>

            <section>
              <div>
                <h2 className='text-base font-medium'>What to do next</h2>
                <p className='mt-1 text-sm text-muted-foreground'>
                  This is the loop the dashboard is for. Experiments only tune
                  an enabled policy; a kill switch always wins.
                </p>
              </div>
              <div className='mt-4 grid gap-3 md:grid-cols-3'>
                {[
                  {
                    step: '01',
                    title: 'Measure',
                    body: 'Read the chain and the CM bridge. Fix missing HPP or fees before acting.',
                    to: '/analytics',
                    cta: 'You are here',
                  },
                  {
                    step: '02',
                    title: 'Test a change',
                    body: 'Run a threshold or subsidy variant and read CM per visitor plus guardrails.',
                    to: '/experiments',
                    cta: 'Open experiments',
                  },
                  {
                    step: '03',
                    title: 'Apply',
                    body: 'Save the winning rule as a new version. Rollback and kill switch are one click.',
                    to: '/settings/shipping',
                    cta: 'Open shipping policy',
                  },
                ].map((item) => (
                  <div
                    key={item.step}
                    className='flex flex-col justify-between rounded-xl border border-border/70 p-5'
                  >
                    <div>
                      <p className='font-mono text-xs text-muted-foreground'>
                        {item.step}
                      </p>
                      <p className='mt-2 text-sm font-medium'>{item.title}</p>
                      <p className='mt-1 text-sm text-muted-foreground'>
                        {item.body}
                      </p>
                    </div>
                    {item.step === '01' ? (
                      <p className='mt-4 text-xs text-muted-foreground'>
                        {item.cta}
                      </p>
                    ) : (
                      <Button
                        asChild
                        size='sm'
                        variant='ghost'
                        className='mt-4 justify-start px-0'
                      >
                        <Link to={item.to}>
                          {item.cta}
                          <ArrowRight className='size-4' />
                        </Link>
                      </Button>
                    )}
                  </div>
                ))}
              </div>
            </section>

            <details className='rounded-xl border border-border/70 p-5'>
              <summary className='cursor-pointer text-sm font-medium'>
                Method and caveats
              </summary>
              <div className='mt-3 space-y-2 text-sm text-muted-foreground'>
                <p>
                  Browser events are pseudonymous sessions. Orders and paid
                  counts come from the database; event properties are never
                  trusted for money.
                </p>
                <p>
                  Missing provider fees use the customer-paid shipping as a
                  neutral placeholder and can overstate CM. Payment fees are
                  estimates from Settings, snapshotted at settlement.
                </p>
                <p>
                  Conversion only counts paid sessions that also emitted the
                  matching step event, so it cannot exceed 100%. Older orders
                  without a session are shown only in the order count.
                </p>
              </div>
            </details>
          </div>
        )}
      </Main>
    </>
  )
}
