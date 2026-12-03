package affiliatehttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"

	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	auditlogapp "github.com/dujiao-next/internal/modules/auditlog/application"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// AdminService 是后台推广返利管理端口。
type AdminService interface {
	ListAdminUsers(filter affiliateapp.AdminProfileListFilter) ([]affiliateapp.AdminUserItem, int64, error)
	ListAdminCommissions(filter affiliateapp.AdminCommissionListFilter) ([]affiliatedomain.Commission, int64, error)
	ListAdminWithdraws(filter affiliateapp.AdminWithdrawListFilter) ([]affiliatedomain.WithdrawRequest, int64, error)
	UpdateAffiliateProfileStatus(profileID uint, status string) (*affiliatedomain.Profile, error)
	BatchUpdateAffiliateProfileStatus(profileIDs []uint, status string) (int64, error)
	UpdateAffiliateProfileConfig(profileID uint, input affiliateapp.ProfileConfigInput) (*affiliatedomain.Profile, error)
	BatchUpdateAffiliateProfileConfig(profileIDs []uint, input affiliateapp.ProfileConfigInput) (int64, error)
	ListAdminProfileReferrals(profileID uint, page, pageSize int, status string) ([]affiliateapp.AdminReferralItem, int64, error)
	GetAdminUserReferrer(userID uint) (*affiliateapp.AdminUserReferrer, error)
	SetAdminUserReferrer(userID uint, affiliateCode string) (*affiliateapp.AdminUserReferrer, error)
	ReviewWithdraw(adminID, withdrawID uint, action, reason string) (*affiliatedomain.WithdrawRequest, error)
}

type setUserReferrerRequest struct {
	AffiliateCode string `json:"affiliate_code"`
}

// AuditRecorder persists admin operational audit records.
type AuditRecorder interface {
	Record(input auditlogapp.AuthzRecord) error
}

type optionalDecimalField struct {
	Set   bool
	Value *money.Amount
}

func (f *optionalDecimalField) UnmarshalJSON(data []byte) error {
	f.Set = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		f.Value = nil
		return nil
	}
	var raw string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			f.Value = nil
			return nil
		}
	} else {
		raw = string(trimmed)
	}
	dec, err := decimal.NewFromString(raw)
	if err != nil {
		return fmt.Errorf("invalid decimal value")
	}
	v := money.FromDecimal(dec)
	f.Value = &v
	return nil
}

type optionalStringField struct {
	Set   bool
	Value string
}

func (f *optionalStringField) UnmarshalJSON(data []byte) error {
	f.Set = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		f.Value = ""
		return nil
	}
	return json.Unmarshal(trimmed, &f.Value)
}

type profileConfigRequest struct {
	CommissionRatePercent    optionalDecimalField `json:"commission_rate_percent"`
	CommissionCapAmount      optionalDecimalField `json:"commission_cap_amount"`
	OrderCommissionCapAmount optionalDecimalField `json:"order_commission_cap_amount"`
	RateNote                 optionalStringField  `json:"rate_note"`
}

func (r profileConfigRequest) toInput() affiliateapp.ProfileConfigInput {
	return affiliateapp.ProfileConfigInput{
		SetCommissionRatePercent:    r.CommissionRatePercent.Set,
		CommissionRatePercent:       r.CommissionRatePercent.Value,
		SetCommissionCapAmount:      r.CommissionCapAmount.Set,
		CommissionCapAmount:         r.CommissionCapAmount.Value,
		SetOrderCommissionCapAmount: r.OrderCommissionCapAmount.Set,
		OrderCommissionCapAmount:    r.OrderCommissionCapAmount.Value,
		SetRateNote:                 r.RateNote.Set,
		RateNote:                    r.RateNote.Value,
	}
}

type batchProfileConfigRequest struct {
	ProfileIDs               []uint               `json:"profile_ids" binding:"required"`
	CommissionRatePercent    optionalDecimalField `json:"commission_rate_percent"`
	CommissionCapAmount      optionalDecimalField `json:"commission_cap_amount"`
	OrderCommissionCapAmount optionalDecimalField `json:"order_commission_cap_amount"`
	RateNote                 optionalStringField  `json:"rate_note"`
}

func (r batchProfileConfigRequest) toInput() affiliateapp.ProfileConfigInput {
	return affiliateapp.ProfileConfigInput{
		SetCommissionRatePercent:    r.CommissionRatePercent.Set,
		CommissionRatePercent:       r.CommissionRatePercent.Value,
		SetCommissionCapAmount:      r.CommissionCapAmount.Set,
		CommissionCapAmount:         r.CommissionCapAmount.Value,
		SetOrderCommissionCapAmount: r.OrderCommissionCapAmount.Set,
		OrderCommissionCapAmount:    r.OrderCommissionCapAmount.Value,
		SetRateNote:                 r.RateNote.Set,
		RateNote:                    r.RateNote.Value,
	}
}

type profileStatusRequest struct {
	Status string `json:"status" binding:"required"`
}

