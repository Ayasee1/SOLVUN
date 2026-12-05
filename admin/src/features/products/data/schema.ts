export type Category = {
  id: number
  name: string
  slug: string
  sort_order: number
  product_count?: number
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
}

export type ProductUpdate = Partial<ProductInput>
