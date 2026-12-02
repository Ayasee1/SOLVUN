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
  // available is false when an admin hid the product or it sold out. Omitted
  // snapshots are treated as available so older callers keep working.
  available?: boolean
}

// MAX_STOCK stands in for items saved before the cart knew about stock (or a
// failed product fetch). The next successful stock sync replaces it.
export const MAX_STOCK = Number.MAX_SAFE_INTEGER

export function normalizeStock(stock: number | undefined): number {
  if (typeof stock !== 'number' || !Number.isFinite(stock)) return MAX_STOCK
  return Math.max(0, Math.floor(stock))
}

// toStockSnapshot adapts an API product to the shape the cart reconciles
// against.
export function toStockSnapshot(product: {
  id: number
  stock: number
  is_available?: boolean
}): StockSnapshot {
  return {
    id: product.id,
    stock: product.stock,
    available: product.is_available ?? true,
  }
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
// quantity that no longer fits. Lines that sold out, or that an admin hid, are
// removed the same way setLineQty removes a zero quantity.
export function syncCartStock<T extends CartLine>(
  items: T[],
  products: StockSnapshot[]
): { items: T[]; adjusted: number; removed: number } {
  const snapshotById = new Map(
    products.map((product) => [
      product.id,
      {
        stock: normalizeStock(product.stock),
        available: product.available ?? true,
      },
    ])
  )

  let adjusted = 0
  let removed = 0
  let changed = false
  const next: T[] = []

  for (const line of items) {
    const snapshot = snapshotById.get(line.product_id)
    if (snapshot === undefined) {
      next.push(line)
      continue
    }

    if (!snapshot.available) {
      removed++
      changed = true
      continue
    }

    const qty = Math.min(line.qty, snapshot.stock)
    if (qty <= 0) {
      removed++
      changed = true
      continue
    }
    if (qty !== line.qty) {
      adjusted++
      changed = true
    }
    if (snapshot.stock !== line.stock) changed = true

    next.push(
      qty === line.qty && snapshot.stock === line.stock
        ? line
        : { ...line, qty, stock: snapshot.stock }
    )
  }

  return { items: changed ? next : items, adjusted, removed }
}
