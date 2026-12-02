// Package web holds storefront assets that are also reused server-side.
package web

import _ "embed"

// SolvunWordmark is the metallic Solvun wordmark used in the storefront footer.
//
//go:embed public/images/brand/solvun-wordmark-sm.png
var SolvunWordmark []byte
