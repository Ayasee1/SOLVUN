// Pure cart arithmetic, kept out of the React store so the stock rules can be
// unit tested without rendering. Stock is a snapshot taken when the product is
// fetched; the server still owns the real reservation, but the cart must never
// let a customer add more than the snapshot says is available.
export type CartLine = {
  product_id: number
  qty: number
  stock: number
  // variant_id is 0/undefined for a product sold without sizes. The pair
  // (product_id, variant_id) is the cart line identity.
  variant_id?: number
  variant_name?: string
  name?: string
  price?: number
  weight_gram?: number
  image?: string
}

export type VariantSnapshot = {
  id: number
  name: string
  price: number
  stock: number
  weight_gram: number
  available: boolean
}

export type StockSnapshot = {
  id: number
  stock: number
  price?: number
  name?: string
  weight_gram?: number
  image?: string
  // available is false when an admin hid the product or it sold out. Omitted
  // snapshots are treated as available so older callers keep working.
  available?: boolean
  variants?: VariantSnapshot[]
}

// MAX_STOCK stands in for items saved before the cart knew about stock (or a
// failed product fetch). The next successful stock sync replaces it.
export const MAX_STOCK = Number.MAX_SAFE_INTEGER

export function normalizeStock(stock: number | undefined): number {
  if (typeof stock !== 'number' || !Number.isFinite(stock)) return MAX_STOCK
  return Math.max(0, Math.floor(stock))
}

// toStockSnapshot adapts an API product to the shape the cart reconciles
// against. Variants carry their own price and stock; the parent fields are the
// fallback for products without variants.
export function toStockSnapshot(product: {
  id: number
  stock: number
  is_available?: boolean
  name?: string
  price?: number
  weight_gram?: number
  images?: string[]
  variants?: {
    id: number
    name: string
    price: number
    stock: number
    weight_gram: number
    is_available: boolean
  }[]
}): StockSnapshot {
  return {
    id: product.id,
    stock: product.stock,
    available: product.is_available ?? true,
    name: product.name,
    price: product.price,
    weight_gram: product.weight_gram,
    image: product.images?.[0],
    variants: product.variants?.map((variant) => ({
      id: variant.id,
      name: variant.name,
      price: variant.price,
      stock: variant.stock,
      weight_gram: variant.weight_gram,
      available: variant.is_available,
    })),
  }
}

function normalizeQty(qty: number): number {
  if (!Number.isFinite(qty)) return 0
  return Math.max(0, Math.floor(qty))
}

function sameLine(line: CartLine, productId: number, variantId = 0): boolean {
  return (
    line.product_id === productId &&
    (line.variant_id ?? 0) === (variantId ?? 0)
  )
}

export function addToCart<T extends CartLine>(
  items: T[],
  item: Omit<T, 'qty'>,
  qty = 1
): { items: T[]; added: number; inCart: number; stock: number } {
  const stock = normalizeStock(item.stock)
  const variantId = item.variant_id ?? 0
  const existing = items.find((line) =>
    sameLine(line, item.product_id, variantId)
  )
  const inCart = existing?.qty ?? 0

  // Add only what still fits under the stock snapshot. Once the bag already
  // holds the last unit, repeated clicks add nothing.
  const added = Math.min(normalizeQty(qty), Math.max(stock - inCart, 0))

  const changedFields =
    existing !== undefined &&
    (existing.stock !== stock ||
      (item.price !== undefined && existing.price !== item.price) ||
      (item.name !== undefined && existing.name !== item.name) ||
      (item.variant_name !== undefined &&
        existing.variant_name !== item.variant_name) ||
      (item.weight_gram !== undefined &&
        existing.weight_gram !== item.weight_gram) ||
      (item.image !== undefined && existing.image !== item.image))

  let next = items
  if (changedFields) {
    next = items.map((line) =>
      sameLine(line, item.product_id, variantId)
        ? ({ ...line, ...item, stock, qty: line.qty } as T)
        : line
    )
  }

  if (added > 0) {
    next = existing
      ? next.map((line) =>
          sameLine(line, item.product_id, variantId)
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
  variantId: number,
  qty: number
): T[] {
  if (qty <= 0) {
    return items.filter((line) => !sameLine(line, productId, variantId))
  }

  return items.flatMap((line) => {
    if (!sameLine(line, productId, variantId)) return [line]
    const capped = Math.min(normalizeQty(qty), normalizeStock(line.stock))
    return capped > 0 ? [{ ...line, qty: capped }] : []
  })
}

// syncCartStock refreshes price, name, variant and stock from the catalogue,
// shrinks quantities that no longer fit, and removes lines that sold out or
// were hidden.
export function syncCartStock<T extends CartLine>(
  items: T[],
  products: StockSnapshot[]
): {
  items: T[]
  adjusted: number
  removed: number
  repriced: number
  needsSize: number
} {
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
        variants: new Map(
          (product.variants ?? []).map((variant) => [variant.id, variant])
        ),
      },
    ])
  )

  let adjusted = 0
  let removed = 0
  let repriced = 0
  let needsSize = 0
  let changed = false
  const next: T[] = []

  for (const line of items) {
    const product = snapshotById.get(line.product_id)
    if (product === undefined) {
      // The product was deleted. Nothing can be shipped or priced, so the line
      // must go instead of waiting to fail at checkout.
      removed++
      changed = true
      continue
    }

    if (!product.available) {
      removed++
      changed = true
      continue
    }

    const variantId = line.variant_id ?? 0
    // A line saved before this product had sizes cannot be fulfilled: the
    // server requires a variant and there is no honest default. Drop it and let
    // the customer add the size they actually want.
    if (variantId === 0 && product.variants.size > 0) {
      needsSize++
      changed = true
      continue
    }
    let stock = product.stock
    let price = product.price
    let name = product.name
    let weight = product.weight_gram
    let variantName = line.variant_name

    if (variantId !== 0) {
      const variant = product.variants.get(variantId)
      if (!variant || !variant.available) {
        removed++
        changed = true
        continue
      }
      stock = variant.stock
      price = variant.price
      weight = variant.weight_gram
      variantName = variant.name
    }

    const qty = Math.min(line.qty, normalizeStock(stock))
    if (qty <= 0) {
      removed++
      changed = true
      continue
    }
    if (qty !== line.qty) {
      adjusted++
      changed = true
    }

    const priceChanged = price !== undefined && price !== line.price
    const nameChanged = name !== undefined && name !== line.name
    const weightChanged = weight !== undefined && weight !== line.weight_gram
    const variantChanged =
      variantName !== undefined && variantName !== line.variant_name

    if (priceChanged) {
      repriced++
      changed = true
    }
    if (nameChanged || weightChanged || variantChanged) changed = true
    if (normalizeStock(stock) !== line.stock) changed = true

    if (
      priceChanged ||
      nameChanged ||
      weightChanged ||
      variantChanged
    ) {
      const updated = { ...line, qty, stock: normalizeStock(stock) } as T
      if (price !== undefined) updated.price = price
      if (name !== undefined) updated.name = name
      if (weight !== undefined) updated.weight_gram = weight
      if (variantName !== undefined) updated.variant_name = variantName
      next.push(updated)
      continue
    }

    next.push(
      qty === line.qty && normalizeStock(stock) === line.stock
        ? line
        : { ...line, qty, stock: normalizeStock(stock) }
    )
  }

  return {
    items: changed ? next : items,
    adjusted,
    removed,
    repriced,
    needsSize,
  }
}
