package staticiphttp

import "github.com/gin-gonic/gin"

// RegisterAdminRoutes 挂载后台静态 IP 管理路由（参数名 authorized 供 RBAC 覆盖测试静态扫描）。
func RegisterAdminRoutes(authorized gin.IRoutes, handler *AdminHandler) {
	if authorized == nil || handler == nil {
		panic("staticip admin routes: required dependency is nil")
	}
	authorized.GET("/static-ips/catalog/packages", handler.ListCatalogPackages)
	authorized.GET("/static-ips/catalog/products", handler.ListCatalogProducts)
	authorized.GET("/static-ips/catalog/areas", handler.ListCatalogAreas)
	authorized.GET("/static-ips/catalog/offers", handler.ListImportOffers)
	authorized.POST("/static-ips/catalog/import", handler.ImportOffers)
	authorized.GET("/static-ips/bindings/:sku_id", handler.GetBinding)
	authorized.POST("/static-ips/bindings", handler.BindSKU)
	authorized.GET("/static-ips/renew-plans", handler.ListRenewPlans)
	authorized.PUT("/static-ips/renew-plans", handler.SaveRenewPlans)
	authorized.GET("/static-ips", handler.ListInstances)
	authorized.GET("/static-ips/:id", handler.GetInstance)
	authorized.POST("/static-ips/:id/sync", handler.SyncInstance)
	authorized.POST("/static-ips/:id/reset-password", handler.ResetInstancePassword)
	authorized.POST("/static-ips/:id/release", handler.ReleaseInstance)
	authorized.POST("/static-ips/expiry-scan", handler.TriggerExpiryScan)
	authorized.GET("/static-ips/manual/instances", handler.ListManualInstances)
	authorized.POST("/static-ips/manual/instances", handler.CreateManualInstance)
	authorized.POST("/static-ips/manual/instances/batch-import", handler.BatchImportManualInstances)
	authorized.POST("/static-ips/manual/instances/batch-assign", handler.BatchAssignManualInstances)
	authorized.PUT("/static-ips/manual/instances/:id", handler.UpdateManualInstance)
	authorized.POST("/static-ips/manual/instances/:id/assign", handler.AssignManualInstance)
	authorized.POST("/static-ips/manual/instances/:id/reclaim", handler.ReclaimManualInstance)
	authorized.GET("/static-ips/manual/templates", handler.ListManualTemplates)
	authorized.POST("/static-ips/manual/templates", handler.CreateManualTemplate)
	authorized.PUT("/static-ips/manual/templates/:id", handler.UpdateManualTemplate)
	authorized.DELETE("/static-ips/manual/templates/:id", handler.DeleteManualTemplate)
	authorized.POST("/static-ips/manual/fulfill-order", handler.FulfillOrderFromManualPool)
	authorized.GET("/static-ips/manual/renewals", handler.ListManualRenewals)
	authorized.GET("/static-ips/manual/renewals/:id", handler.GetManualRenewal)
	authorized.POST("/static-ips/manual/renewals/:id/confirm", handler.ConfirmManualRenewal)
	authorized.POST("/static-ips/manual/renewals/:id/fail", handler.FailManualRenewal)
}

// RegisterUserRoutes 挂载前台会员“我的静态 IP”路由。
func RegisterUserRoutes(user gin.IRoutes, handler *UserHandler) {
	if user == nil || handler == nil {
		panic("staticip user routes: required dependency is nil")
	}
	user.GET("/static-ips", handler.ListMyInstances)
	user.GET("/static-ips/summary", handler.GetMySummary)
	user.GET("/static-ips/:id", handler.GetMyInstance)
	user.PATCH("/static-ips/:id/note", handler.UpdateMyInstanceNote)
	user.POST("/static-ips/:id/sync", handler.SyncMyInstance)
	user.POST("/static-ips/:id/reset-password", handler.ResetMyInstancePassword)
	user.POST("/static-ips/:id/change-bandwidth-quote", handler.QuoteMyInstanceBandwidthChange)
	user.POST("/static-ips/:id/change-bandwidth-orders", handler.CreateMyInstanceBandwidthChangeOrder)
	user.POST("/static-ips/renew-orders", handler.CreateRenewOrder)
}
