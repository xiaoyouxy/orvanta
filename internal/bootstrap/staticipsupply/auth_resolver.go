package staticipsupplybootstrap

import (
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/identity/jwttoken"
	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

// NewOptionalUserResolver parses an optional Bearer user JWT on public storefront endpoints.
// Missing, invalid, revoked, or cross-tenant tokens degrade cleanly to anonymous (0, 0).
func NewOptionalUserResolver(secretKey string, userStore usercontract.Store) staticipsupplyhttp.OptionalUserResolver {
	return func(c *gin.Context) (uint, uint) {
		if secretKey == "" || userStore == nil || c == nil {
			return 0, 0
		}
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if authHeader == "" {
			return 0, 0
		}
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" || strings.TrimSpace(parts[1]) == "" {
			return 0, 0
		}

		parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
		claims := &userauthapp.UserJWTClaims{}
		token, err := parser.ParseWithClaims(parts[1], claims, func(_ *jwt.Token) (any, error) {
			return []byte(secretKey), nil
		})
		if err != nil || !token.Valid || claims.UserID == 0 || !jwttoken.IsAccessType(claims.Typ) {
			return 0, 0
		}
		if claims.ResellerID != resellercontract.RequestResellerID(c.Request.Context()) {
			return 0, 0
		}

		user, err := userStore.GetByID(claims.UserID)
		if err != nil || user == nil || !strings.EqualFold(strings.TrimSpace(user.Status), constants.UserStatusActive) {
			return 0, 0
		}
		if claims.TokenVersion != user.TokenVersion {
			return 0, 0
		}
		if user.TokenInvalidBefore != nil {
			if claims.IssuedAt == nil || claims.IssuedAt.Time.Truncate(time.Second).Before(user.TokenInvalidBefore.Truncate(time.Second)) {
				return 0, 0
			}
		}
		return user.ID, user.MemberLevelID
	}
}
