package affiliatebootstrap

import (
	"github.com/dujiao-next/internal/app/container"
	affiliatetransport "github.com/dujiao-next/internal/modules/affiliate/transport/http"
)

func NewStorefrontHandler(c *container.Container) *affiliatetransport.Handler {
	return affiliatetransport.NewHandler(c.AffiliateService)
}

func NewAdminHandler(c *container.Container) *affiliatetransport.AdminHandler {
	handler := affiliatetransport.NewAdminHandler(c.AffiliateService)
	handler.SetAuditRecorder(c.AuthzAuditService)
	return handler
}

func NewChannelHandler(c *container.Container) *affiliatetransport.ChannelHandler {
	return affiliatetransport.NewChannelHandler(
		c.AffiliateService,
		affiliateChannelUserAdapter{auth: c.UserAuthService},
		c.SettingService,
	)
}
