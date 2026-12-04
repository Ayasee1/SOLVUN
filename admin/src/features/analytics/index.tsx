import { useQuery } from '@tanstack/react-query'
import { queryWithToast } from '@/lib/query'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfigDrawer } from '@/components/config-drawer'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { fetchAnalytics } from './api'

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

export function Analytics() {
  const query = useQuery({
    queryKey: ['analytics', 30],
    queryFn: () => queryWithToast(() => fetchAnalytics(30)),
    retry: false,
  })
  const data = query.data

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
              />
            </div>

            <div className='grid gap-4 sm:grid-cols-2 xl:grid-cols-4'>
              <Stat label='Revenue' value={rupiah.format(data.revenue)} />
              <Stat label='AOV' value={rupiah.format(data.aov)} />
              <Stat label='COGS' value={rupiah.format(data.cogs)} />
              <Stat
                label='Contribution margin'
                value={rupiah.format(data.cm)}
                hint={`${rupiah.format(data.cm_per_order)} per paid order`}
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
              />
              <Stat
                label='Provider fee recorded'
                value={rupiah.format(data.provider_fee)}
              />
              <Stat
                label='Provider fee difference'
                value={rupiah.format(data.fee_difference)}
              />
              <Stat label='Refunds' value={rupiah.format(data.refunds)} />
            </div>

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
                  Payment-gateway fees are not stored yet, so real CM will be
                  slightly lower.
                </p>
              </CardContent>
            </Card>
          </div>
        )}
      </Main>
    </>
  )
}
