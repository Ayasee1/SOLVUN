// Pure cart arithmetic, kept out of the React store so the stock rules can be
// unit tested without rendering. Stock is a snapshot taken when the product is
// fetched; the server still owns the real reservation, but the cart must never
// let a customer add more than the snapshot says is available.
export type CartLine = {
  product_id: number
  qty: number
  stock: number
}

export type StockSnapshot = {
  id: number
  stock: number
}

// MAX_STOCK stands in for items saved before the cart knew about stock (or a
// failed product fetch). The next successful stock sync replaces it.
export const MAX_STOCK = Number.MAX_SAFE_INTEGER

export function normalizeStock(stock: number | undefined): number {
  if (typeof stock !== 'number' || !Number.isFinite(stock)) return MAX_STOCK
  return Math.max(0, Math.floor(stock))
}

function normalizeQty(qty: number): number {
  if (!Number.isFinite(qty)) return 0
  return Math.max(0, Math.floor(qty))
}

export function addToCart<T extends CartLine>(
  items: T[],
  item: Omit<T, 'qty'>,
  qty = 1
): { items: T[]; added: number; inCart: number; stock: number } {
  const stock = normalizeStock(item.stock)
  const existing = items.find((line) => line.product_id === item.product_id)
  const inCart = existing?.qty ?? 0

  // Add only what still fits under the stock snapshot. Once the bag already
  // holds the last unit, repeated clicks add nothing.
  const added = Math.min(
    normalizeQty(qty),
    Math.max(stock - inCart, 0)
  )

  let next = items
  if (existing && existing.stock !== stock) {
    next = items.map((line) =>
      line.product_id === item.product_id ? { ...line, stock } : line
    )
  }

  if (added > 0) {
    next = existing
      ? next.map((line) =>
          line.product_id === item.product_id
            ? { ...line, qty: line.qty + added }
            : line
        )
      : [...next, { ...item, stock, qty: added } as T]
  }

  return { items: next, added, inCart: inCart + added, stock }
}

export function setLineQty<T extends CartLine>(
  items: T[],
  productId: number,
  qty: number
): T[] {
  if (qty <= 0) return items.filter((line) => line.product_id !== productId)

  return items.flatMap((line) => {
    if (line.product_id !== productId) return [line]
    const capped = Math.min(normalizeQty(qty), normalizeStock(line.stock))
    return capped > 0 ? [{ ...line, qty: capped }] : []
  })
}

// syncCartStock refreshes the stock snapshot from the catalogue and shrinks any
// quantity that no longer fits. Lines that sold out completely are removed, the
// same way setLineQty removes a zero quantity.
export function syncCartStock<T extends CartLine>(
  items: T[],
  products: StockSnapshot[]
): { items: T[]; adjusted: number; removed: number } {
  const stockById = new Map(
    products.map((product) => [product.id, normalizeStock(product.stock)])
  )

  let adjusted = 0
  let removed = 0
  let changed = false
  const next: T[] = []

  for (const line of items) {
    const stock = stockById.get(line.product_id)
    if (stock === undefined) {
      next.push(line)
      continue
    }

    const qty = Math.min(line.qty, stock)
    if (qty <= 0) {
      removed++
      changed = true
      continue
    }
    if (qty !== line.qty) {
      adjusted++
      changed = true
    }
    if (stock !== line.stock) changed = true

    next.push(qty === line.qty && stock === line.stock ? line : { ...line, qty, stock })
  }

  return { items: changed ? next : items, adjusted, removed }
}