type batchProfileStatusRequest struct {
	ProfileIDs []uint `json:"profile_ids" binding:"required"`
	Status     string `json:"status" binding:"required"`
}

type reviewWithdrawRequest struct {
	Reason string `json:"reason"`
}

// AdminHandler 处理后台推广返利管理请求。
type AdminHandler struct {
	svc   AdminService
	audit AuditRecorder
}

func NewAdminHandler(svc AdminService) *AdminHandler {
	if svc == nil {
		panic("affiliate admin handler: service is nil")
	}
	return &AdminHandler{svc: svc}
}

// SetAuditRecorder attaches an audit recorder for privileged admin mutations.
func (h *AdminHandler) SetAuditRecorder(audit AuditRecorder) {
	if h == nil {
		return
	}
	h.audit = audit
}

// ListAffiliateUsers 管理端推广用户列表
func (h *AdminHandler) ListAffiliateUsers(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	userID, _ := ginutil.ParseQueryUint(c.Query("user_id"), false)

	rows, total, err := h.svc.ListAdminUsers(affiliateapp.AdminProfileListFilter{
		Page:     page,
		PageSize: pageSize,
		UserID:   userID,
		Status:   strings.TrimSpace(c.Query("status")),
		Code:     strings.TrimSpace(c.Query("code")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		return
	}
	response.SuccessWithPage(c, rows, response.BuildPagination(page, pageSize, total))
}

// ListAffiliateCommissions 管理端佣金列表
func (h *AdminHandler) ListAffiliateCommissions(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	profileID, _ := ginutil.ParseQueryUint(c.Query("affiliate_profile_id"), false)

	rows, total, err := h.svc.ListAdminCommissions(affiliateapp.AdminCommissionListFilter{
		Page:               page,
		PageSize:           pageSize,
		AffiliateProfileID: profileID,
		OrderNo:            strings.TrimSpace(c.Query("order_no")),
		Status:             strings.TrimSpace(c.Query("status")),
		Keyword:            strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		return
	}
	response.SuccessWithPage(c, rows, response.BuildPagination(page, pageSize, total))
}

// ListAffiliateWithdraws 管理端提现审核列表
func (h *AdminHandler) ListAffiliateWithdraws(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	profileID, _ := ginutil.ParseQueryUint(c.Query("affiliate_profile_id"), false)

	rows, total, err := h.svc.ListAdminWithdraws(affiliateapp.AdminWithdrawListFilter{
		Page:               page,
		PageSize:           pageSize,
		AffiliateProfileID: profileID,
		Status:             strings.TrimSpace(c.Query("status")),
		Keyword:            strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		return
	}
	response.SuccessWithPage(c, rows, response.BuildPagination(page, pageSize, total))
}

// UpdateAffiliateUserStatus 管理端更新返利用户状态
func (h *AdminHandler) UpdateAffiliateUserStatus(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}

	var req profileStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}

	row, err := h.svc.UpdateAffiliateProfileStatus(id, strings.TrimSpace(req.Status))
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.bad_request", nil)
		case errors.Is(err, affiliateapp.ErrProfileStatusInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	response.Success(c, row)
}

// BatchUpdateAffiliateUserStatus 管理端批量更新返利用户状态
func (h *AdminHandler) BatchUpdateAffiliateUserStatus(c *gin.Context) {
	var req batchProfileStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	if len(req.ProfileIDs) == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	updated, err := h.svc.BatchUpdateAffiliateProfileStatus(req.ProfileIDs, strings.TrimSpace(req.Status))
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrProfileStatusInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	response.Success(c, gin.H{"updated": updated})
}

// UpdateAffiliateUserConfig updates per-promoter rate/cap/note configuration.
func (h *AdminHandler) UpdateAffiliateUserConfig(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req profileConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	input := req.toInput()
	row, err := h.svc.UpdateAffiliateProfileConfig(id, input)
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.bad_request", nil)
		case errors.Is(err, affiliateapp.ErrProfileConfigInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.affiliate_profile_config_invalid", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	h.recordAudit(c, "affiliate_profile_config_update", fmt.Sprintf("/admin/affiliates/users/%d/config", id), buildProfileConfigAuditDetail(input, gin.H{"profile_id": id}))
	response.Success(c, row)
}

// BatchUpdateAffiliateUserConfig batch-updates per-promoter rate/cap/note configuration.
func (h *AdminHandler) BatchUpdateAffiliateUserConfig(c *gin.Context) {
	var req batchProfileConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	if len(req.ProfileIDs) == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	input := req.toInput()
	updated, err := h.svc.BatchUpdateAffiliateProfileConfig(req.ProfileIDs, input)
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrProfileConfigInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.affiliate_profile_config_invalid", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	h.recordAudit(c, "affiliate_profile_config_batch_update", "/admin/affiliates/users/batch-config", buildProfileConfigAuditDetail(input, gin.H{"profile_ids": req.ProfileIDs, "updated": updated}))
	response.Success(c, gin.H{"updated": updated})
}

// ListAffiliateUserReferrals lists referred customers under an affiliate profile.
func (h *AdminHandler) ListAffiliateUserReferrals(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	page, pageSize := ginutil.ParsePagination(c)
	status := strings.TrimSpace(c.Query("status"))
	rows, total, err := h.svc.ListAdminProfileReferrals(id, page, pageSize, status)
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.bad_request", nil)
		case errors.Is(err, affiliateapp.ErrReferralStatusInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		}
		return
	}
	response.SuccessWithPage(c, rows, response.BuildPagination(page, pageSize, total))
}

// GetUserAffiliateReferrer returns a user's bound affiliate referrer.
func (h *AdminHandler) GetUserAffiliateReferrer(c *gin.Context) {
	userID, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	referrer, err := h.svc.GetAdminUserReferrer(userID)
	if err != nil {
		if errors.Is(err, affiliateapp.ErrNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.user_not_found", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		return
	}
	response.Success(c, referrer)
}

// SetUserAffiliateReferrer binds or unbinds a user's affiliate referrer and logs an audit entry.
func (h *AdminHandler) SetUserAffiliateReferrer(c *gin.Context) {
	userID, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req setUserReferrerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	before, _ := h.svc.GetAdminUserReferrer(userID)
	referrer, err := h.svc.SetAdminUserReferrer(userID, req.AffiliateCode)
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.user_not_found", nil)
		case errors.Is(err, affiliateapp.ErrCodeInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.affiliate_code_invalid", nil)
		case errors.Is(err, affiliateapp.ErrSelfReferralForbidden):
			ginutil.RespondError(c, response.CodeBadRequest, "error.affiliate_self_referral_forbidden", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	auditDetail := gin.H{
		"user_id": userID,
		"unbound": referrer == nil,
	}
	if before != nil {
		auditDetail["previous_affiliate_profile_id"] = before.AffiliateProfileID
		auditDetail["previous_affiliate_code"] = before.AffiliateCode
		auditDetail["previous_source"] = before.Source
	}
	if referrer != nil {
		auditDetail["affiliate_profile_id"] = referrer.AffiliateProfileID
		auditDetail["affiliate_code"] = referrer.AffiliateCode
	} else {
		auditDetail["affiliate_code"] = ""
	}
	h.recordAudit(c, "admin_user_affiliate_referrer_update", fmt.Sprintf("/admin/users/%d/affiliate-referrer", userID), auditDetail)
	response.Success(c, referrer)
}

func (h *AdminHandler) recordAudit(c *gin.Context, action, object string, detail gin.H) {
	if h == nil || h.audit == nil {
		return
	}
	method := "PATCH"
	if c.Request != nil && c.Request.Method != "" {
		method = c.Request.Method
	}
	_ = h.audit.Record(auditlogapp.AuthzRecord{
		OperatorAdminID:  c.GetUint("admin_id"),
		OperatorUsername: c.GetString("username"),
		Action:           action,
		Object:           object,
		Method:           method,
		RequestID:        strings.TrimSpace(c.GetString("request_id")),
		Detail:           jsonmap.JSON(detail),
	})
}

func buildProfileConfigAuditDetail(input affiliateapp.ProfileConfigInput, base gin.H) gin.H {
	if input.SetCommissionRatePercent {
		if input.CommissionRatePercent == nil {
			base["commission_rate_percent"] = nil
		} else {
			base["commission_rate_percent"] = input.CommissionRatePercent.String()
		}
	}
	if input.SetCommissionCapAmount {
		if input.CommissionCapAmount == nil {
			base["commission_cap_amount"] = nil
		} else {
			base["commission_cap_amount"] = input.CommissionCapAmount.String()
		}
	}
	if input.SetOrderCommissionCapAmount {
		if input.OrderCommissionCapAmount == nil {
			base["order_commission_cap_amount"] = nil
		} else {
			base["order_commission_cap_amount"] = input.OrderCommissionCapAmount.String()
		}
	}
	if input.SetRateNote {
		base["rate_note"] = strings.TrimSpace(input.RateNote)
	}
	return base
}

// RejectAffiliateWithdraw 拒绝提现申请
func (h *AdminHandler) RejectAffiliateWithdraw(c *gin.Context) {
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}

	var req reviewWithdrawRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	row, err := h.svc.ReviewWithdraw(adminID, id, constants.AffiliateWithdrawActionReject, req.Reason)
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.bad_request", nil)
		case errors.Is(err, affiliateapp.ErrWithdrawStatusInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	response.Success(c, row)
}

// PayAffiliateWithdraw 标记提现已支付
func (h *AdminHandler) PayAffiliateWithdraw(c *gin.Context) {
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	row, err := h.svc.ReviewWithdraw(adminID, id, constants.AffiliateWithdrawActionPay, "")
	if err != nil {
		switch {
		case errors.Is(err, affiliateapp.ErrNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.bad_request", nil)
		case errors.Is(err, affiliateapp.ErrWithdrawStatusInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		}
		return
	}
	response.Success(c, row)
}
