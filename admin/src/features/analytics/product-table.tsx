import { Fragment } from 'react'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import type { ProductPerformance } from './api'

const rupiah = new Intl.NumberFormat('id-ID', {
  style: 'currency',
  currency: 'IDR',
  maximumFractionDigits: 0,
})

const number = new Intl.NumberFormat('id-ID')

function coverage(product: ProductPerformance) {
  return `${product.priced_lines}/${product.paid_lines}`
}

// ProductPerformanceTable answers "which product and which size actually
// sells". Gross margin is revenue minus HPP only; shipping and gateway fees are
// order-level costs and deliberately not allocated per line.
export function ProductPerformanceTable({
  products,
}: {
  products: ProductPerformance[]
}) {
  if (products.length === 0) {
    return (
      <div className='rounded-xl border border-border/70 p-5'>
        <p className='text-sm font-medium'>No paid orders in this window</p>
        <p className='mt-1 text-sm text-muted-foreground'>
          Once an order is paid, its product and size snapshots appear here.
        </p>
      </div>
    )
  }

  return (
    <div className='overflow-hidden rounded-xl border border-border/70'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Product / size</TableHead>
            <TableHead className='text-right'>Units</TableHead>
            <TableHead className='text-right'>Revenue</TableHead>
            <TableHead className='text-right'>HPP</TableHead>
            <TableHead className='text-right'>Gross margin</TableHead>
            <TableHead className='text-right'>Orders</TableHead>
            <TableHead className='text-right'>HPP lines</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {products.map((product) => {
            const missingCost = product.priced_lines < product.paid_lines
            // A product without sizes carries one line with no variant id.
            // Showing a "No size" sub-row would just repeat the product row;
            // keep the sub-row only when it explains legacy untagged history
            // next to real sizes.
            const sizeRows =
              product.variants.length === 1 &&
              product.variants[0].variant_id === 0
                ? []
                : product.variants
            return (
              <Fragment key={product.product_id}>
                <TableRow>
                  <TableCell className='font-medium'>
                    {product.name || `Product #${product.product_id}`}
                  </TableCell>
                  <TableCell className='text-right tabular-nums'>
                    {number.format(product.units)}
                  </TableCell>
                  <TableCell className='text-right tabular-nums'>
                    {rupiah.format(product.revenue)}
                  </TableCell>
                  <TableCell className='text-right tabular-nums'>
                    {rupiah.format(product.cogs)}
                  </TableCell>
                  <TableCell className='text-right tabular-nums'>
                    {rupiah.format(product.gross_margin)}
                  </TableCell>
                  <TableCell className='text-right tabular-nums'>
                    {number.format(product.orders)}
                  </TableCell>
                  <TableCell className='text-right'>
                    <Badge variant={missingCost ? 'outline' : 'secondary'}>
                      {coverage(product)}
                    </Badge>
                  </TableCell>
                </TableRow>
                {sizeRows.map((variant) => (
                  <TableRow
                    key={`variant-${variant.variant_id}`}
                    className='bg-muted/30'
                  >
                    <TableCell className='pl-8 text-sm text-muted-foreground'>
                      {variant.variant_name || 'No size'}
                    </TableCell>
                    <TableCell className='text-right text-sm tabular-nums'>
                      {number.format(variant.units)}
                    </TableCell>
                    <TableCell className='text-right text-sm tabular-nums'>
                      {rupiah.format(variant.revenue)}
                    </TableCell>
                    <TableCell className='text-right text-sm tabular-nums'>
                      {rupiah.format(variant.cogs)}
                    </TableCell>
                    <TableCell className='text-right text-sm tabular-nums'>
                      {rupiah.format(variant.gross_margin)}
                    </TableCell>
                    <TableCell className='text-right text-sm tabular-nums'>
                      {number.format(variant.orders)}
                    </TableCell>
                    <TableCell className='text-right text-xs text-muted-foreground tabular-nums'>
                      {variant.priced_lines}/{variant.paid_lines}
                    </TableCell>
                  </TableRow>
                ))}
              </Fragment>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
