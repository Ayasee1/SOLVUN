import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import {
  addToCart,
  normalizeStock,
  setLineQty,
  syncCartStock,
  type StockSnapshot,
} from './cart-rules'
import { track } from '@/lib/analytics'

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
}

type CartValue = {
  items: CartItem[]
  count: number
  subtotal: number
  add: (item: Omit<CartItem, 'qty'>, qty?: number) => AddResult
  setQty: (productId: number, variantId: number, qty: number) => void
  syncStock: (products: StockSnapshot[]) => StockSyncResult
  remove: (productId: number, variantId: number) => void
  clear: () => void
}

const STORAGE_KEY = 'golearn.cart'
const CartContext = createContext<CartValue | null>(null)

function readStoredItems(): CartItem[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw) as CartItem[]
    if (!Array.isArray(parsed)) return []
    // Carts saved before the stock snapshot existed load as unlimited and are
    // corrected on the next product fetch.
    return parsed
      .filter((item) => typeof item?.product_id === 'number' && item.qty > 0)
      .map((item) => ({ ...item, stock: normalizeStock(item.stock) }))
  } catch {
    return []
  }
}

export function CartProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<CartItem[]>(readStoredItems)

  // Actions need the latest lines without being recreated on every render;
  // stable callbacks also keep the stock-sync effect from looping.
  const itemsRef = useRef(items)
  itemsRef.current = items

  useEffect(() => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(items))
  }, [items])

  const add = useCallback((item: Omit<CartItem, 'qty'>, qty = 1): AddResult => {
    const stock = normalizeStock(item.stock)
    const variantID = item.variant_id ?? 0
    const existing = itemsRef.current.find(
      (line) =>
        line.product_id === item.product_id &&
        (line.variant_id ?? 0) === variantID
    )
    const inCart = existing?.qty ?? 0
    const added = Math.min(
      Math.max(0, Math.floor(qty)),
      Math.max(stock - inCart, 0)
    )

    setItems((current) => addToCart(current, item, qty).items)
    if (added > 0) {
      track('add_to_cart', {
        product_id: item.product_id,
        qty: added,
        price: item.price,
      })
    }

    return { added, inCart: inCart + added, stock }
  }, [])

  const setQty = useCallback(
    (productId: number, variantId: number, qty: number) => {
      setItems((current) => setLineQty(current, productId, variantId, qty))
    },
    []
  )

  const syncStock = useCallback((products: StockSnapshot[]): StockSyncResult => {
    const result = syncCartStock(itemsRef.current, products)
    if (result.items !== itemsRef.current) {
      setItems(result.items)
    }
    return {
      adjusted: result.adjusted,
      removed: result.removed,
      repriced: result.repriced,
    }
  }, [])

  const remove = useCallback((productId: number, variantId: number) => {
    setItems((current) =>
      current.filter(
        (item) =>
          item.product_id !== productId ||
          (item.variant_id ?? 0) !== (variantId ?? 0)
      )
    )
  }, [])

  const clear = useCallback(() => setItems([]), [])

  const value = useMemo<CartValue>(
    () => ({
      items,
      count: items.reduce((sum, item) => sum + item.qty, 0),
      subtotal: items.reduce((sum, item) => sum + item.price * item.qty, 0),
      add,
      setQty,
      syncStock,
      remove,
      clear,
    }),
    [items, add, setQty, syncStock, remove, clear]
  )

  return <CartContext.Provider value={value}>{children}</CartContext.Provider>
}

export function useCart() {
  const context = useContext(CartContext)
  if (!context) {
    throw new Error('useCart must be used inside CartProvider')
  }
  return context
}
