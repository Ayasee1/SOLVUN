import { createContext, useContext } from 'react'
import type { StockSnapshot } from './cart-rules'

export type CartItem = {
  product_id: number
  variant_id?: number
  variant_name?: string
  name: string
  price: number
  qty: number
  weight_gram: number
  image?: string
  // stock is the snapshot the cart may fill up to; the server still reserves
  // the real stock when the order is created.
  stock: number
}

export type AddResult = {
  added: number
  inCart: number
  stock: number
}

export type StockSyncResult = {
  adjusted: number
  removed: number
  repriced: number
  // needsSize counts lines saved before the product gained sizes. They cannot
  // be checked out, so the cart drops them and asks for a size again.
  needsSize: number
}

export type CartValue = {
  items: CartItem[]
  count: number
  subtotal: number
  add: (item: Omit<CartItem, 'qty'>, qty?: number) => AddResult
  setQty: (productId: number, variantId: number, qty: number) => void
  syncStock: (products: StockSnapshot[]) => StockSyncResult
  remove: (productId: number, variantId: number) => void
  clear: () => void
}

// Kept apart from CartProvider so the provider file only exports a component:
// a module that exports both a component and a hook breaks Fast Refresh, which
// used to drop the whole storefront into the "useCart must be used inside
// CartProvider" error on every edit to the cart.
export const CartContext = createContext<CartValue | null>(null)

export function useCart() {
  const context = useContext(CartContext)
  if (!context) {
    throw new Error('useCart must be used inside CartProvider')
  }
  return context
}
