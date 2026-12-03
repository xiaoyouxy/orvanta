package integrationtest

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	googleauthapp "github.com/dujiao-next/internal/modules/identity/googleauth/application"
	invitecodeapp "github.com/dujiao-next/internal/modules/identity/invitecode/application"
	invitecodedomain "github.com/dujiao-next/internal/modules/identity/invitecode/domain"
	invitecodestore "github.com/dujiao-next/internal/modules/identity/invitecode/infrastructure/gormstore"
	telegramauthapp "github.com/dujiao-next/internal/modules/identity/telegramauth/application"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	"github.com/golang-jwt/jwt/v5"

	"gorm.io/gorm"
)

func setupInviteOnlyService(t *testing.T) (*userauthapp.Service, *gorm.DB) {
	t.Helper()
	svc, settings, db := setupTelegramOAuthTestService(t)
	if err := db.AutoMigrate(&invitecodedomain.InviteCode{}); err != nil {
		t.Fatalf("migrate invite codes: %v", err)
	}
	svc.SetInviteCodeChecker(invitecodeapp.NewService(invitecodestore.New(db)))
	if _, err := settings.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
		constants.SettingFieldRegistrationEnabled:      true,
		constants.SettingFieldEmailVerificationEnabled: false,
		constants.SettingFieldRegistrationInviteOnly:   true,
	}); err != nil {
		t.Fatalf("enable invite-only registration: %v", err)
	}
	return svc, db
}

func createInviteCode(t *testing.T, db *gorm.DB, code string, maxUses int) {
	t.Helper()
	if err := db.Create(&invitecodedomain.InviteCode{Code: code, MaxUses: maxUses, Status: invitecodedomain.StatusActive}).Error; err != nil {
		t.Fatalf("create invite code: %v", err)
	}
}

func countUsers(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&userdomain.User{}).Count(&count).Error; err != nil {
		t.Fatalf("count users: %v", err)
	}
	return count
}

func tgIdentity(id string) *telegramauthapp.IdentityVerified {
	return &telegramauthapp.IdentityVerified{Provider: constants.UserOAuthProviderTelegram, ProviderUserID: id, Username: "tg_" + id, AuthAt: time.Now()}
}

// 邀请注册模式下，任何会新建用户的入口在没有邀请码时都不得落库。
func TestInviteOnlyEveryEntryRejectsNewUserWithoutCode(t *testing.T) {
	svc, db := setupInviteOnlyService(t)

	if _, _, _, err := svc.Register("new@example.com", "Secret123", "", "", true, false); !errors.Is(err, userauthapp.ErrInviteCodeRequired) {
		t.Fatalf("email register: want ErrInviteCodeRequired, got %v", err)
	}
	if _, _, _, err := svc.Register("new@example.com", "Secret123", "", "NOPE", true, false); !errors.Is(err, userauthapp.ErrInviteCodeInvalid) {
		t.Fatalf("email register with bad code: want ErrInviteCodeInvalid, got %v", err)
	}
	// Google 一键登录与跳转登录、Telegram Widget/MiniApp/OIDC 最终都汇入这两个入口。
	googleRes, err := svc.LoginVerifiedGoogle(verifiedGoogleIdentity("new@gmail.com", "google-invite-1", true))
	if err != nil || googleRes == nil || !googleRes.InviteRequired || googleRes.InviteTicket == "" || googleRes.Token != "" {
		t.Fatalf("google login: want invite ticket without token, got %+v err=%v", googleRes, err)
	}
	tgRes, err := svc.LoginVerifiedTelegram(tgIdentity("70001"))
	if err != nil || tgRes == nil || !tgRes.InviteRequired || tgRes.Token != "" {
		t.Fatalf("telegram login: want invite ticket without token, got %+v err=%v", tgRes, err)
	}
	// Bot 渠道（含下单、钱包、礼品卡、推广等隐式开通）统一走 ProvisionTelegramChannelIdentity。
	if _, _, _, err := svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{ChannelUserID: "70002"}); !errors.Is(err, userauthapp.ErrInviteCodeRequired) {
		t.Fatalf("bot provision: want ErrInviteCodeRequired, got %v", err)
	}

	if n := countUsers(t, db); n != 0 {
		t.Fatalf("no user may be created without an invite code, got %d", n)
	}
	var identities int64
	db.Table("user_oauth_identities").Count(&identities)
	if identities != 0 {
		t.Fatalf("no identity may be created without an invite code, got %d", identities)
	}
}

