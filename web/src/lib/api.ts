export class ApiError extends Error {
  status: number
  // code is the machine-readable reason the server returned, when it sends one.
  code?: string

  constructor(status: number, message: string, code?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...init?.headers },
  })

  if (!res.ok) {
    let message = res.statusText
    let code: string | undefined
    try {
      const body = await res.json()
      if (body?.error) message = body.error
      if (typeof body?.code === 'string') code = body.code
    } catch {
      // no JSON body
    }
    throw new ApiError(res.status, message, code)
  }

  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, {
      method: 'POST',
      body: body === undefined ? undefined : JSON.stringify(body),
    }),
}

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
  categories?: Category[]
  variants?: ProductVariant[]
}

export type ShippingRate = {
  courier: string
  courier_name: string
  service: string
  service_name: string
  description?: string
  duration?: string
  price: number
  discount?: number
  final_price?: number
  free_shipping?: boolean
}

export type ShippingPolicy = {
  enabled: boolean
  threshold: number
  max_subsidy: number
  zone_prefixes?: string[]
  max_weight_gram?: number
  category_ids?: number[]
  exclude_category_ids?: number[]
}

export function fetchProducts() {
  return api.get<Product[]>('/products')
}

// fetchCartProducts includes hidden and sold-out products so the cart can
// reconcile every line it is holding against the catalogue.
export function fetchCartProducts() {
  return api.get<Product[]>('/products?include_unavailable=1')
}

export function fetchProduct(id: number) {
  return api.get<Product>(`/products/${id}`)
}

export function fetchCategories() {
  return api.get<Category[]>('/categories')
}

export function fetchShippingPolicy(sessionID?: string) {
  const query = sessionID ? `?session_id=${encodeURIComponent(sessionID)}` : ''
  return api.get<ShippingPolicy>(`/shipping/policy${query}`)
}

export function fetchShippingRates(payload: {
  destination_postal_code: string
  destination_lat?: number
  destination_lon?: number
  session_id?: string
  items: { product_id: number; variant_id?: number; qty: number }[]
}) {
  return api.post<{ weight_gram: number; rates: ShippingRate[] }>(
    '/shipping/rates',
    payload
  )
}
