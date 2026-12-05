import { useEffect, useMemo, useState } from 'react'
import { Plus, Tags, Trash2 } from 'lucide-react'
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
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfigDrawer } from '@/components/config-drawer'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import {
  createCategory,
  deleteCategory,
  fetchCategories,
  fetchProducts,
  setCategoryProducts,
} from '@/features/products/api'
import type { Category, Product } from '@/features/products/data/schema'

export function Categories() {
  const [categories, setCategories] = useState<Category[]>([])
  const [products, setProducts] = useState<Product[]>([])
  const [selected, setSelected] = useState<Category | null>(null)
  const [selectedProducts, setSelectedProducts] = useState<number[]>([])
  const [productFilter, setProductFilter] = useState('')
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [sortOrder, setSortOrder] = useState('0')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  function selectCategory(category: Category, source = products) {
    setSelected(category)
    setSelectedProducts(
      source
        .filter((product) =>
          product.categories?.some((item) => item.id === category.id)
        )
        .map((product) => product.id)
    )
  }

  async function load() {
    const [nextCategories, nextProducts] = await Promise.all([
      fetchCategories(),
      fetchProducts(),
    ])
    setCategories(nextCategories)
    setProducts(nextProducts)
    const fresh = selected
      ? (nextCategories.find((item) => item.id === selected.id) ?? null)
      : null
    if (fresh) {
      selectCategory(fresh, nextProducts)
    } else if (selected) {
      setSelected(null)
      setSelectedProducts([])
    }
  }

  useEffect(() => {
    let active = true
    async function initial() {
      try {
        const [nextCategories, nextProducts] = await Promise.all([
          fetchCategories(),
          fetchProducts(),
        ])
        if (!active) return
        setCategories(nextCategories)
        setProducts(nextProducts)
      } catch (error) {
        if (active) {
          toast.error(error instanceof Error ? error.message : 'Failed to load')
        }
      } finally {
        if (active) setLoading(false)
      }
    }
    void initial()
    return () => {
      active = false
    }
  }, [])

  const visibleProducts = useMemo(() => {
    const needle = productFilter.trim().toLowerCase()
    if (!needle) return products
    return products.filter((product) =>
      product.name.toLowerCase().includes(needle)
    )
  }, [products, productFilter])

  async function create() {
    if (!name.trim()) {
      toast.error('Name is required')
      return
    }
    const order = Number(sortOrder)
    if (!Number.isInteger(order) || order < 0) {
      toast.error('Sort order must be a non-negative whole number')
      return
    }
    setSaving(true)
    try {
      const created = await createCategory({
        name: name.trim(),
        slug: slug.trim(),
        sort_order: order,
      })
      setName('')
      setSlug('')
      setSortOrder('0')
      await load()
      selectCategory(created, products)
      toast.success('Category created')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to create')
    } finally {
      setSaving(false)
    }
  }

  async function remove(category: Category) {
    if (
      !window.confirm(
        `Delete ${category.name}? Products stay, only the tag is removed.`
      )
    ) {
      return
    }
    try {
      await deleteCategory(category.id)
      if (selected?.id === category.id) {
        setSelected(null)
        setSelectedProducts([])
      }
      await load()
      toast.success('Category deleted')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to delete')
    }
  }

  async function saveAssignment() {
    if (!selected) return
    setSaving(true)
    try {
      await setCategoryProducts(selected.id, selectedProducts)
      await load()
      toast.success(`${selected.name} updated`)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Failed to save')
    } finally {
      setSaving(false)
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
            <Tags className='size-6' />
            Categories
          </h1>
          <p className='text-sm text-muted-foreground'>
            A product can sit in more than one category. Use the filter on the
            storefront, and assign products here.
          </p>
        </div>

        <div className='mt-6 grid gap-4 lg:grid-cols-[1fr_1.4fr]'>
          <Card>
            <CardHeader>
              <CardTitle>New category</CardTitle>
              <CardDescription>
                Slug is optional; it is generated from the name if empty.
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-3'>
              <div className='grid gap-2'>
                <Label htmlFor='category-name'>Name</Label>
                <Input
                  id='category-name'
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder='Parfum'
                />
              </div>
              <div className='grid gap-2'>
                <Label htmlFor='category-slug'>Slug</Label>
                <Input
                  id='category-slug'
                  value={slug}
                  onChange={(event) => setSlug(event.target.value)}
                  placeholder='parfum'
                />
              </div>
              <div className='grid gap-2'>
                <Label htmlFor='category-order'>Sort order</Label>
                <Input
                  id='category-order'
                  inputMode='numeric'
                  value={sortOrder}
                  onChange={(event) => setSortOrder(event.target.value)}
                />
              </div>
              <Button onClick={() => void create()} disabled={saving}>
                <Plus className='size-4' />
                Create category
              </Button>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Categories</CardTitle>
              <CardDescription>
                Click a category to assign products.
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-2'>
              {loading ? (
                <p className='text-sm text-muted-foreground'>Loading...</p>
              ) : categories.length === 0 ? (
                <p className='text-sm text-muted-foreground'>
                  No categories yet.
                </p>
              ) : (
                categories.map((category) => (
                  <div
                    key={category.id}
                    className='flex flex-wrap items-center gap-2 rounded-lg border p-3'
                  >
                    <button
                      type='button'
                      onClick={() => selectCategory(category)}
                      className='min-w-0 flex-1 text-left'
                    >
                      <p className='text-sm font-medium'>{category.name}</p>
                      <p className='font-mono text-xs text-muted-foreground'>
                        {category.slug}
                      </p>
                    </button>
                    <Badge variant='outline'>
                      {category.product_count ?? 0} products
                    </Badge>
                    <Button
                      size='sm'
                      variant='ghost'
                      onClick={() => void remove(category)}
                      aria-label={`Delete ${category.name}`}
                    >
                      <Trash2 className='size-4' />
                    </Button>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </div>

        {selected ? (
          <Card className='mt-4'>
            <CardHeader>
              <CardTitle>Products in {selected.name}</CardTitle>
              <CardDescription>
                Checked products get this category. Other categories are kept.
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-3'>
              <Input
                value={productFilter}
                onChange={(event) => setProductFilter(event.target.value)}
                placeholder='Search products'
              />
              <div className='grid max-h-80 gap-2 overflow-y-auto rounded-lg border p-3 sm:grid-cols-2'>
                {visibleProducts.map((product) => (
                  <label
                    key={product.id}
                    className='flex items-center gap-2 text-sm'
                  >
                    <Checkbox
                      checked={selectedProducts.includes(product.id)}
                      onCheckedChange={(checked) =>
                        setSelectedProducts((current) =>
                          checked
                            ? [...current, product.id]
                            : current.filter((id) => id !== product.id)
                        )
                      }
                    />
                    <span className='min-w-0 truncate'>{product.name}</span>
                  </label>
                ))}
              </div>
              <Button onClick={() => void saveAssignment()} disabled={saving}>
                Save assignments
              </Button>
            </CardContent>
          </Card>
        ) : null}
      </Main>
    </>
  )
}