func TestInviteOnlyTicketCompletesRegistrationOnce(t *testing.T) {
	svc, db := setupInviteOnlyService(t)
	createInviteCode(t, db, "ONCE2026", 1)

	res, err := svc.LoginVerifiedGoogle(verifiedGoogleIdentity("ticket@gmail.com", "google-invite-2", true))
	if err != nil || !res.InviteRequired {
		t.Fatalf("expected invite ticket, got %+v err=%v", res, err)
	}
	ticket := res.InviteTicket

	if _, err := svc.CompleteInviteRegistration(context.Background(), ticket+"x", "ONCE2026"); !errors.Is(err, userauthapp.ErrInviteTicketInvalid) {
		t.Fatalf("tampered ticket: want ErrInviteTicketInvalid, got %v", err)
	}
	if _, err := svc.CompleteInviteRegistration(context.Background(), ticket, "WRONG"); !errors.Is(err, userauthapp.ErrInviteCodeInvalid) {
		t.Fatalf("wrong code: want ErrInviteCodeInvalid, got %v", err)
	}
	// 码大小写不敏感；错误码后同一票据可重试。
	done, err := svc.CompleteInviteRegistration(context.Background(), ticket, "once2026")
	if err != nil || done == nil || done.User == nil || done.Token == "" {
		t.Fatalf("complete registration: %+v err=%v", done, err)
	}
	if done.User.InviteCodeID == nil {
		t.Fatalf("user must record its invite code")
	}
	var code invitecodedomain.InviteCode
	db.Where("code = ?", "ONCE2026").First(&code)
	if code.UsedCount != 1 || *done.User.InviteCodeID != code.ID {
		t.Fatalf("invite code not consumed correctly: %+v user=%+v", code, done.User)
	}

	// 账号建好后票据即失效，不能当作登录凭证重放。
	if _, err := svc.CompleteInviteRegistration(context.Background(), ticket, "ONCE2026"); !errors.Is(err, userauthapp.ErrInviteTicketInvalid) {
		t.Fatalf("replayed ticket: want ErrInviteTicketInvalid, got %v", err)
	}
	// 已有账号再登录无需邀请码。
	again, err := svc.LoginVerifiedGoogle(verifiedGoogleIdentity("ticket@gmail.com", "google-invite-2", true))
	if err != nil || again.InviteRequired || again.Token == "" {
		t.Fatalf("existing user login must not need a code: %+v err=%v", again, err)
	}

	// 名额用完后其他新用户同码失败，且不落库。
	tgRes, _ := svc.LoginVerifiedTelegram(tgIdentity("70003"))
	if _, err := svc.CompleteInviteRegistration(context.Background(), tgRes.InviteTicket, "ONCE2026"); !errors.Is(err, userauthapp.ErrInviteCodeInvalid) {
		t.Fatalf("exhausted code: want ErrInviteCodeInvalid, got %v", err)
	}
	if n := countUsers(t, db); n != 1 {
		t.Fatalf("exhausted code must not create users, got %d", n)
	}
}

// Telegram（Widget/MiniApp/OIDC）新用户凭票据补填邀请码后建号并绑定身份，之后登录无需再填码。
func TestInviteOnlyTelegramTicketCompletesRegistration(t *testing.T) {
	svc, db := setupInviteOnlyService(t)
	createInviteCode(t, db, "TGCODE", 1)

	res, err := svc.LoginVerifiedTelegram(tgIdentity("70006"))
	if err != nil || !res.InviteRequired || res.InviteTicket == "" {
		t.Fatalf("expected invite ticket, got %+v err=%v", res, err)
	}
	done, err := svc.CompleteInviteRegistration(context.Background(), res.InviteTicket, "TGCODE")
	if err != nil || done == nil || done.User == nil || done.Token == "" || done.User.InviteCodeID == nil {
		t.Fatalf("complete telegram registration: %+v err=%v", done, err)
	}
	var identities int64
	db.Table("user_oauth_identities").Where("provider = ? AND provider_user_id = ? AND user_id = ?", constants.UserOAuthProviderTelegram, "70006", done.User.ID).Count(&identities)
	if identities != 1 {
		t.Fatalf("telegram identity must be bound to the new user, got %d", identities)
	}
	again, err := svc.LoginVerifiedTelegram(tgIdentity("70006"))
	if err != nil || again.InviteRequired || again.Token == "" || again.User.ID != done.User.ID {
		t.Fatalf("existing telegram user login must not need a code: %+v err=%v", again, err)
	}
}

