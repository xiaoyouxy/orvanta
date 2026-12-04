package application

import (
	"strings"
	"time"

	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"

	"github.com/dujiao-next/internal/constants"
)

// BindReferralOnRegister binds a newly registered user to a promoter (30d visitor click first, self-referral stops without fallback, then explicit code).
func (s *Service) BindReferralOnRegister(userID uint, rawCode, rawVisitorKey string) error {
	if userID == 0 || s.repo == nil {
		return nil
	}
	setting, err := s.settings.GetAffiliateSetting()
	if err != nil {
		return err
	}
	if !setting.Enabled {
		return nil
	}
	existing, err := s.repo.GetReferralByReferredUserID(userID)
	if err != nil {
		return err
	}
	if existing != nil {
		return nil
	}

	visitorKey := strings.TrimSpace(rawVisitorKey)
	code := affiliatedomain.NormalizeCode(rawCode)

	var profile *affiliatedomain.Profile
	if visitorKey != "" {
		clicked, err := s.repo.GetLatestActiveProfileByVisitorKey(visitorKey, time.Now().Add(-affiliateAttributionWindow))
		if err != nil {
			return err
		}
		if clicked != nil {
			if clicked.UserID == userID {
				return nil
			}
			profile = clicked
		}
	}
	if profile == nil && code != "" {
		byCode, err := s.repo.GetProfileByCode(code)
		if err != nil {
			return err
		}
		if byCode != nil && strings.TrimSpace(byCode.Status) == constants.AffiliateProfileStatusActive && byCode.UserID != userID {
			profile = byCode
		}
	}
	if profile == nil {
		return nil
	}

	_, err = s.repo.CreateReferralIfAbsent(&affiliatedomain.Referral{
		AffiliateProfileID: profile.ID,
		ReferredUserID:     userID,
		AffiliateCode:      profile.AffiliateCode,
		Source:             affiliatedomain.ReferralSourceRegister,
		CreatedAt:          time.Now(),
	})
	return err
}

// GetAdminUserReferrer returns a user's current affiliate referrer binding, or nil if unbound.
func (s *Service) GetAdminUserReferrer(userID uint) (*AdminUserReferrer, error) {
	if userID == 0 || s.repo == nil || s.userRepo == nil {
		return nil, ErrNotFound
	}
	user, err := s.userRepo.GetByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrNotFound
	}
	ref, err := s.repo.GetReferralByReferredUserID(userID)
	if err != nil || ref == nil {
		return nil, err
	}
	profile, err := s.repo.GetProfileByID(ref.AffiliateProfileID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return &AdminUserReferrer{
			UserID:             userID,
			AffiliateProfileID: ref.AffiliateProfileID,
			AffiliateCode:      ref.AffiliateCode,
			ReferrerStatus:     "deleted",
			Source:             ref.Source,
			CreatedAt:          ref.CreatedAt,
		}, nil
	}
	code := ref.AffiliateCode
	if profile.AffiliateCode != "" {
		code = profile.AffiliateCode
	}
	return &AdminUserReferrer{
		UserID:              userID,
		AffiliateProfileID:  ref.AffiliateProfileID,
		AffiliateCode:       code,
		ReferrerUserID:      profile.UserID,
		ReferrerEmail:       profile.User.Email,
		ReferrerDisplayName: profile.User.DisplayName,
		ReferrerStatus:      profile.Status,
		Source:              ref.Source,
		CreatedAt:           ref.CreatedAt,
	}, nil
}

// SetAdminUserReferrer binds a user to a promoter by affiliate code, or hard-deletes the binding when code is empty.
func (s *Service) SetAdminUserReferrer(userID uint, rawCode string) (*AdminUserReferrer, error) {
	if userID == 0 || s.repo == nil || s.userRepo == nil {
		return nil, ErrNotFound
	}
	user, err := s.userRepo.GetByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrNotFound
	}
	code := affiliatedomain.NormalizeCode(rawCode)
	if code == "" {
		if err := s.repo.DeleteReferralByReferredUserID(userID); err != nil {
			return nil, err
		}
		return nil, nil
	}
	profile, err := s.repo.GetProfileByCode(code)
	if err != nil {
		return nil, err
	}
	if profile == nil ||
		strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive ||
		profile.User.ID == 0 ||
		strings.TrimSpace(profile.User.Status) != constants.UserStatusActive {
		return nil, ErrCodeInvalid
	}
	if profile.UserID == userID {
		return nil, ErrSelfReferralForbidden
	}
	ref := &affiliatedomain.Referral{
		AffiliateProfileID: profile.ID,
		ReferredUserID:     userID,
		AffiliateCode:      profile.AffiliateCode,
		Source:             affiliatedomain.ReferralSourceAdminBind,
		CreatedAt:          time.Now(),
	}
	if err := s.repo.UpsertReferral(ref); err != nil {
		return nil, err
	}
	return s.GetAdminUserReferrer(userID)
}

