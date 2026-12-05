import { useEffect, useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { ArrowUpRight, ImageIcon, Plus } from 'lucide-react'
import { toast } from 'sonner'
import { Skeleton } from '@/components/ui/skeleton'
import { useCart } from '@/features/cart/cart-context'
import { fetchCategories, fetchProducts, type Category, type Product } from '@/lib/api'
import { formatRupiah } from '@/lib/format'

export const Route = createFileRoute('/shop')({
  validateSearch: (
    search: Record<string, unknown>
  ): { category?: string } => ({
    category: typeof search.category === 'string' ? search.category : undefined,
  }),
  component: Shop,
})

function Shop() {
  const navigate = useNavigate()
  const { category: activeCategory } = Route.useSearch()
  const [products, setProducts] = useState<Product[]>([])
  const [categories, setCategories] = useState<Category[]>([])
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    Promise.all([fetchProducts(), fetchCategories()])
      .then(([nextProducts, nextCategories]) => {
        setProducts(nextProducts)
        setCategories(nextCategories)
      })
      .catch((error: unknown) =>
        toast.error(error instanceof Error ? error.message : 'Failed to load products')
      )
      .finally(() => setLoading(false))
  }, [])

  const visibleProducts = activeCategory
    ? products.filter((product) =>
        product.categories?.some((category) => category.slug === activeCategory)
      )
    : products

  return (
    <main className='mx-auto max-w-6xl px-4 pt-10 pb-20 sm:pt-14'>
      <div className='animate-in fade-in slide-in-from-bottom-4 flex items-end justify-between gap-6 border-b pb-6 duration-700'>
        <div>
          <p className='text-muted-foreground flex items-center gap-2 text-[9px] tracking-[0.18em] uppercase'>
            <span className='bg-brand size-1.5 rounded-full' />
            Shop — Vol. 01
          </p>
          <h1 className='mt-3 font-editorial text-5xl uppercase sm:text-6xl'>
            Drop 01
          </h1>
        </div>

        <div className='shrink-0 text-right'>
          <p className='text-muted-foreground text-[9px] tracking-[0.18em] uppercase'>
            After Hours
          </p>
          <p className='text-muted-foreground mt-1 text-[9px] tracking-[0.18em] uppercase'>
            {loading ? '—' : `${visibleProducts.length} pieces`}
          </p>
        </div>
      </div>

      {categories.length > 0 ? (
        <div className='mt-6 flex flex-wrap gap-2'>
          {[{ id: 0, name: 'All', slug: '' }, ...categories].map((category) => {
            const active = activeCategory === category.slug
            return (
              <button
                key={category.slug || 'all'}
                type='button'
                onClick={() =>
                  void navigate({
                    to: '/shop',
                    search: { category: category.slug || undefined },
                  })
                }
                className={
                  active
                    ? 'bg-foreground text-background rounded-full px-3 py-1.5 text-[10px] tracking-[0.14em] uppercase'
                    : 'border-border text-muted-foreground hover:text-foreground rounded-full border px-3 py-1.5 text-[10px] tracking-[0.14em] uppercase transition-colors'
                }
              >
                {category.name}
              </button>
            )
          })}
        </div>
      ) : null}

      <div className='mt-12 grid gap-x-8 gap-y-16 sm:grid-cols-2'>
        {loading &&
          Array.from({ length: 2 }).map((_, index) => (
            <div key={index}>
              <Skeleton className='aspect-[2/3] w-full rounded-none' />
              <div className='mt-4 flex items-start justify-between gap-4 border-t pt-3'>
                <div className='space-y-2'>
                  <Skeleton className='h-6 w-40' />
                  <Skeleton className='h-3 w-16' />
                </div>
                <Skeleton className='size-10 rounded-full' />
              </div>
            </div>
          ))}

        {!loading &&
          visibleProducts.map((product, index) => (
            <ProductPlate
              key={product.id}
              product={product}
              index={index}
            />
          ))}
      </div>

      {!loading && visibleProducts.length === 0 && (
        <p className='text-muted-foreground py-20 text-center font-editorial text-2xl uppercase'>
          No pieces yet
        </p>
      )}
    </main>
  )
}