func TestInviteOnlyCodeLimitsAndOtherEntries(t *testing.T) {
	svc, db := setupInviteOnlyService(t)
	createInviteCode(t, db, "TEAM", 2)
	createInviteCode(t, db, "OFF", 0)
	db.Model(&invitecodedomain.InviteCode{}).Where("code = ?", "OFF").Update("status", invitecodedomain.StatusDisabled)

	if _, _, _, err := svc.Register("off@example.com", "Secret123", "", "OFF", true, false); !errors.Is(err, userauthapp.ErrInviteCodeInvalid) {
		t.Fatalf("disabled code: want ErrInviteCodeInvalid, got %v", err)
	}
	if _, _, _, err := svc.Register("a@example.com", "Secret123", "", "TEAM", true, false); err != nil {
		t.Fatalf("email register with code: %v", err)
	}
	if _, _, created, err := svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{ChannelUserID: "70004", InviteCode: "TEAM"}); err != nil || !created {
		t.Fatalf("bot provision with code: created=%v err=%v", created, err)
	}
	if _, _, _, err := svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{ChannelUserID: "70005", InviteCode: "TEAM"}); !errors.Is(err, userauthapp.ErrInviteCodeInvalid) {
		t.Fatalf("third use of a 2-use code: want ErrInviteCodeInvalid, got %v", err)
	}
	// 已开通的 Bot 用户后续隐式调用无需再带码。
	if _, _, created, err := svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{ChannelUserID: "70004"}); err != nil || created {
		t.Fatalf("existing bot user: created=%v err=%v", created, err)
	}
	if n := countUsers(t, db); n != 2 {
		t.Fatalf("want 2 users, got %d", n)
	}
}

// 邀请模式下注册验证码接口先校验邀请码，防止被用来向任意邮箱发信。
func TestInviteOnlySendVerifyCodeRequiresUsableCode(t *testing.T) {
	svc, settings, db := newRegistrationDomainPolicyAuthService(t)
	if err := db.AutoMigrate(&invitecodedomain.InviteCode{}); err != nil {
		t.Fatalf("migrate invite codes: %v", err)
	}
	svc.SetInviteCodeChecker(invitecodeapp.NewService(invitecodestore.New(db)))
	if _, err := settings.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
		constants.SettingFieldRegistrationEnabled:    true,
		constants.SettingFieldRegistrationInviteOnly: true,
	}); err != nil {
		t.Fatalf("enable invite-only registration: %v", err)
	}
	createInviteCode(t, db, "MAIL", 1)
	ctx := context.Background()
	if err := svc.SendVerifyCode(ctx, "a@example.com", constants.VerifyPurposeRegister, constants.LocaleZhCN, ""); !errors.Is(err, userauthapp.ErrInviteCodeRequired) {
		t.Fatalf("no code: want ErrInviteCodeRequired, got %v", err)
	}
	if err := svc.SendVerifyCode(ctx, "a@example.com", constants.VerifyPurposeRegister, constants.LocaleZhCN, "BAD"); !errors.Is(err, userauthapp.ErrInviteCodeInvalid) {
		t.Fatalf("bad code: want ErrInviteCodeInvalid, got %v", err)
	}
	if err := svc.SendVerifyCode(ctx, "a@example.com", constants.VerifyPurposeRegister, constants.LocaleZhCN, "mail"); err != nil {
		t.Fatalf("valid code: %v", err)
	}
	var code invitecodedomain.InviteCode
	db.Where("code = ?", "MAIL").First(&code)
	if code.UsedCount != 0 {
		t.Fatalf("sending a verify code must not consume the invite code")
	}
}

type recordedAffiliateBind struct {
	UserID     uint
	Code       string
	VisitorKey string
}

type stubAffiliateBinder struct {
	calls []recordedAffiliateBind
	err   error
}

func (b *stubAffiliateBinder) BindReferralOnRegister(userID uint, rawCode, rawVisitorKey string) error {
	b.calls = append(b.calls, recordedAffiliateBind{UserID: userID, Code: rawCode, VisitorKey: rawVisitorKey})
	return b.err
}

