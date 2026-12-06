package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/middleware"
	"golearn/session"
)

// Public limits. One window for every route keeps the table easy to reason
// about; the numbers reflect how often a real shopper can hit each endpoint.
const (
	rateWindow = time.Minute

	// Checkout is the expensive path: stock reservation plus a Midtrans call.
	orderLimit     = 5
	cancelLimit    = 5
	invoiceLimit   = 10
	shippingLimit  = 20
	trackingLimit  = 10
	orderViewLimit = 30
	pageLimit      = 60
	cartLimit      = 60
	catalogLimit   = 120
	// Webhooks are retried by the providers, so the limit is generous: it caps
	// amplification, not normal traffic.
	webhookLimit = 120
	// Behaviour events are batched by the storefront; this caps abuse without
	// dropping normal browsing.
	analyticsLimit = 120
)

// BuildVersion is the commit the running binary was built from. CI injects it
// with -ldflags "-X golearn/routes.BuildVersion=<sha>" so a deploy can prove the
// new binary is the one answering /health. Local builds keep "dev".
var BuildVersion = "dev"

// SetupRoutes sets up the routes for the Fiber application
func SetupRoutes(app *fiber.App, ph *handler.ProductHandler, oh *handler.OrderHandler, sh *handler.ShippingHandler, sc *handler.StoreConfigHandler, ah *handler.AnalyticsHandler, eh *handler.ExperimentHandler, pfh *handler.PaymentFeeHandler, adminAuth *handler.AdminAuthHandler, adminSessions *session.Store, rateLimitEnabled bool) {
	limits := middleware.RateLimits{Enabled: rateLimitEnabled}

	// health check for deploys and uptime probes
	app.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "service": "golearn", "build": BuildVersion})
	})

	// public storefront
	app.Get("/store/config", limits.Handler(pageLimit, rateWindow), sc.Get)
	app.Get("/products", limits.Handler(catalogLimit, rateWindow), ph.GetProducts)
	app.Get("/products/:id", limits.Handler(catalogLimit, rateWindow), ph.GetProductByID)
	app.Get("/categories", limits.Handler(catalogLimit, rateWindow), ph.GetCategories)
	app.Post("/cart", limits.Handler(cartLimit, rateWindow), ph.AddToCart)

	app.Post("/shipping/rates", limits.Handler(shippingLimit, rateWindow), sh.Rates)
	app.Post("/events", limits.Handler(analyticsLimit, rateWindow), ah.Record)
	app.Post("/experiments/assign", limits.Handler(analyticsLimit, rateWindow), eh.Assign)
	app.Post("/experiments/exposure", limits.Handler(analyticsLimit, rateWindow), eh.Expose)
	app.Get("/shipping/policy", limits.Handler(pageLimit, rateWindow), sh.GetPolicy)

	// Providers call these; both handlers verify the state with the provider
	// before touching an order.
	app.Post("/shipping/notification", limits.Handler(webhookLimit, rateWindow), oh.ShippingNotification)
	app.Post("/orders/notification", limits.Handler(webhookLimit, rateWindow), oh.Notification)

	// customer-facing pages (HTML)
	app.Get("/order/:id", limits.Handler(pageLimit, rateWindow), oh.OrderPageView)
	app.Get("/track", limits.Handler(orderViewLimit, rateWindow), oh.TrackPageView)
	app.Post("/track", limits.Handler(trackingLimit, rateWindow), oh.TrackPageView)

	app.Post("/orders", limits.Handler(orderLimit, rateWindow), oh.CreateOrder)
	app.Get("/orders/:id", limits.Handler(orderViewLimit, rateWindow), oh.GetOrderByID)
	app.Get("/orders/:id/invoice.pdf", limits.Handler(invoiceLimit, rateWindow), oh.DownloadInvoice)
	app.Post("/orders/:id/cancel", limits.Handler(cancelLimit, rateWindow), oh.CancelOrder)

	// admin session endpoints are public; they are registered before the admin
	// group so the auth middleware never applies to them. Sign-in has its own
	// limiter inside the handler.
	app.Post("/admin/session", adminAuth.Login)
	app.Get("/admin/session", adminAuth.Session)
	app.Delete("/admin/session", adminAuth.Logout)

	// admin only
	admin := app.Group("/admin", middleware.AdminAuth(adminSessions))
	admin.Get("/stats", oh.GetStats)
	admin.Get("/analytics", ah.Summary)
	admin.Get("/analytics/shipping", ah.Shipping)
	admin.Get("/analytics/shipping-model", ah.ShippingCostModel)
	admin.Get("/analytics/products", ah.Products)
	admin.Get("/analytics/funnel", ah.ProductFunnel)
	admin.Get("/experiments", eh.List)
	admin.Post("/experiments", eh.Create)
	admin.Patch("/experiments/:key", eh.UpdateStatus)
	admin.Get("/experiments/:key/report", eh.Report)
	admin.Get("/shipping", sh.GetSettings)
	admin.Put("/shipping", sh.UpdateSettings)
	admin.Get("/shipping/policies", sh.ListPolicies)
	admin.Post("/shipping/policies", sh.CreatePolicy)
	admin.Patch("/shipping/policies/:id", sh.SetPolicyActive)
	admin.Post("/shipping/policies/:id/rollback", sh.RollbackPolicy)
	admin.Get("/shipping/audit", sh.PolicyAudit)
	admin.Post("/shipping/kill", sh.KillSwitch)
	admin.Get("/payment-fees", pfh.Get)
	admin.Put("/payment-fees", pfh.Update)
	admin.Get("/orders", oh.GetOrders)
	admin.Get("/orders/:id", oh.AdminGetOrderByID)
	admin.Get("/orders/:id/invoice.pdf", oh.AdminInvoice)
	admin.Post("/orders/:id/cancel", oh.AdminCancelOrder)
	admin.Post("/orders/:id/shipment", oh.RetryShipment)
	admin.Post("/orders/:id/refund", oh.RefundOrder)
	admin.Get("/products", ph.GetAllProducts)
	admin.Get("/categories", ph.GetCategories)
	admin.Post("/categories", ph.CreateCategory)
	admin.Patch("/categories/:id", ph.UpdateCategory)
	admin.Delete("/categories/:id", ph.DeleteCategory)
	admin.Put("/categories/:id/products", ph.SetCategoryProducts)
	admin.Post("/products", ph.CreateProduct)
	admin.Post("/products/images", ph.UploadProductImage)
	admin.Patch("/products/:id", ph.UpdateProduct)
	admin.Delete("/products/:id", ph.DeleteProduct)
}
