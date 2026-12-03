package application

import (
	"context"
	"strconv"
	"strings"

	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	telegramauthapp "github.com/dujiao-next/internal/modules/identity/telegramauth/application"
)

// StartTelegramOIDCInput 启动 Telegram OIDC 流程输入
type StartTelegramOIDCInput struct {
	Intent    string // "login" | "bind"
	UserID    uint
	Context   context.Context
	Affiliate AffiliateBindContext
}

// LoginWithTelegramOIDCInput Telegram OIDC 登录输入
type LoginWithTelegramOIDCInput struct {
	Code      string
	State     string
	Context   context.Context
	Affiliate AffiliateBindContext
}

// BindTelegramOIDCInput Telegram OIDC 绑定输入
type BindTelegramOIDCInput struct {
	UserID  uint
	Code    string
	State   string
	Context context.Context
}

// StartTelegramOIDC 生成 Telegram OIDC 授权 URL
func (s *Service) StartTelegramOIDC(input StartTelegramOIDCInput) (string, error) {
	if s.telegramAuthService == nil {
		return "", telegramauthapp.ErrTelegramAuthConfigInvalid
	}
	ctx := input.Context
	if ctx == nil {
		ctx = context.Background()
	}
	intent := input.Intent
	if intent != telegramauthapp.IntentLogin && intent != telegramauthapp.IntentBind {
		return "", telegramauthapp.ErrTelegramAuthPayloadInvalid
	}
	var extra map[string]string
	if intent == telegramauthapp.IntentLogin {
		extra = map[string]string{}
		if c := strings.TrimSpace(input.Affiliate.Code); c != "" {
			extra["ac"] = c
		}
		if v := strings.TrimSpace(input.Affiliate.VisitorKey); v != "" {
			extra["av"] = v
		}
		if input.Affiliate.ResellerID > 0 {
			extra["rid"] = strconv.FormatUint(uint64(input.Affiliate.ResellerID), 10)
		}
		if len(extra) == 0 {
			extra = nil
		}
	}
	return s.telegramAuthService.StartOIDCLoginWithExtra(ctx, intent, input.UserID, extra)
}

// LoginWithTelegramOIDC 通过 Telegram OIDC 回调登录
func (s *Service) LoginWithTelegramOIDC(input LoginWithTelegramOIDCInput) (*UserLoginResult, error) {
	if s.telegramAuthService == nil || s.userOAuthIdentityRepo == nil {
		return nil, telegramauthapp.ErrTelegramAuthConfigInvalid
	}
	ctx := input.Context
	if ctx == nil {
		ctx = context.Background()
	}
	verified, intent, _, extra, err := s.telegramAuthService.CompleteOIDCLoginWithExtra(ctx, input.Code, input.State)
	if err != nil {
		return nil, err
	}
	if intent != telegramauthapp.IntentLogin {
		return nil, telegramauthapp.ErrTelegramAuthPayloadInvalid
	}
	aff := input.Affiliate
	if extra != nil {
		if c := strings.TrimSpace(extra["ac"]); c != "" {
			aff.Code = c
		}
		if v := strings.TrimSpace(extra["av"]); v != "" {
			aff.VisitorKey = v
		}
		if ridStr := strings.TrimSpace(extra["rid"]); ridStr != "" {
			if parsed, parseErr := strconv.ParseUint(ridStr, 10, 64); parseErr == nil && parsed > 0 {
				aff.ResellerID = uint(parsed)
			}
		}
	}
	return s.loginVerifiedTelegram(verified, "", aff)
}

// BindTelegramOIDC 通过 Telegram OIDC 回调绑定当前用户
func (s *Service) BindTelegramOIDC(input BindTelegramOIDCInput) (*externalidentitydomain.Identity, error) {
	if input.UserID == 0 {
		return nil, ErrNotFound
	}
	if s.telegramAuthService == nil || s.userOAuthIdentityRepo == nil {
		return nil, telegramauthapp.ErrTelegramAuthConfigInvalid
	}
	ctx := input.Context
	if ctx == nil {
		ctx = context.Background()
	}
	verified, intent, userID, err := s.telegramAuthService.CompleteOIDCLogin(ctx, input.Code, input.State)
	if err != nil {
		return nil, err
	}
	if intent != telegramauthapp.IntentBind || userID != input.UserID {
		return nil, telegramauthapp.ErrTelegramAuthPayloadInvalid
	}
	return s.bindVerifiedTelegram(input.UserID, verified)
}