type memGoogleRedirectStore struct {
	intents  map[string]userauthapp.GoogleRedirectIntent
	handoffs map[string]userauthapp.GoogleRedirectHandoff
}

func newMemGoogleRedirectStore() *memGoogleRedirectStore {
	return &memGoogleRedirectStore{
		intents:  map[string]userauthapp.GoogleRedirectIntent{},
		handoffs: map[string]userauthapp.GoogleRedirectHandoff{},
	}
}

func (s *memGoogleRedirectStore) PutIntent(_ context.Context, state string, intent userauthapp.GoogleRedirectIntent, _ time.Duration) error {
	s.intents[state] = intent
	return nil
}

func (s *memGoogleRedirectStore) TakeIntent(_ context.Context, state string) (*userauthapp.GoogleRedirectIntent, error) {
	v, ok := s.intents[state]
	if !ok {
		return nil, nil
	}
	delete(s.intents, state)
	return &v, nil
}

func (s *memGoogleRedirectStore) PutHandoff(_ context.Context, handle string, handoff userauthapp.GoogleRedirectHandoff, _ time.Duration) error {
	s.handoffs[handle] = handoff
	return nil
}

func (s *memGoogleRedirectStore) TakeHandoff(_ context.Context, handle string) (*userauthapp.GoogleRedirectHandoff, error) {
	v, ok := s.handoffs[handle]
	if !ok {
		return nil, nil
	}
	delete(s.handoffs, handle)
	return &v, nil
}

