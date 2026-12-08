package application

import (
	"context"
	"fmt"
	"time"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/upstream"
)

const (
	defaultExpiryScanPageSize = 200
	expiryScanLockKey         = "static_ip:expiry_scan_period"
	expiryScanLockTTL         = 10 * time.Minute
	expiryWindowDuration      = 7 * 24 * time.Hour
	expiryReminderRedisTTL    = 48 * time.Hour
)

func classifyExpiryState(expireAt, now time.Time) (expired bool, tierDays int) {
	remaining := expireAt.UTC().Sub(now.UTC())
	if remaining <= 0 {
		return true, 0
	}
	if remaining <= 24*time.Hour {
		return false, 1
	}
	if remaining <= 72*time.Hour {
		return false, 3
	}
	if remaining <= 168*time.Hour {
		return false, 7
	}
	return false, 0
}

// RunScheduledExpiryScan 周期任务入口：通过周期锁确保多 Worker 节点同一周期仅执行一次扫描。
func (s *Service) RunScheduledExpiryScan(ctx context.Context) (*domain.ExpiryScanResult, error) {
	claimed, err := s.claimPeriodicLock(ctx, expiryScanLockKey, expiryScanLockTTL)
	if err != nil {
		logger.Warnw("static_ip_expiry_scan_lock_error", "error", err)
	}
	if err == nil && !claimed {
		return &domain.ExpiryScanResult{SkippedByLock: true}, nil
	}
	return s.ScanExpiringInstances(ctx, time.Now().UTC())
}

// ScanExpiringInstances 游标分页扫描所有活跃/即将到期静态 IP，自动流转过期与临期状态并发送去重 7d/3d/1d 提醒。
func (s *Service) ScanExpiringInstances(ctx context.Context, now time.Time) (*domain.ExpiryScanResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	pageSize := s.expiryScanPageSize
	if pageSize <= 0 {
		pageSize = defaultExpiryScanPageSize
	}

	result := &domain.ExpiryScanResult{}
	expiringBefore := now.Add(expiryWindowDuration)
	manualCutoffHours := s.manualRenewCutoffHours()
	var afterID uint

	for {
		instances, err := s.instances.ListForExpiryScan(afterID, expiringBefore, pageSize)
		if err != nil {
			return result, fmt.Errorf("list static ip instances for expiry scan: %w", err)
		}
		if len(instances) == 0 {
			break
		}
		afterID = instances[len(instances)-1].ID

		reminders := make([]staticipcontract.ExpiryReminderMessage, 0, len(instances))
		for _, inst := range instances {
			result.ScannedCount++
			if inst.ExpireAt == nil || inst.ExpireAt.IsZero() {
				continue
			}

			expired, tierDays := classifyExpiryState(*inst.ExpireAt, now)
			if expired {
				changed, updateErr := s.instances.UpdateStatusIfCurrent(inst.ID, inst.Status, constants.StaticIPStatusExpired, now)
				if updateErr != nil {
					logger.Warnw("static_ip_mark_expired_failed", "instance_id", inst.ID, "error", updateErr)
					continue
				}
				if changed {
					result.MarkedExpiredCount++
				}
				continue
			}

			if inst.Status == constants.StaticIPStatusInStock || inst.UserID == 0 {
				continue
			}

			if tierDays <= 0 {
				continue
			}

			if inst.Status == constants.StaticIPStatusActive {
				changed, updateErr := s.instances.UpdateStatusIfCurrent(inst.ID, constants.StaticIPStatusActive, constants.StaticIPStatusExpiringSoon, now)
				if updateErr != nil {
					logger.Warnw("static_ip_mark_expiring_soon_failed", "instance_id", inst.ID, "error", updateErr)
				} else if changed {
					result.MarkedExpiringSoonCount++
				}
			}

			normExpire := inst.ExpireAt.UTC().Truncate(time.Second)
			if isTierAlreadyReminded(inst, normExpire, tierDays) {
				continue
			}

			claimedDB, claimErr := s.instances.ClaimExpiryReminder(inst.ID, normExpire, tierDays, now)
			if claimErr != nil {
				logger.Warnw("static_ip_claim_expiry_reminder_failed", "instance_id", inst.ID, "tier_days", tierDays, "error", claimErr)
				continue
			}
			if !claimedDB {
				continue
			}

			redisKey := fmt.Sprintf("static_ip:expiry_remind:%d:%d:%d", inst.ID, normExpire.Unix(), tierDays)
			if redisClaimed, redisErr := cache.SetNX(ctx, redisKey, "1", expiryReminderRedisTTL); redisErr == nil && !redisClaimed {
				continue
			}

			var (
				renewCutoffAt        *time.Time
				renewCutoffMinutes   int
				supportsExpiredRenew bool
			)
			if inst.IsManual() {
				manualCaps := domain.ManualCapabilities(manualCutoffHours)
				renewCutoffAt = computeManualRenewCutoffAt(inst.ExpireAt, manualCutoffHours)
				renewCutoffMinutes = manualCaps.RenewCutoffMinutes
				supportsExpiredRenew = manualCaps.SupportsExpiredRenew
			} else {
				caps := upstream.ProtocolCapabilities(inst.ProviderProtocol)
				renewCutoffAt = inst.RenewCutoffAt
				if renewCutoffAt == nil || renewCutoffAt.IsZero() {
					renewCutoffAt = computeRenewCutoffAt(inst.ExpireAt, inst.ProviderProtocol)
				}
				renewCutoffMinutes = caps.RenewCutoffMinutes
				supportsExpiredRenew = caps.SupportsExpiredRenew
			}
			var cutoffCopy *time.Time
			if renewCutoffAt != nil && !renewCutoffAt.IsZero() {
				cutoffUTC := renewCutoffAt.UTC()
				cutoffCopy = &cutoffUTC
			}

			reminders = append(reminders, staticipcontract.ExpiryReminderMessage{
				InstanceID:           inst.ID,
				UserID:               inst.UserID,
				ExternalInstanceID:   inst.ExternalInstanceID,
				Host:                 inst.Host,
				ExitIP:               inst.ExitIP,
				Port:                 inst.Port,
				CountryName:          inst.CountryName,
				CityName:             inst.CityName,
				CountryCode:          inst.CountryCode,
				CityCode:             inst.CityCode,
				ExpireAt:             inst.ExpireAt.UTC(),
				RenewCutoffAt:        cutoffCopy,
				RenewCutoffMinutes:   renewCutoffMinutes,
				SupportsExpiredRenew: supportsExpiredRenew,
				TierDays:             tierDays,
			})
		}

		if len(reminders) > 0 && s.expiryNotifier != nil {
			sent, notifyErr := s.expiryNotifier.NotifyExpiringBatch(ctx, reminders)
			if notifyErr != nil {
				logger.Warnw("static_ip_notify_expiring_batch_failed", "batch_size", len(reminders), "error", notifyErr)
			}
			result.RemindersSentCount += sent
		}

		if len(instances) < pageSize {
			break
		}
	}

	return result, nil
}

func (s *Service) claimPeriodicLock(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if s.periodicLock != nil {
		return s.periodicLock.Claim(ctx, key, ttl)
	}
	return cache.SetNX(ctx, key, "1", ttl)
}

func isTierAlreadyReminded(inst domain.Instance, normExpire time.Time, tierDays int) bool {
	if inst.RemindedExpireAt == nil || inst.RemindedTierDays <= 0 {
		return false
	}
	return inst.RemindedExpireAt.UTC().Truncate(time.Second).Equal(normExpire) && inst.RemindedTierDays <= tierDays
}
