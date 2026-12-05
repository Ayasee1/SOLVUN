import { describe, expect, it } from 'bun:test'
import {
  MAX_STOCK,
  addToCart,
  normalizeStock,
  setLineQty,
  syncCartStock,
  type CartLine,
} from './cart-rules'

type Line = CartLine & { name: string }

function line(productId: number, stock: number, qty: number): Line {
  return { product_id: productId, name: `Product ${productId}`, stock, qty }
}

describe('normalizeStock', () => {
  it('treats a missing snapshot as unlimited until the next sync', () => {
    expect(normalizeStock(undefined)).toBe(MAX_STOCK)
  })

  it('floors and clamps negative values', () => {
    expect(normalizeStock(3.9)).toBe(3)
    expect(normalizeStock(-2)).toBe(0)
  })
})

describe('addToCart', () => {
  it('never adds more than the stock snapshot', () => {
    const result = addToCart([], line(1, 1, 0), 6)

    expect(result.added).toBe(1)
    expect(result.items).toHaveLength(1)
    expect(result.items[0].qty).toBe(1)
  })

  it('refuses to add when the bag already holds the last unit', () => {
    const items = [line(1, 1, 1)]

    const result = addToCart(items, line(1, 1, 0), 1)

    expect(result.added).toBe(0)
    expect(result.items).toBe(items)
    expect(result.items[0].qty).toBe(1)
  })

  it('tops up an existing line up to the remaining stock', () => {
    const items = [line(1, 5, 4)]

    const result = addToCart(items, line(1, 5, 0), 3)

    expect(result.added).toBe(1)
    expect(result.items[0].qty).toBe(5)
  })

  it('reprices an existing line when the same product is added at a new price', () => {
    const items = [{ ...line(1, 5, 1), price: 129000 }]

    const result = addToCart(
      items,
      { ...line(1, 5, 0), price: 150000 },
      1
    )

    expect(result.added).toBe(1)
    expect(result.items[0].qty).toBe(2)
    expect(result.items[0].price).toBe(150000)
  })

  it('keeps separate products independent', () => {
    const result = addToCart([line(1, 5, 2)], line(2, 1, 0), 1)

    expect(result.items.map((item) => [item.product_id, item.qty])).toEqual([
      [1, 2],
      [2, 1],
    ])
  })

  it('adopts a newer, lower stock snapshot even when nothing is added', () => {
    const result = addToCart([line(1, 5, 5)], line(1, 2, 0), 1)

    expect(result.added).toBe(0)
    expect(result.items[0].stock).toBe(2)
    expect(result.items[0].qty).toBe(5)
  })
})

describe('setLineQty', () => {
  it('caps an increase at the available stock', () => {
    const result = setLineQty([line(1, 2, 1)], 1, 0, 9)

    expect(result[0].qty).toBe(2)
  })

  it('removes a line at zero', () => {
    expect(setLineQty([line(1, 2, 1)], 1, 0, 0)).toEqual([])
  })

  it('removes a line whose stock is gone', () => {
    expect(setLineQty([line(1, 0, 1)], 1, 0, 1)).toEqual([])
  })
})

describe('syncCartStock', () => {
  it('shrinks quantities that exceed the current stock', () => {
    const items = [line(1, 5, 4), line(2, 3, 1)]

    const result = syncCartStock(items, [
      { id: 1, stock: 2 },
      { id: 2, stock: 3 },
    ])

    expect(result.adjusted).toBe(1)
    expect(result.removed).toBe(0)
    expect(result.items.map((item) => item.qty)).toEqual([2, 1])
    expect(result.items[0].stock).toBe(2)
  })

  it('removes lines that sold out while sitting in the bag', () => {
    const result = syncCartStock([line(1, 2, 1), line(2, 2, 1)], [
      { id: 1, stock: 0 },
      { id: 2, stock: 2 },
    ])

    expect(result.removed).toBe(1)
    expect(result.items.map((item) => item.product_id)).toEqual([2])
  })

  it('removes lines an admin hid even when they still have stock', () => {
    const result = syncCartStock([line(1, 5, 1), line(2, 5, 1)], [
      { id: 1, stock: 5, available: false },
      { id: 2, stock: 5, available: true },
    ])

    expect(result.removed).toBe(1)
    expect(result.items.map((item) => item.product_id)).toEqual([2])
  })

  it('reprices lines when the catalogue price changed', () => {
    const items = [{ ...line(1, 5, 2), price: 129000 }]

    const result = syncCartStock(items, [{ id: 1, stock: 5, price: 150000 }])

    expect(result.repriced).toBe(1)
    expect(result.items[0].price).toBe(150000)
    expect(result.items[0].qty).toBe(2)
  })

  it('does not report a reprice when the price is unchanged', () => {
    const items = [{ ...line(1, 5, 2), price: 129000 }]

    const result = syncCartStock(items, [{ id: 1, stock: 5, price: 129000 }])

    expect(result.repriced).toBe(0)
    expect(result.items).toBe(items)
  })

  it('leaves lines alone when the catalogue does not mention them', () => {
    const items = [line(9, 0, 1)]

    const result = syncCartStock(items, [{ id: 1, stock: 5 }])

    expect(result.items).toBe(items)
    expect(result.adjusted).toBe(0)
    expect(result.removed).toBe(0)
  })

  it('returns the same array when nothing changed', () => {
    const items = [line(1, 2, 1)]

    expect(syncCartStock(items, [{ id: 1, stock: 2 }]).items).toBe(items)
  })
})

describe('syncCartStock with variants', () => {
  const sized = {
    id: 10,
    stock: 9,
    price: 89500,
    name: 'Parfum',
    weight_gram: 900,
    variants: [
      { id: 71, name: '30 ml', price: 89500, stock: 6, weight_gram: 650, available: true },
      { id: 72, name: '50 ml', price: 149000, stock: 3, weight_gram: 750, available: true },
    ],
  }

  it('drops a line saved before the product gained sizes', () => {
    const items: Line[] = [
      { product_id: 10, name: 'Parfum', price: 89500, qty: 1, weight_gram: 900, stock: 9 },
    ]

    const result = syncCartStock(items, [sized])

    expect(result.needsSize).toBe(1)
    expect(result.removed).toBe(0)
    expect(result.items).toHaveLength(0)
  })

  it('keeps one line per chosen size and reprices them independently', () => {
    const items: Line[] = [
      {
        product_id: 10,
        variant_id: 71,
        variant_name: '30 ml',
        name: 'Parfum',
        price: 80000,
        qty: 1,
        weight_gram: 650,
        stock: 6,
      },
      {
        product_id: 10,
        variant_id: 72,
        variant_name: '50 ml',
        name: 'Parfum',
        price: 140000,
        qty: 2,
        weight_gram: 750,
        stock: 3,
      },
    ]

    const result = syncCartStock(items, [sized])

    expect(result.needsSize).toBe(0)
    expect(result.removed).toBe(0)
    expect(result.repriced).toBe(2)
    expect(result.items).toHaveLength(2)
    expect(result.items.map((item) => [item.variant_id, item.price, item.qty])).toEqual([
      [71, 89500, 1],
      [72, 149000, 2],
    ])
  })

  it('still accepts a product that never had sizes', () => {
    const items: Line[] = [{ product_id: 11, name: 'Tote', qty: 1, stock: 5, weight_gram: 200 }]

    const result = syncCartStock(items, [
      { id: 11, stock: 5, name: 'Tote', price: 119000, weight_gram: 200 },
    ])

    expect(result.needsSize).toBe(0)
    expect(result.items).toHaveLength(1)
    expect(result.items[0].price).toBe(119000)
  })
})
