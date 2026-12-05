export type Category = {
  id: number
  name: string
  slug: string
  sort_order: number
  product_count?: number
}

export type ProductVariant = {
  id: number
  product_id?: number
  name: string
  sku?: string
  price: number
  stock: number
  weight_gram: number
  cost_price?: number
  is_available: boolean
  sort_order: number
}

export type Product = {
  id: number
  name: string
  description?: string
  images?: string[]
  price: number
  stock: number
  is_available: boolean
  weight_gram: number
  cost_price?: number
  categories?: Category[]
  variants?: ProductVariant[]
  updated_at: string
}

// The database owns the catalog now: every field can be edited from the UI.
export type ProductInput = {
  name: string
  description: string
  images: string[]
  price: number
  stock: number
  is_available: boolean
  weight_gram: number
  cost_price: number
  category_ids?: number[]
  variants?: ProductVariant[]
}

export type ProductUpdate = Partial<ProductInput>
