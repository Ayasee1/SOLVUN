import { useEffect, useRef, useState } from 'react'
import { ImagePlus, Plus, Trash2, X } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  createProduct,
  fetchCategories,
  updateProduct,
  uploadProductImage,
} from '../api'
import type { Category, Product, ProductVariant } from '../data/schema'

type Props = {
  product: Product | null
  onClose: () => void
  onSaved: () => void
}

// ProductFormDialog creates a product when product is null and edits it
// otherwise. Uploaded images are stored outside the web build, so a deploy does
// not touch them.
export function ProductFormDialog({ product, onClose, onSaved }: Props) {
  const isEdit = product !== null

  const [name, setName] = useState(product?.name ?? '')
  const [description, setDescription] = useState(product?.description ?? '')
  const [price, setPrice] = useState(product ? String(product.price) : '')
  const [stock, setStock] = useState(product ? String(product.stock) : '')
  const [weight, setWeight] = useState(
    product ? String(product.weight_gram) : ''
  )
  const [cost, setCost] = useState(
    product?.cost_price ? String(product.cost_price) : ''
  )
  const [available, setAvailable] = useState(product?.is_available ?? true)
  const [images, setImages] = useState<string[]>(product?.images ?? [])
  const [variants, setVariants] = useState<ProductVariant[]>(
    product?.variants ?? []
  )
  const [categories, setCategories] = useState<Category[]>([])
  const [categoryIDs, setCategoryIDs] = useState<number[]>(
    product?.categories?.map((category) => category.id) ?? []
  )
  const [imageURL, setImageURL] = useState('')
  const [uploading, setUploading] = useState(false)
  const [saving, setSaving] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)

  useEffect(() => {
    let active = true
    fetchCategories()
      .then((items) => {
        if (active) setCategories(items)
      })
      .catch(() => {
        // The product can still be saved without categories.
      })
    return () => {
      active = false
    }
  }, [])

  async function onFiles(files: FileList | null) {
    if (!files?.length) return
    setUploading(true)
    try {
      for (const file of Array.from(files)) {
        const { url } = await uploadProductImage(file)
        setImages((current) => [...current, url])
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Upload failed')
    } finally {
      setUploading(false)
      if (fileInput.current) fileInput.current.value = ''
    }
  }

  function addImageURL() {
    const value = imageURL.trim()
    if (!value) return
    if (
      !value.startsWith('/') &&
      !value.startsWith('http://') &&
      !value.startsWith('https://')
    ) {
      toast.error('Use a /path or an http(s) URL')
      return
    }
    setImages((current) => [...current, value])
    setImageURL('')
  }

  async function save() {
    const trimmedName = name.trim()
    const parsedPrice = Number(price)
    const parsedStock = Number(stock)
    const parsedWeight = Number(weight)
    const parsedCost = cost.trim() === '' ? 0 : Number(cost)

    if (!trimmedName) {
      toast.error('Name is required')
      return
    }
    if (variants.length === 0) {
      if (!Number.isInteger(parsedPrice) || parsedPrice < 0) {
        toast.error('Price must be a non-negative integer (rupiah)')
        return
      }
      if (!Number.isInteger(parsedStock) || parsedStock < 0) {
        toast.error('Stock must be a non-negative integer')
        return
      }
      if (!Number.isInteger(parsedWeight) || parsedWeight < 1) {
        toast.error('Weight must be a positive integer (grams)')
        return
      }
      if (!Number.isInteger(parsedCost) || parsedCost < 0) {
        toast.error('Cost must be a non-negative integer (rupiah)')
        return
      }
    }
    const variantInputs = variants.map((variant) => ({
      ...variant,
      name: variant.name.trim(),
    }))
    const variantNames = new Set<string>()
    for (const variant of variantInputs) {
      if (!variant.name) {
        toast.error('Every variant needs a name (for example 30 ml)')
        return
      }
      if (variantNames.has(variant.name)) {
        toast.error(`Duplicate variant name: ${variant.name}`)
        return
      }
      variantNames.add(variant.name)
      if (
        !Number.isInteger(variant.price) ||
        variant.price < 0 ||
        !Number.isInteger(variant.stock) ||
        variant.stock < 0 ||
        !Number.isInteger(variant.weight_gram) ||
        variant.weight_gram < 1 ||
        !Number.isInteger(variant.cost_price ?? 0) ||
        (variant.cost_price ?? 0) < 0
      ) {
        toast.error(`Check price, stock, weight and HPP for ${variant.name}`)
        return
      }
    }
    if (images.length > 8) {
      toast.error('At most 8 images')
      return
    }

    const derivedPrice = variantInputs.length
      ? Math.min(...variantInputs.map((variant) => variant.price))
      : parsedPrice
    const derivedStock = variantInputs.length
      ? variantInputs.reduce((sum, variant) => sum + variant.stock, 0)
      : parsedStock
    const derivedWeight = variantInputs.length
      ? Math.max(...variantInputs.map((variant) => variant.weight_gram))
      : parsedWeight
    const derivedCost = variantInputs.length
      ? Math.min(...variantInputs.map((variant) => variant.cost_price ?? 0))
      : parsedCost
    const input = {
      name: trimmedName,
      description: description.trim(),
      images,
      price: derivedPrice,
      stock: derivedStock,
      is_available: available,
      weight_gram: derivedWeight,
      cost_price: derivedCost,
      category_ids: categoryIDs,
      variants: variantInputs,
    }

    setSaving(true)
    try {
      if (product) {
        await updateProduct(product.id, input)
        toast.success(`Product #${product.id} updated`)
      } else {
        const created = await createProduct(input)
        toast.success(`Product #${created.id} created`)
      }
      onSaved()
      onClose()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Save failed')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>
            {isEdit ? `Edit ${product?.name}` : 'Add product'}
          </DialogTitle>
          <DialogDescription>
            Everything is stored in the database. Uploaded images live outside
            the web build, so deploys leave them alone.
          </DialogDescription>
        </DialogHeader>

        <div className='grid gap-4 py-2'>
          <div className='grid gap-2'>
            <Label htmlFor='name'>Name</Label>
            <Input
              id='name'
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder='Denim Jacket Type 01'
            />
          </div>

          <div className='grid gap-2'>
            <Label>Categories</Label>
            {categories.length === 0 ? (
              <p className='text-xs text-muted-foreground'>
                No categories yet. Create them under Categories.
              </p>
            ) : (
              <div className='grid gap-2 rounded-md border p-3 sm:grid-cols-2'>
                {categories.map((category) => (
                  <label
                    key={category.id}
                    className='flex items-center gap-2 text-sm'
                  >
                    <Checkbox
                      checked={categoryIDs.includes(category.id)}
                      onCheckedChange={(checked) =>
                        setCategoryIDs((current) =>
                          checked
                            ? [...current, category.id]
                            : current.filter((id) => id !== category.id)
                        )
                      }
                    />
                    {category.name}
                  </label>
                ))}
              </div>
            )}
          </div>

          <div className='grid gap-2'>
            <Label htmlFor='description'>Description</Label>
            <Textarea
              id='description'
              rows={4}
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder='Heavyweight indigo denim...'
            />
          </div>

          <div className='grid grid-cols-2 gap-3'>
            <div className='grid gap-2'>
              <Label htmlFor='price'>Price (IDR)</Label>
              <Input
                id='price'
                inputMode='numeric'
                value={price}
                disabled={variants.length > 0}
                onChange={(event) => setPrice(event.target.value)}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='stock'>Stock</Label>
              <Input
                id='stock'
                inputMode='numeric'
                value={stock}
                disabled={variants.length > 0}
                onChange={(event) => setStock(event.target.value)}
              />
            </div>
          </div>

          <div className='grid grid-cols-2 gap-3'>
            <div className='grid gap-2'>
              <Label htmlFor='weight'>Weight (grams)</Label>
              <Input
                id='weight'
                inputMode='numeric'
                value={weight}
                disabled={variants.length > 0}
                onChange={(event) => setWeight(event.target.value)}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='cost'>Cost / HPP (IDR)</Label>
              <Input
                id='cost'
                inputMode='numeric'
                value={cost}
                disabled={variants.length > 0}
                onChange={(event) => setCost(event.target.value)}
                placeholder='65000'
              />
              <p className='text-xs text-muted-foreground'>
                Private to the dashboard; never sent to the storefront.
              </p>
            </div>
          </div>

          <div className='grid gap-2'>
            <div className='flex items-center justify-between gap-3'>
              <div>
                <Label>Variants / sizes</Label>
                <p className='text-xs text-muted-foreground'>
                  Add 30 ml, 50 ml, 100 ml with their own price, stock, weight
                  and HPP. Base fields above are derived.
                </p>
              </div>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() =>
                  setVariants((current) => [
                    ...current,
                    {
                      id: 0,
                      name: '',
                      price: 0,
                      stock: 0,
                      weight_gram: 1,
                      cost_price: 0,
                      is_available: true,
                      sort_order: current.length,
                    },
                  ])
                }
              >
                <Plus className='size-4' />
                Add size
              </Button>
            </div>
            {variants.length === 0 ? (
              <p className='text-xs text-muted-foreground'>
                No variants. This product is sold as one size.
              </p>
            ) : (
              <div className='grid gap-3'>
                {variants.map((variant, index) => (
                  <div
                    key={variant.id || `new-${index}`}
                    className='grid gap-2 rounded-md border p-3'
                  >
                    <div className='flex gap-2'>
                      <Input
                        value={variant.name}
                        placeholder='30 ml'
                        onChange={(event) =>
                          setVariants((current) =>
                            current.map((item, itemIndex) =>
                              itemIndex === index
                                ? { ...item, name: event.target.value }
                                : item
                            )
                          )
                        }
                      />
                      <Button
                        type='button'
                        size='icon'
                        variant='ghost'
                        aria-label={`Remove ${variant.name || `variant ${index + 1}`}`}
                        onClick={() =>
                          setVariants((current) =>
                            current.filter(
                              (_, itemIndex) => itemIndex !== index
                            )
                          )
                        }
                      >
                        <Trash2 className='size-4' />
                      </Button>
                    </div>
                    <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
                      {(
                        [
                          ['price', 'Price'],
                          ['stock', 'Stock'],
                          ['weight_gram', 'Weight (g)'],
                          ['cost_price', 'HPP'],
                        ] as const
                      ).map(([field, label]) => (
                        <div key={field} className='grid gap-1'>
                          <Label className='text-[11px] text-muted-foreground'>
                            {label}
                          </Label>
                          <Input
                            inputMode='numeric'
                            value={String(variant[field] ?? 0)}
                            onChange={(event) =>
                              setVariants((current) =>
                                current.map((item, itemIndex) =>
                                  itemIndex === index
                                    ? {
                                        ...item,
                                        [field]:
                                          Number(event.target.value) || 0,
                                      }
                                    : item
                                )
                              )
                            }
                          />
                        </div>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className='grid gap-2'>
            <Label>Images</Label>
            <div className='flex flex-wrap gap-2'>
              {images.map((src) => (
                <div key={src} className='relative'>
                  <img
                    src={src}
                    alt=''
                    className='h-20 w-20 rounded-md border object-cover'
                  />
                  <button
                    type='button'
                    aria-label='Remove image'
                    onClick={() =>
                      setImages((current) =>
                        current.filter((item) => item !== src)
                      )
                    }
                    className='absolute -top-1.5 -right-1.5 rounded-full border bg-background p-0.5 shadow-sm'
                  >
                    <X className='size-3' />
                  </button>
                </div>
              ))}

              <Button
                type='button'
                variant='outline'
                className='h-20 w-20'
                disabled={uploading}
                onClick={() => fileInput.current?.click()}
              >
                <ImagePlus className='size-5' />
              </Button>
              <input
                ref={fileInput}
                type='file'
                accept='image/jpeg,image/png,image/webp'
                multiple
                className='hidden'
                onChange={(event) => void onFiles(event.target.files)}
              />
            </div>

            <div className='flex gap-2'>
              <Input
                value={imageURL}
                onChange={(event) => setImageURL(event.target.value)}
                placeholder='/images/products/x.jpg or https://...'
              />
              <Button type='button' variant='outline' onClick={addImageURL}>
                Add
              </Button>
            </div>
            <p className='text-xs text-muted-foreground'>
              JPEG, PNG or WebP, up to 5 MB each. Uploaded files are served from
              /media.
            </p>
          </div>

          <div className='flex items-center justify-between rounded-md border p-3'>
            <div>
              <Label htmlFor='available'>Available in storefront</Label>
              <p className='text-xs text-muted-foreground'>
                Hidden products stay in the database but are not sold.
              </p>
            </div>
            <Switch
              id='available'
              checked={available}
              onCheckedChange={setAvailable}
            />
          </div>
        </div>

        <DialogFooter>
          <Button variant='outline' onClick={onClose} disabled={saving}>
            Cancel
          </Button>
          <Button onClick={() => void save()} disabled={saving || uploading}>
            {saving ? 'Saving...' : isEdit ? 'Save' : 'Create product'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