// ResolveOrderAffiliateSnapshot 解析下单归因快照（正式绑定永久锁客优先，其次最近30天有效点击与显式推广码）
func (s *Service) ResolveOrderAffiliateSnapshot(userID uint, rawCode, rawVisitorKey, guestEmail string) (*uint, string, error) {
	code := affiliatedomain.NormalizeCode(rawCode)
	visitorKey := strings.TrimSpace(rawVisitorKey)
	guest := strings.TrimSpace(guestEmail)
	if s.repo == nil {
		return nil, "", nil
	}

	setting, err := s.settings.GetAffiliateSetting()
	if err != nil {
		return nil, "", err
	}
	if !setting.Enabled {
		return nil, "", nil
	}

	if userID > 0 {
		ref, err := s.repo.GetReferralByReferredUserID(userID)
		if err != nil {
			return nil, "", err
		}
		if ref != nil && (ref.Source == affiliatedomain.ReferralSourceRegister || ref.Source == affiliatedomain.ReferralSourceAdminBind) {
			profile, err := s.repo.GetProfileByID(ref.AffiliateProfileID)
			if err != nil {
				return nil, "", err
			}
			if profile == nil || strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive || profile.UserID == userID {
				return nil, "", nil
			}
			profileID := profile.ID
			return &profileID, profile.AffiliateCode, nil
		}
	}

	if visitorKey != "" {
		profile, err := s.repo.GetLatestActiveProfileByVisitorKey(visitorKey, time.Now().Add(-affiliateAttributionWindow))
		if err != nil {
			return nil, "", err
		}
		if profile != nil {
			if isSelfReferralOrder(userID, guest, profile) {
				return nil, "", nil
			}
			profileID := profile.ID
			return &profileID, profile.AffiliateCode, nil
		}
	}

	if code == "" {
		return nil, "", nil
	}

	profile, err := s.repo.GetProfileByCode(code)
	if err != nil {
		return nil, "", err
	}
	if profile == nil || strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive {
		return nil, "", nil
	}
	if isSelfReferralOrder(userID, guest, profile) {
		return nil, "", nil
	}

	profileID := profile.ID
	return &profileID, profile.AffiliateCode, nil
}

func isSelfReferralOrder(userID uint, guestEmail string, profile *affiliatedomain.Profile) bool {
	if profile == nil {
		return false
	}
	if userID > 0 && profile.UserID == userID {
		return true
	}
	if userID == 0 {
		normalizedGuest := strings.ToLower(strings.TrimSpace(guestEmail))
		profileEmail := strings.ToLower(strings.TrimSpace(profile.User.Email))
		if normalizedGuest != "" && profileEmail != "" && normalizedGuest == profileEmail {
			return true
		}
	}
	return false
}

// TrackClick 记录推广点击
func (s *Service) TrackClick(input TrackClickInput) error {
	if s.repo == nil {
		return nil
	}
	code := affiliatedomain.NormalizeCode(input.AffiliateCode)
	if code == "" {
		return nil
	}
	setting, err := s.settings.GetAffiliateSetting()
	if err != nil {
		return err
	}
	if !setting.Enabled {
		return nil
	}
	profile, err := s.repo.GetProfileByCode(code)
	if err != nil {
		return err
	}
	if profile == nil || strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive {
		return nil
	}
	visitorKey := strings.TrimSpace(input.VisitorKey)
	landingPath := strings.TrimSpace(input.LandingPath)
	if visitorKey != "" {
		duplicated, err := s.repo.HasRecentClick(profile.ID, visitorKey, landingPath, time.Now().Add(-affiliateClickDedupeWindow))
		if err != nil {
			return err
		}
		if duplicated {
			return nil
		}
	}

	click := &affiliatedomain.Click{
		AffiliateProfileID: profile.ID,
		VisitorKey:         visitorKey,
		LandingPath:        landingPath,
		Referrer:           strings.TrimSpace(input.Referrer),
		ClientIP:           strings.TrimSpace(input.ClientIP),
		UserAgent:          strings.TrimSpace(input.UserAgent),
		CreatedAt:          time.Now(),
	}
	return s.repo.CreateClick(click)
}