func TestPR06AllRegistrationPathsAffiliateBindingAndResellerSkip(t *testing.T) {
	t.Run("email_bot_reseller_and_best_effort_error", func(t *testing.T) {
		svc, _, _ := setupTelegramOAuthTestService(t)
		binder := &stubAffiliateBinder{}
		svc.SetAffiliateReferralBinder(binder)

		u1, _, _, err := svc.RegisterWithAffiliate("aff-email@example.com", "VerifyPass123!", "", "", true, false, userauthapp.AffiliateBindContext{
			Code: "PARTNER1", VisitorKey: "vk-email",
		})
		if err != nil {
			t.Fatalf("email register: %v", err)
		}
		if len(binder.calls) != 1 || binder.calls[0].UserID != u1.ID || binder.calls[0].Code != "PARTNER1" || binder.calls[0].VisitorKey != "vk-email" {
			t.Fatalf("email register bind mismatch: %+v", binder.calls)
		}

		if _, _, _, err := svc.RegisterWithAffiliate("aff-reseller@example.com", "VerifyPass123!", "", "", true, false, userauthapp.AffiliateBindContext{
			Code: "PARTNER1", VisitorKey: "vk-reseller", ResellerID: 42,
		}); err != nil {
			t.Fatalf("reseller email register: %v", err)
		}
		if len(binder.calls) != 1 {
			t.Fatalf("reseller tenant registration must skip main-site affiliate binding, calls=%+v", binder.calls)
		}

		binder.err = errors.New("simulated binder outage")
		u3, _, _, err := svc.RegisterWithAffiliate("aff-err@example.com", "VerifyPass123!", "", "", true, false, userauthapp.AffiliateBindContext{
			Code: "PARTNER1",
		})
		if err != nil || u3 == nil {
			t.Fatalf("affiliate bind error must never fail user registration: user=%v err=%v", u3, err)
		}
		binder.err = nil

		uBot, _, created, err := svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{
			ChannelUserID: "880011",
			Username:      "bot_ref_user",
			AffiliateCode: "PARTNER1",
		})
		if err != nil || !created {
			t.Fatalf("bot provision: created=%v err=%v", created, err)
		}
		last := binder.calls[len(binder.calls)-1]
		if last.UserID != uBot.ID || last.Code != "PARTNER1" || last.VisitorKey != "channel:tg:880011" {
			t.Fatalf("bot provision must namespace channel_user_id as visitor_key: %+v", last)
		}
	})

	t.Run("google_popup_redirect_and_invite_two_step", func(t *testing.T) {
		priv, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		const kid = "pr06-g-kid"
		const clientID = "pr06-google-client-id"
		jwksBody, _ := json.Marshal(map[string]any{
			"keys": []map[string]string{{
				"kty": "RSA", "alg": "RS256", "use": "sig", "kid": kid,
				"n": base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes()),
			}},
		})
		jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(jwksBody)
		}))
		t.Cleanup(jwksSrv.Close)

		signGoogle := func(sub, email string) string {
			now := time.Now()
			tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
				"iss": "https://accounts.google.com", "aud": clientID, "sub": sub,
				"email": email, "email_verified": true, "name": "Google User",
				"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
			})
			tok.Header["kid"] = kid
			signed, err := tok.SignedString(priv)
			if err != nil {
				t.Fatal(err)
			}
			return signed
		}

		svc, settings, db := setupTelegramOAuthTestService(t)
		_ = db.AutoMigrate(&invitecodedomain.InviteCode{})
		svc.SetInviteCodeChecker(invitecodeapp.NewService(invitecodestore.New(db)))
		gSvc := googleauthapp.NewService(
			config.GoogleAuthConfig{Enabled: true, ClientID: clientID},
			googleauthapp.WithJWKSURL(jwksSrv.URL),
		)
		svc.SetGoogleAuthService(gSvc)
		redirectStore := newMemGoogleRedirectStore()
		svc.SetGoogleRedirectStore(redirectStore)
		binder := &stubAffiliateBinder{}
		svc.SetAffiliateReferralBinder(binder)

		resPopup, err := svc.LoginWithGoogle(userauthapp.LoginWithGoogleInput{
			Credential: signGoogle("g-sub-popup", "gpopup@gmail.com"),
			Context:    context.Background(),
			Affiliate:  userauthapp.AffiliateBindContext{Code: "GPOP1", VisitorKey: "vk-gpop"},
		})
		if err != nil || resPopup.User == nil {
			t.Fatalf("google popup login: %v", err)
		}
		if len(binder.calls) != 1 || binder.calls[0].UserID != resPopup.User.ID || binder.calls[0].Code != "GPOP1" || binder.calls[0].VisitorKey != "vk-gpop" {
			t.Fatalf("google popup bind mismatch: %+v", binder.calls)
		}

		mainTenant := userauthapp.GoogleRedirectTenant{Host: "shop.example.com", IsMain: true}
		intentCtx := userauthapp.WithAffiliateBindContext(context.Background(), userauthapp.AffiliateBindContext{Code: "GRED1", VisitorKey: "vk-gred"})
		state, err := svc.CreateGoogleRedirectIntent(intentCtx, userauthapp.GoogleRedirectFlowLogin, 0, mainTenant)
		if err != nil {
			t.Fatalf("CreateGoogleRedirectIntent: %v", err)
		}
		comp, err := svc.CompleteGoogleRedirect(context.Background(), state, signGoogle("g-sub-redir", "gredir@gmail.com"), mainTenant)
		if err != nil {
			t.Fatalf("CompleteGoogleRedirect: %v", err)
		}
		resRedir, err := svc.ExchangeGoogleRedirectLogin(context.Background(), comp.HandoffHandle, mainTenant)
		if err != nil || resRedir.User == nil {
			t.Fatalf("ExchangeGoogleRedirectLogin: %v", err)
		}
		if len(binder.calls) != 2 || binder.calls[1].UserID != resRedir.User.ID || binder.calls[1].Code != "GRED1" || binder.calls[1].VisitorKey != "vk-gred" {
			t.Fatalf("google redirect bind mismatch: %+v", binder.calls)
		}

		resellerTenant := userauthapp.GoogleRedirectTenant{Host: "r1.example.com", IsMain: false, HasResellerID: true, ResellerID: 7}
		rState, err := svc.CreateGoogleRedirectIntent(intentCtx, userauthapp.GoogleRedirectFlowLogin, 0, resellerTenant)
		if err != nil {
			t.Fatalf("reseller redirect intent: %v", err)
		}
		rComp, err := svc.CompleteGoogleRedirect(context.Background(), rState, signGoogle("g-sub-res", "gres@gmail.com"), resellerTenant)
		if err != nil {
			t.Fatalf("reseller redirect complete: %v", err)
		}
		if _, err := svc.ExchangeGoogleRedirectLogin(context.Background(), rComp.HandoffHandle, resellerTenant); err != nil {
			t.Fatalf("reseller redirect exchange: %v", err)
		}
		if len(binder.calls) != 2 {
			t.Fatalf("reseller google redirect must skip main-site bind: %+v", binder.calls)
		}

		_, _ = settings.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
			constants.SettingFieldRegistrationEnabled:    true,
			constants.SettingFieldRegistrationInviteOnly: true,
		})
		createInviteCode(t, db, "INVG1", 2)
		invRes, err := svc.LoginWithGoogle(userauthapp.LoginWithGoogleInput{
			Credential: signGoogle("g-sub-inv", "ginv@gmail.com"),
			Context:    context.Background(),
			Affiliate:  userauthapp.AffiliateBindContext{Code: "GINV1", VisitorKey: "vk-ginv"},
		})
		if err != nil || !invRes.InviteRequired || invRes.InviteTicket == "" {
			t.Fatalf("expected invite ticket, got %+v err=%v", invRes, err)
		}
		doneRes, err := svc.CompleteInviteRegistration(context.Background(), invRes.InviteTicket, "INVG1")
		if err != nil || doneRes.User == nil {
			t.Fatalf("CompleteInviteRegistration: %v", err)
		}
		if len(binder.calls) != 3 || binder.calls[2].UserID != doneRes.User.ID || binder.calls[2].Code != "GINV1" || binder.calls[2].VisitorKey != "vk-ginv" {
			t.Fatalf("invite two-step bind mismatch: %+v", binder.calls)
		}
	})

	t.Run("telegram_oidc_state_passthrough", func(t *testing.T) {
		priv, _ := rsa.GenerateKey(rand.Reader, 2048)
		const kid = "pr06-tg-kid"
		const botToken = "123456789:test-secret"
		const clientID = "123456789"
		jwksBody, _ := json.Marshal(map[string]any{
			"keys": []map[string]string{{
				"kty": "RSA", "alg": "RS256", "use": "sig", "kid": kid,
				"n": base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes()),
			}},
		})
		now := time.Now()
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": "https://oauth.telegram.org", "aud": clientID, "sub": "9912345",
			"id": 9912345, "name": "TG OIDC User", "preferred_username": "tgoidc",
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		})
		tok.Header["kid"] = kid
		idToken, _ := tok.SignedString(priv)
		oidcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/jwks" {
				_, _ = w.Write(jwksBody)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id_token": idToken})
		}))
		t.Cleanup(oidcSrv.Close)

		stateStore := map[string]string{}
		tgSvc := telegramauthapp.NewService(
			config.TelegramAuthConfig{
				Enabled:          true,
				BotUsername:      "mybot",
				BotToken:         botToken,
				ClientSecret:     "topsecret",
				OIDCRedirectURI:  "https://shop.example.com/auth/telegram/callback",
				ReplayTTLSeconds: 300,
			},
			telegramauthapp.WithReplaySetNX(func(context.Context, string, interface{}, time.Duration) (bool, error) {
				return true, nil
			}),
			telegramauthapp.WithOIDCEndpoints(oidcSrv.URL+"/auth", oidcSrv.URL+"/token", oidcSrv.URL+"/jwks"),
			telegramauthapp.WithOIDCStateStore(
				func(_ context.Context, k, v string, _ int) (bool, error) { stateStore[k] = v; return true, nil },
				func(_ context.Context, k string) (string, bool, error) {
					v, ok := stateStore[k]
					delete(stateStore, k)
					return v, ok, nil
				},
			),
		)
		svcOIDC, _, _ := setupTelegramOAuthTestService(t, tgSvc)
		binder := &stubAffiliateBinder{}
		svcOIDC.SetAffiliateReferralBinder(binder)

		authURL, err := svcOIDC.StartTelegramOIDC(userauthapp.StartTelegramOIDCInput{
			Intent:    telegramauthapp.IntentLogin,
			Context:   context.Background(),
			Affiliate: userauthapp.AffiliateBindContext{Code: "TGOIDC1", VisitorKey: "vk-tgoidc"},
		})
		if err != nil {
			t.Fatalf("StartTelegramOIDC: %v", err)
		}
		parsedURL, _ := url.Parse(authURL)
		state := parsedURL.Query().Get("state")
		res, err := svcOIDC.LoginWithTelegramOIDC(userauthapp.LoginWithTelegramOIDCInput{
			Code: "auth-code", State: state, Context: context.Background(),
		})
		if err != nil || res.User == nil {
			t.Fatalf("LoginWithTelegramOIDC: %v", err)
		}
		if len(binder.calls) != 1 || binder.calls[0].UserID != res.User.ID || binder.calls[0].Code != "TGOIDC1" || binder.calls[0].VisitorKey != "vk-tgoidc" {
			t.Fatalf("telegram oidc state bind mismatch: %+v", binder.calls)
		}
	})
}