function ProductPlate({
  product,
  index,
}: {
  product: Product
  index: number
}) {
  const { add, items } = useCart()
  const hasVariants = Boolean(product.variants?.length)
  const soldOut = product.stock <= 0
  const [primary, secondary] = product.images ?? []
  const inCart = items.find((item) => item.product_id === product.id)?.qty ?? 0
  const available = Math.max(product.stock - inCart, 0)
  const atMaximum = !soldOut && available === 0

  function handleAdd() {
    if (available === 0) {
      toast.info(
        `${product.name} is already at the maximum available in your bag`
      )
      return
    }

    const result = add(
      {
        product_id: product.id,
        name: product.name,
        price: product.price,
        weight_gram: product.weight_gram,
        image: primary,
        stock: product.stock,
      },
      1
    )

    if (result.added === 0) {
      toast.info(`${product.name} is already at the maximum available`)
      return
    }
    toast.success(`${product.name} added to bag`)
  }

  return (
    <article
      className={
        index === 1
          ? 'group animate-in fade-in slide-in-from-bottom-4 delay-150 duration-700'
          : 'group animate-in fade-in slide-in-from-bottom-4 duration-700'
      }
    >
      <Link
        to='/product/$productId'
        params={{ productId: String(product.id) }}
        className='bg-muted border-foreground/10 relative block aspect-[2/3] overflow-hidden border'
      >
        {primary ? (
          <>
            <img
              src={primary}
              alt={product.name}
              className='absolute inset-0 h-full w-full object-cover transition-opacity duration-500 group-hover:opacity-0'
            />
            {secondary ? (
              <img
                src={secondary}
                alt=''
                className='absolute inset-0 h-full w-full object-cover opacity-0 transition-opacity duration-500 group-hover:opacity-100'
              />
            ) : null}
          </>
        ) : (
          <div className='grid h-full place-items-center'>
            <ImageIcon className='text-muted-foreground size-8' />
          </div>
        )}

        <span className='bg-background/85 text-foreground absolute top-3 left-3 px-2 py-1 text-[9px] tracking-[0.16em] tabular-nums uppercase backdrop-blur'>
          {String(index + 1).padStart(2, '0')}
        </span>

        {soldOut && (
          <span className='bg-foreground text-background absolute top-3 right-3 px-2 py-1 text-[9px] tracking-[0.16em] uppercase'>
            Sold out
          </span>
        )}
      </Link>

      <div className='mt-4 flex items-start justify-between gap-4 border-t pt-3'>
        <div className='min-w-0'>
          <Link
            to='/product/$productId'
            params={{ productId: String(product.id) }}
            className='font-editorial text-2xl uppercase hover:underline'
          >
            {product.name}
          </Link>
          <p className='text-muted-foreground mt-1 text-[10px] tracking-[0.14em] tabular-nums uppercase'>
            {hasVariants ? 'From ' : ''}
            {formatRupiah(product.price)}
          </p>
        </div>

        {hasVariants ? (
          <Link
            to='/product/$productId'
            params={{ productId: String(product.id) }}
            aria-label={`Choose a size for ${product.name}`}
            className='bg-foreground text-background hover:bg-brand grid size-10 shrink-0 place-items-center rounded-full transition-colors'
          >
            <ArrowUpRight className='size-4' />
          </Link>
        ) : (
          <button
            type='button'
            aria-label={`Add ${product.name} to bag`}
            disabled={soldOut || atMaximum}
            onClick={handleAdd}
            className='bg-foreground text-background hover:bg-brand grid size-10 shrink-0 place-items-center rounded-full transition-colors disabled:cursor-not-allowed disabled:opacity-40'
          >
            <Plus className='size-4' />
          </button>
        )}
      </div>
    </article>
  )
}
