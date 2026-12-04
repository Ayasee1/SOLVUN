import { useQuery } from '@tanstack/react-query'
import { queryWithToast } from '@/lib/query'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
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
  fetchShippingCostModel,
  fetchShippingEconomics,
  type ShippingBreakdown,
  type ShippingCostBucket,
} from './api'

const rupiah = new Intl.NumberFormat('id-ID', {
  style: 'currency',
  currency: 'IDR',
  maximumFractionDigits: 0,
})

function Stat({
  label,
  value,
  hint,
}: {
  label: string
  value: string | number
  hint?: string
}) {
  return (
    <Card>
      <CardContent className='space-y-1 p-5'>
        <p className='text-xs text-muted-foreground'>{label}</p>
        <p className='text-2xl font-semibold tabular-nums'>{value}</p>
        {hint ? <p className='text-xs text-muted-foreground'>{hint}</p> : null}
      </CardContent>
    </Card>
  )
}

function BreakdownTable({
  title,
  description,
  rows,
}: {
  title: string
  description: string
  rows: ShippingBreakdown[]
}) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent>
        {rows.length === 0 ? (
          <p className='text-sm text-muted-foreground'>No paid orders yet.</p>
        ) : (
          <div className='overflow-hidden rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Key</TableHead>
                  <TableHead className='text-right'>Paid</TableHead>
                  <TableHead className='text-right'>Charged</TableHead>
                  <TableHead className='text-right'>Subsidy</TableHead>
                  <TableHead className='text-right'>Provider fee</TableHead>
                  <TableHead className='text-right'>Net shipping</TableHead>
                  <TableHead className='text-right'>Fee known</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={row.key}>
                    <TableCell className='font-mono text-xs'>
                      {row.key}
                    </TableCell>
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
                      {rupiah.format(row.provider_fee)}
                    </TableCell>
                    <TableCell
                      className={
                        row.net_shipping < 0
                          ? 'text-right text-red-600 tabular-nums'
                          : 'text-right tabular-nums'
                      }
                    >
                      {rupiah.format(row.net_shipping)}
                    </TableCell>
                    <TableCell className='text-right tabular-nums'>
                      {row.fee_orders}/{row.paid}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function CostModelTable({ rows }: { rows: ShippingCostBucket[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Expected shipping cost (shadow)</CardTitle>
        <CardDescription>
          Last 365 days, paid orders with a recorded Biteship fee. Robust
          p50/p90 by zone and weight band. Suggested cap keeps the p50 charged
          shipping above the p90 provider cost; it is never applied
          automatically.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {rows.length === 0 ? (
          <p className='text-sm text-muted-foreground'>
            No orders with a recorded provider fee yet.
          </p>
        ) : (
          <div className='overflow-hidden rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Zone</TableHead>
                  <TableHead>Weight</TableHead>
                  <TableHead className='text-right'>Fee / orders</TableHead>
                  <TableHead className='text-right'>Cost p50</TableHead>
                  <TableHead className='text-right'>Cost p90</TableHead>
                  <TableHead className='text-right'>Charged p50</TableHead>
                  <TableHead className='text-right'>Subsidy p50</TableHead>
                  <TableHead className='text-right'>Net p50</TableHead>
                  <TableHead className='text-right'>Suggested cap</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={`${row.zone}-${row.weight_bucket}`}>
                    <TableCell className='font-mono text-xs'>
                      {row.zone}
                    </TableCell>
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
                      {rupiah.format(row.subsidy_p50)}
                    </TableCell>
                    <TableCell
                      className={
                        row.fee_orders > 0 && row.net_p50 < 0
                          ? 'text-right text-red-600 tabular-nums'
                          : 'text-right tabular-nums'
                      }
                    >
                      {row.fee_orders > 0 ? rupiah.format(row.net_p50) : '—'}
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
        )}
      </CardContent>
    </Card>
  )
}

export function Analytics() {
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
  const data = query.data
  const shipping = shippingQuery.data
  const model = modelQuery.data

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
          <h1 className='text-2xl font-bold tracking-tight'>Insights</h1>
          <p className='text-sm text-muted-foreground'>
            Last 30 days. CM is before payment-gateway fees.
          </p>
        </div>

        {query.isLoading ? (
          <p className='mt-6 text-sm text-muted-foreground'>Loading...</p>
        ) : !data ? (
          <p className='mt-6 text-sm text-muted-foreground'>
            Could not load analytics.
          </p>
        ) : (
          <div className='mt-6 space-y-6'>
            <div className='grid gap-4 sm:grid-cols-2 xl:grid-cols-4'>
              <Stat label='Sessions: product view' value={data.funnel.views} />
              <Stat
                label='Sessions: add to cart'
                value={data.funnel.add_to_cart}
              />
              <Stat
                label='Sessions: checkout started'
                value={data.funnel.checkout_started}
              />
              <Stat
                label='Orders / paid'
                value={`${data.funnel.orders} / ${data.funnel.paid}`}
                hint={`${data.paid_sessions} paid sessions`}
              />
              <Stat label='View → paid' value={`${data.view_to_paid_pct}%`} />
              <Stat
                label='Checkout → paid'
                value={`${data.checkout_to_paid_pct}%`}
              />
            </div>

            <div className='grid gap-4 sm:grid-cols-2 xl:grid-cols-4'>
              <Stat label='Revenue' value={rupiah.format(data.revenue)} />
              <Stat label='AOV' value={rupiah.format(data.aov)} />
              <Stat label='COGS' value={rupiah.format(data.cogs)} />
              <Stat
                label='Contribution margin'
                value={rupiah.format(data.cm)}
                hint={
                  data.cm_provisional
                    ? 'Provisional: provider fee or HPP is missing'
                    : `${rupiah.format(data.cm_per_order)} per paid order`
                }
              />
              <Stat
                label='Units sold'
                value={data.units}
                hint={`${data.units_per_order} per paid order`}
              />
            </div>

            <div className='grid gap-4 sm:grid-cols-2 xl:grid-cols-4'>
              <Stat
                label='Shipping paid by customers'
                value={rupiah.format(data.shipping_cost)}
              />
              <Stat
                label='Shipping subsidy'
                value={rupiah.format(data.subsidy)}
                hint={`${data.subsidy_pct}% of revenue`}
              />
              <Stat
                label='Provider fee recorded'
                value={rupiah.format(data.provider_fee)}
              />
              <Stat
                label='Provider fee difference'
                value={rupiah.format(data.fee_difference)}
              />
              <Stat
                label='Refunds'
                value={rupiah.format(data.refunds)}
                hint={`${data.refunded_orders} refunded orders`}
              />
              <Stat
                label='Payment gateway fee'
                value={rupiah.format(data.payment_fee)}
                hint={`${data.payment_fee_orders} of ${data.paid_orders} paid orders have a fee`}
              />
            </div>

            {data.cm_provisional ? (
              <Card className='border-amber-500/50'>
                <CardHeader>
                  <CardTitle>CM is provisional</CardTitle>
                  <CardDescription>
                    HPP covers {data.priced_lines}/{data.paid_lines} paid lines
                    and provider cost is known for {data.provider_fee_orders}/
                    {data.paid_orders} paid orders. Missing provider fees use
                    the shipping the customer paid as a neutral placeholder,
                    which can still overstate CM; do not use this for a policy
                    decision yet.
                  </CardDescription>
                </CardHeader>
              </Card>
            ) : null}

            <BreakdownTable
              title='Shipping economics by courier'
              description='Last 90 days, paid orders. Net shipping is what the customer paid minus the provider cost. Negative is a loss; fee known shows how many orders have a recorded Biteship fee.'
              rows={shipping?.by_courier ?? []}
            />
            <BreakdownTable
              title='Shipping economics by zone'
              description='Grouped by the first two digits of the destination postal code. Use this to decide which zones need a tighter subsidy cap.'
              rows={shipping?.by_zone ?? []}
            />
            <CostModelTable rows={model?.buckets ?? []} />

            <Card>
              <CardHeader>
                <CardTitle>How to read this</CardTitle>
                <CardDescription>
                  Browser events are pseudonymous sessions. Orders and paid
                  counts come from the database.
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-2 text-sm text-muted-foreground'>
                <p>
                  If provider fees are missing, CM uses the shipping the
                  customer paid as the cost basis for that order, so the number
                  is conservative rather than optimistic. Refunds on paid orders
                  are subtracted; fully refunded orders leave revenue.
                </p>
                <p>
                  Gateway fees are an estimate from the fee schedule in Settings
                  → Payment fees, snapshotted when the order was paid. If a
                  method is not configured its fee is zero and CM is overstated;
                  the “paid orders have a fee” hint shows the coverage.
                </p>
              </CardContent>
            </Card>
          </div>
        )}
      </Main>
    </>
  )
}
