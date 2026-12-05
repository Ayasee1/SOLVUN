import { api } from '@/lib/api'
import type {
  Category,
  Product,
  ProductInput,
  ProductUpdate,
} from './data/schema'

export function fetchProducts() {
  return api.get<Product[]>('/admin/products')
}

export function createProduct(input: ProductInput) {
  return api.post<Product>('/admin/products', input)
}

// uploadProductImage stores one file and returns the URL to put in the product.
export function uploadProductImage(file: File) {
  const form = new FormData()
  form.append('file', file)
  return api.upload<{ url: string }>('/admin/products/images', form)
}

export function updateProduct(id: number, update: ProductUpdate) {
  return api.patch<Product>(`/admin/products/${id}`, update)
}

export function fetchCategories() {
  return api.get<Category[]>('/admin/categories')
}

export function createCategory(input: {
  name: string
  slug: string
  sort_order: number
}) {
  return api.post<Category>('/admin/categories', input)
}

export function updateCategory(
  id: number,
  input: { name: string; slug: string; sort_order: number }
) {
  return api.patch<Category>(`/admin/categories/${id}`, input)
}

export function deleteCategory(id: number) {
  return api.delete<void>(`/admin/categories/${id}`)
}

export function setCategoryProducts(id: number, productIDs: number[]) {
  return api.put<void>(`/admin/categories/${id}/products`, {
    product_ids: productIDs,
  })
}
