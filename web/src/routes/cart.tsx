import { useEffect, useRef, useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import {
  ArrowLeft,
  Check,
  ImageIcon,
  Minus,
  Plus,
  ShoppingBag,
  Trash2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { OrderSummary } from '@/components/checkout/order-summary'
import { useCart } from '@/features/cart/cart-context'
import { toStockSnapshot } from '@/features/cart/cart-rules'
import {
  fetchCartProducts,
  fetchShippingPolicy,
  type Product,
  type ShippingPolicy,
} from '@/lib/api'
import { analyticsSessionID } from '@/lib/analytics'
import { formatRupiah } from '@/lib/format'

export const Route = createFileRoute('/cart')({ component: CartPage })

function CartPage() {
  const { items, subtotal, count, setQty, remove, syncStock } = useCart()
  const stockNoticeShown = useRef(false)
  const [shippingPolicy, setShippingPolicy] = useState<ShippingPolicy | null>(null)
  const [catalog, setCatalog] = useState<Map<number, Product>>(new Map())
  const [catalogLoaded, setCatalogLoaded] = useState(false)
  const requiredCategories = shippingPolicy?.category_ids ?? []
  const excludedCategories = shippingPolicy?.exclude_category_ids ?? []
  const shippingRestricted = Boolean(
    shippingPolicy &&
      ((shippingPolicy.zone_prefixes?.length ?? 0) > 0 ||
        (shippingPolicy.max_weight_gram ?? 0) > 0 ||
        requiredCategories.length > 0 ||
        excludedCategories.length > 0)
  )
  // The server decides the real subsidy; this mirrors the category part so the
  // cart does not promise a discount the checkout will not honour.
  const cartCategoryIDs = new Set<number>()
  for (const item of items) {
    for (const category of catalog.get(item.product_id)?.categories ?? []) {
      cartCategoryIDs.add(category.id)
    }
  }
  const categoryEligible =
    (requiredCategories.length === 0 ||
      requiredCategories.some((id) => cartCategoryIDs.has(id))) &&
    !excludedCategories.some((id) => cartCategoryIDs.has(id))
  const qualifiesForSubsidy =
    subtotal >= (shippingPolicy?.threshold ?? 0) && categoryEligible

  useEffect(() => {
    // An empty cart shows no progress bar, so it must not count as an
    // experiment exposure.
    if (items.length === 0) return
    let cancelled = false
    fetchShippingPolicy(analyticsSessionID())
      .then((policy) => {
        if (!cancelled) setShippingPolicy(policy)
      })
      .catch(() => {
        // The progress bar is a convenience; checkout still enforces the rule.
      })
    return () => {
      cancelled = true
    }
  }, [items.length])

  // Refresh the stock snapshots so a bag saved yesterday cannot still offer
  // units that sold out or were hidden in the meantime.
  useEffect(() => {
    let cancelled = false

    function refresh() {
      fetchCartProducts()
        .then((products) => {
          if (cancelled) return
          setCatalog(new Map(products.map((product) => [product.id, product])))
          setCatalogLoaded(true)
          const result = syncStock(products.map(toStockSnapshot))
          if (stockNoticeShown.current) return
          if (result.needsSize > 0) {
            stockNoticeShown.current = true
            toast.info(
              `${result.needsSize} ${result.needsSize === 1 ? 'item needs' : 'items need'} a size again — add it from the product page`
            )
          } else if (result.removed > 0) {
            stockNoticeShown.current = true
            toast.info(
              `${result.removed} ${result.removed === 1 ? 'item' : 'items'} in your bag ${result.removed === 1 ? 'is' : 'are'} no longer available and ${result.removed === 1 ? 'was' : 'were'} removed`
            )
          } else if (result.adjusted > 0) {
            stockNoticeShown.current = true
            toast.info('Some quantities were reduced to the available stock')
          } else if (result.repriced > 0) {
            stockNoticeShown.current = true
            toast.info('Prices were updated to the current catalogue')
          }
        })
        .catch(() => {
          // Keep the last snapshot; checkout and the server validate again.
        })
    }

    refresh()
    // The cart stays open while the admin edits products. Re-checking on focus
    // surfaces a new price or a removed product before the customer pays.
    const onFocus = () => {
      stockNoticeShown.current = false
      refresh()
    }
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        stockNoticeShown.current = false
        refresh()
      }
    }
    window.addEventListener('focus', onFocus)
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      cancelled = true
      window.removeEventListener('focus', onFocus)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [syncStock])

  if (items.length === 0) {
    return (
      <main className='mx-auto max-w-3xl px-4 py-24 text-center'>
        <div className='bg-muted mx-auto grid size-14 place-items-center rounded-2xl'>
          <ShoppingBag className='text-muted-foreground size-6' />
        </div>
        <h1 className='mt-6 text-2xl font-semibold'>Your cart is empty</h1>
        <p className='text-muted-foreground mt-2 text-sm'>
          Add a product to get started.
        </p>
        <Button className='mt-6' asChild>
          <Link to='/'>Browse catalog</Link>
        </Button>
      </main>
    )
  }

  return (
    <main className='mx-auto max-w-6xl px-4 py-10 lg:py-14'>
      <div>
        <Link
          to='/'
          className='text-muted-foreground hover:text-foreground inline-flex items-center gap-1.5 text-sm transition-colors'
        >
          <ArrowLeft className='size-4' />
          Continue shopping
        </Link>
        <h1 className='mt-4 text-3xl font-semibold tracking-tight sm:text-4xl'>
          Your cart
        </h1>
        <p className='text-muted-foreground mt-1.5 text-sm'>
          {count} {count === 1 ? 'item' : 'items'} ready for checkout.
        </p>
      </div>

      {shippingPolicy?.enabled && shippingPolicy.threshold > 0 && catalogLoaded ? (
        <div className='bg-muted/30 mt-6 rounded-2xl border p-4 sm:p-5'>
          {qualifiesForSubsidy ? (
            <>
              <div className='flex items-start gap-3'>
                <span className='mt-0.5 grid size-5 shrink-0 place-items-center rounded-full bg-emerald-600 text-white'>
                  <Check className='size-3.5' />
                </span>
                <div>
                  <p className='text-sm font-medium'>
                    Shipping subsidy active
                  </p>
                  <p className='text-muted-foreground mt-1 text-sm'>
                    Up to {formatRupiah(shippingPolicy.max_subsidy)} off the
                    cheapest courier.
                  </p>
                  {shippingRestricted ? (
                    <p className='text-muted-foreground mt-0.5 text-[11px] sm:text-xs'>
                      Selected destinations and weights.
                    </p>
                  ) : null}
                </div>
              </div>
              <div className='bg-border mt-3 h-2 overflow-hidden rounded-full'>
                <div className='h-full w-full rounded-full bg-emerald-600' />
              </div>
            </>
          ) : subtotal >= shippingPolicy.threshold ? (
            <>
              <div className='flex items-start gap-3'>
                <span className='bg-muted text-muted-foreground mt-0.5 grid size-5 shrink-0 place-items-center rounded-full'>
                  <X className='size-3.5' />
                </span>
                <div>
                  <p className='text-sm font-medium'>
                    This cart isn't eligible for the shipping subsidy
                  </p>
                  <p className='text-muted-foreground mt-1 text-sm'>
                    The promotion only applies to selected categories and
                    destinations. You still get the cheapest courier available.
                  </p>
                </div>
              </div>
            </>
          ) : (
            <>
              <div className='flex items-baseline justify-between gap-4 text-sm'>
                <span>
                  <span className='font-semibold'>
                    {formatRupiah(shippingPolicy.threshold - subtotal)}
                  </span>{' '}
                  more for up to{' '}
                  {formatRupiah(shippingPolicy.max_subsidy)} off shipping
                </span>
                <span className='text-muted-foreground hidden text-xs sm:inline'>
                  {formatRupiah(subtotal)} /{' '}
                  {formatRupiah(shippingPolicy.threshold)}
                </span>
              </div>
              {shippingRestricted ? (
                <p className='text-muted-foreground mt-2 text-[11px] sm:text-xs'>
                  Cheapest courier · selected destinations and weights
                </p>
              ) : null}
              <div className='bg-border mt-3 h-2 overflow-hidden rounded-full'>
                <div
                  className='bg-foreground h-full rounded-full transition-[width]'
                  style={{
                    width: `${Math.min(
                      100,
                      (subtotal / shippingPolicy.threshold) * 100
                    )}%`,
                  }}
                />
              </div>
            </>
          )}
        </div>
      ) : null}

      <div className='mt-8 grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_380px] lg:gap-8'>
        <div className='overflow-hidden rounded-2xl border bg-card shadow-xs'>
          <ul className='divide-y'>
            {items.map((item) => (
              <li
                key={`${item.product_id}:${item.variant_id ?? 0}`}
                className='flex gap-4 p-4 sm:gap-5 sm:p-5'
              >
                <Link
                  to='/product/$productId'
                  params={{ productId: String(item.product_id) }}
                  className='bg-muted grid aspect-[2/3] w-16 shrink-0 place-items-center overflow-hidden rounded-xl border sm:w-20'
                >
                  {item.image ? (
                    <img
                      src={item.image}
                      alt={item.name}
                      className='h-full w-full object-cover'
                    />
                  ) : (
                    <ImageIcon className='text-muted-foreground size-5' />
                  )}
                </Link>

                <div className='flex min-w-0 flex-1 flex-col gap-3'>
                  <div className='flex items-start justify-between gap-3'>
                    <div className='min-w-0'>
                      <Link
                        to='/product/$productId'
                        params={{ productId: String(item.product_id) }}
                        className='truncate text-sm font-medium hover:underline sm:text-base'
                      >
                        {item.name}
                      </Link>
                      {item.variant_name ? (
                        <p className='text-muted-foreground mt-0.5 text-[10px] tracking-[0.14em] uppercase'>
                          {item.variant_name}
                        </p>
                      ) : null}
                      <p className='text-muted-foreground mt-0.5 text-xs tabular-nums'>
                        {formatRupiah(item.price)} each
                      </p>
                      {item.stock <= 5 && (
                        <p className='text-muted-foreground mt-1 text-xs'>
                          {item.qty >= item.stock
                            ? `Only ${item.stock} available`
                            : `${item.stock} in stock`}
                        </p>
                      )}
                    </div>
                    <Button
                      variant='ghost'
                      size='icon'
                      className='text-muted-foreground hover:text-destructive -mt-1 -me-1'
                      aria-label={`Remove ${item.name}`}
                      onClick={() => remove(item.product_id, item.variant_id ?? 0)}
                    >
                      <Trash2 className='size-4' />
                    </Button>
                  </div>

                  <div className='mt-auto flex items-center justify-between gap-3'>
                    <div className='flex items-center rounded-lg border'>
                      <Button
                        variant='ghost'
                        size='icon'
                        className='size-9 rounded-e-none'
                        aria-label={`Decrease quantity of ${item.name}`}
                        disabled={item.qty <= 1}
                        onClick={() =>
                          setQty(
                            item.product_id,
                            item.variant_id ?? 0,
                            item.qty - 1
                          )
                        }
                      >
                        <Minus className='size-4' />
                      </Button>
                      <span className='w-9 text-center text-sm tabular-nums'>
                        {item.qty}
                      </span>
                      <Button
                        variant='ghost'
                        size='icon'
                        className='size-9 rounded-s-none'
                        aria-label={`Increase quantity of ${item.name}`}
                        disabled={item.qty >= item.stock}
                        onClick={() =>
                          setQty(
                            item.product_id,
                            item.variant_id ?? 0,
                            item.qty + 1
                          )
                        }
                      >
                        <Plus className='size-4' />
                      </Button>
                    </div>

                    <span className='text-sm font-semibold tabular-nums sm:text-base'>
                      {formatRupiah(item.price * item.qty)}
                    </span>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        </div>

        <div className='space-y-3 lg:sticky lg:top-24'>
          <OrderSummary
            items={items.map((item) => ({
              key: `${item.product_id}:${item.variant_id ?? 0}`,
              name: item.name,
              price: item.price,
              qty: item.qty,
              image: item.image,
            }))}
            subtotal={subtotal}
            shipping={null}
            shippingNote='calculated at checkout'
            total={subtotal}
            footer={
              <Button className='h-11 w-full' asChild>
                <Link to='/checkout'>Proceed to checkout</Link>
              </Button>
            }
          />
          <Button variant='outline' className='w-full' asChild>
            <Link to='/'>Continue shopping</Link>
          </Button>
          <p className='text-muted-foreground text-center text-xs'>
            Shipping is calculated at checkout based on your postal code.
          </p>
        </div>
      </div>
    </main>
  )
}
