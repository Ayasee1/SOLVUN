// Pure cart arithmetic, kept out of the React store so the stock rules can be
// unit tested without rendering. Stock is a snapshot taken when the product is
// fetched; the server still owns the real reservation, but the cart must never
// let a customer add more than the snapshot says is available.
export type CartLine = {
  product_id: number
  qty: number
  stock: number
  // Display fields are optional so pure cart tests can use the minimum shape;
  // the store and catalogue sync keep them current.
  name?: string
  price?: number
  weight_gram?: number
  image?: string
}

export type StockSnapshot = {
  id: number
  stock: number
  // available is false when an admin hid the product or it sold out. Omitted
  // snapshots are treated as available so older callers keep working.
  available?: boolean
  name?: string
  price?: number
  weight_gram?: number
  image?: string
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
  name?: string
  price?: number
  weight_gram?: number
  images?: string[]
}): StockSnapshot {
  return {
    id: product.id,
    stock: product.stock,
    available: product.is_available ?? true,
    name: product.name,
    price: product.price,
    weight_gram: product.weight_gram,
    image: product.images?.[0],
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

  const changedFields =
    existing !== undefined &&
    (existing.stock !== stock ||
      (item.price !== undefined && existing.price !== item.price) ||
      (item.name !== undefined && existing.name !== item.name) ||
      (item.weight_gram !== undefined &&
        existing.weight_gram !== item.weight_gram) ||
      (item.image !== undefined && existing.image !== item.image))

  let next = items
  if (changedFields) {
    next = items.map((line) =>
      line.product_id === item.product_id
        ? ({ ...line, ...item, stock, qty: line.qty } as T)
        : line
    )
  }

  if (added > 0) {
    next = existing
      ? next.map((line) =>
          line.product_id === item.product_id
            ? ({
                ...line,
                ...item,
                stock,
                qty: line.qty + added,
              } as T)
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
): { items: T[]; adjusted: number; removed: number; repriced: number } {
  const snapshotById = new Map(
    products.map((product) => [
      product.id,
      {
        stock: normalizeStock(product.stock),
        available: product.available ?? true,
        name: product.name,
        price: product.price,
        weight_gram: product.weight_gram,
        image: product.image,
      },
    ])
  )

  let adjusted = 0
  let removed = 0
  let repriced = 0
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

    const priceChanged =
      snapshot.price !== undefined && snapshot.price !== line.price
    const nameChanged =
      snapshot.name !== undefined && snapshot.name !== line.name
    const weightChanged =
      snapshot.weight_gram !== undefined &&
      snapshot.weight_gram !== line.weight_gram
    const imageChanged =
      snapshot.image !== undefined && snapshot.image !== line.image

    if (priceChanged) {
      repriced++
      changed = true
    }
    if (nameChanged || weightChanged || imageChanged) changed = true
    if (snapshot.stock !== line.stock) changed = true

    if (priceChanged || nameChanged || weightChanged || imageChanged) {
      const updated = { ...line, qty, stock: snapshot.stock } as T
      if (snapshot.price !== undefined) updated.price = snapshot.price
      if (snapshot.name !== undefined) updated.name = snapshot.name
      if (snapshot.weight_gram !== undefined) {
        updated.weight_gram = snapshot.weight_gram
      }
      if (snapshot.image !== undefined) updated.image = snapshot.image
      next.push(updated)
      continue
    }

    next.push(
      qty === line.qty && snapshot.stock === line.stock
        ? line
        : { ...line, qty, stock: snapshot.stock }
    )
  }

  return { items: changed ? next : items, adjusted, removed, repriced }
}
