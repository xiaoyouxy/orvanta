package staticipsupplyhttp

import "github.com/gin-gonic/gin"

// RegisterPublicRoutes registers storefront static IP catalog routes under /api/v1/public.
func RegisterPublicRoutes(public gin.IRoutes, handler *PublicHandler) {
	if public == nil || handler == nil {
		panic("staticipsupply public routes: required dependency is nil")
	}
	public.GET("/static-ips/catalog", handler.GetCatalog)
}

// RegisterAdminRoutes registers admin static IP supply management routes under /api/v1/admin.
func RegisterAdminRoutes(authorized gin.IRoutes, handler *AdminHandler) {
	if authorized == nil || handler == nil {
		panic("staticipsupply admin routes: required dependency is nil")
	}
	authorized.GET("/static-ips/lines", handler.ListProductLines)
	authorized.GET("/static-ips/lines/:id", handler.GetProductLine)
	authorized.POST("/static-ips/lines", handler.CreateProductLine)
	authorized.PUT("/static-ips/lines", handler.UpdateProductLine)
	authorized.PUT("/static-ips/lines/:id", handler.UpdateProductLine)
	authorized.GET("/static-ips/hot-countries", handler.GetHotCountries)
	authorized.PUT("/static-ips/hot-countries", handler.SaveHotCountries)
	authorized.GET("/static-ips/routes", handler.ListRoutes)
	authorized.PUT("/static-ips/routes", handler.UpsertRoute)
	authorized.PUT("/static-ips/routes/:id", handler.UpdateRoute)
	authorized.POST("/static-ips/routes/:id/reset-circuit", handler.ResetRouteCircuit)
	authorized.POST("/static-ips/offers/sync", handler.SyncOffers)
	authorized.POST("/static-ips/reprice/preview", handler.PreviewReprice)
	authorized.POST("/static-ips/reprice/apply", handler.ApplyReprice)
	authorized.GET("/static-ips/supply/renew-plans", handler.ListRenewPlans)
	authorized.POST("/static-ips/supply/renew-plans", handler.CreateRenewPlan)
	authorized.PUT("/static-ips/supply/renew-plans/:id", handler.UpdateRenewPlan)
}
