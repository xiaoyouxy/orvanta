package notifier

import (
	"context"
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	externalidentitycontract "github.com/dujiao-next/internal/modules/identity/externalidentity/contract"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/telegramidentity"
)

// UserLookup 批量查询收件人邮箱与语言偏好。
type UserLookup interface {
	ListByIDs([]uint) ([]userdomain.User, error)
}

// TelegramIdentityLookup 批量查询用户绑定的 Telegram 身份。
type TelegramIdentityLookup interface {
	ListTelegramUsers(filter externalidentitycontract.TelegramUserFilter) ([]externalidentitycontract.TelegramUser, int64, error)
}

// EmailSender 发送自定义到期提醒邮件。
type EmailSender interface {
	SendCustomEmail(toEmail, subject, body string) error
}

// TelegramSender 发送 Telegram 私信到期提醒。
type TelegramSender interface {
	SendMessage(ctx context.Context, chatID, message string) error
}

// SMTPSettingReader 读取动态 SMTP 配置开关。
type SMTPSettingReader interface {
	GetSMTPSetting(defaultCfg config.EmailConfig) (settingsmessaging.SMTPSetting, error)
}

// Options 声明到期提醒发送器所需依赖。
type Options struct {
	Users              UserLookup
	TelegramIdentities TelegramIdentityLookup
	EmailSender        EmailSender
	TelegramSender     TelegramSender
	SMTPSettings       SMTPSettingReader
	DefaultEmailConfig config.EmailConfig
}

// Notifier 批量投递静态 IP 到期提醒（支持 Email + Telegram 双渠道，按用户语言渲染）。
type Notifier struct {
	users              UserLookup
	telegramIdentities TelegramIdentityLookup
	emailSender        EmailSender
	telegramSender     TelegramSender
	smtpSettings       SMTPSettingReader
	defaultEmailConfig config.EmailConfig
}

var _ staticipcontract.ExpiryNotifier = (*Notifier)(nil)

// New 创建静态 IP 到期提醒发送器。
func New(opts Options) *Notifier {
	return &Notifier{
		users:              opts.Users,
		telegramIdentities: opts.TelegramIdentities,
		emailSender:        opts.EmailSender,
		telegramSender:     opts.TelegramSender,
		smtpSettings:       opts.SMTPSettings,
		defaultEmailConfig: opts.DefaultEmailConfig,
	}
}

// NotifyExpiringBatch 批量加载用户邮箱与 Telegram 绑定信息后逐条投递到期提醒（每批 O(1) 次查询）。
func (n *Notifier) NotifyExpiringBatch(ctx context.Context, messages []staticipcontract.ExpiryReminderMessage) (int, error) {
	if n == nil || len(messages) == 0 {
		return 0, nil
	}

	userIDSet := make(map[uint]struct{}, len(messages))
	userIDs := make([]uint, 0, len(messages))
	for _, msg := range messages {
		if msg.UserID == 0 {
			continue
		}
		if _, exists := userIDSet[msg.UserID]; !exists {
			userIDSet[msg.UserID] = struct{}{}
			userIDs = append(userIDs, msg.UserID)
		}
	}
	if len(userIDs) == 0 {
		return 0, nil
	}

	userMap := make(map[uint]userdomain.User, len(userIDs))
	if n.users != nil {
		users, err := n.users.ListByIDs(userIDs)
		if err != nil {
			return 0, fmt.Errorf("load static ip reminder users: %w", err)
		}
		for _, u := range users {
			userMap[u.ID] = u
		}
	}

	tgMap := make(map[uint]string, len(userIDs))
	if n.telegramIdentities != nil && n.telegramSender != nil {
		tgUsers, _, err := n.telegramIdentities.ListTelegramUsers(externalidentitycontract.TelegramUserFilter{
			UserIDs:  userIDs,
			Page:     1,
			PageSize: len(userIDs),
		})
		if err != nil {
			logger.Warnw("static_ip_expiry_load_telegram_users_failed", "error", err)
		} else {
			for _, tu := range tgUsers {
				if chatID := strings.TrimSpace(tu.TelegramUserID); chatID != "" {
					tgMap[tu.UserID] = chatID
				}
			}
		}
	}

	smtpEnabled := n.isSMTPEnabled()
	sentCount := 0
	for _, msg := range messages {
		user, hasUser := userMap[msg.UserID]
		locale := constants.LocaleZhCN
		if hasUser && strings.TrimSpace(user.Locale) != "" {
			locale = strings.TrimSpace(user.Locale)
		}
		subject, body := renderExpiryReminder(locale, msg)

		delivered := false
		if smtpEnabled && n.emailSender != nil && hasUser {
			email := strings.TrimSpace(user.Email)
			if email != "" && !telegramidentity.IsPlaceholderEmail(email) {
				if err := n.emailSender.SendCustomEmail(email, subject, body); err != nil {
					logger.Warnw("static_ip_expiry_email_failed",
						"instance_id", msg.InstanceID,
						"user_id", msg.UserID,
						"tier_days", msg.TierDays,
						"error", err,
					)
				} else {
					delivered = true
				}
			}
		}

		if n.telegramSender != nil {
			if chatID := tgMap[msg.UserID]; chatID != "" {
				tgText := subject + "\n\n" + body
				if err := n.telegramSender.SendMessage(ctx, chatID, tgText); err != nil {
					logger.Warnw("static_ip_expiry_telegram_failed",
						"instance_id", msg.InstanceID,
						"user_id", msg.UserID,
						"tier_days", msg.TierDays,
						"error", err,
					)
				} else {
					delivered = true
				}
			}
		}

		if delivered {
			sentCount++
		}
	}
	return sentCount, nil
}

func (n *Notifier) isSMTPEnabled() bool {
	if n.emailSender == nil {
		return false
	}
	if n.smtpSettings == nil {
		return n.defaultEmailConfig.Enabled
	}
	setting, err := n.smtpSettings.GetSMTPSetting(n.defaultEmailConfig)
	if err != nil {
		logger.Warnw("static_ip_expiry_load_smtp_setting_failed", "error", err)
		return n.defaultEmailConfig.Enabled
	}
	return setting.Enabled
}

func renderExpiryReminder(locale string, msg staticipcontract.ExpiryReminderMessage) (string, string) {
	endpoint := strings.TrimSpace(msg.ExitIP)
	if endpoint == "" {
		endpoint = strings.TrimSpace(msg.Host)
	}
	if endpoint == "" {
		endpoint = msg.ExternalInstanceID
	}
	if port := strings.TrimSpace(msg.Port); port != "" && msg.Host != "" && endpoint == strings.TrimSpace(msg.Host) {
		endpoint = endpoint + ":" + port
	}

	location := joinRegion(msg.CountryName, msg.CityName)
	if location == "" {
		location = joinRegion(msg.CountryCode, msg.CityCode)
	}
	if location == "" {
		location = "-"
	}
	expireText := msg.ExpireAt.UTC().Format("2006-01-02 15:04:05 UTC")

	switch normalizeReminderLocale(locale) {
	case constants.LocaleEnUS:
		subject := fmt.Sprintf("Static IP Expiring Soon (%d Day(s) Left): %s", msg.TierDays, endpoint)
		body := fmt.Sprintf(
			"Your static IP instance is expiring within %d day(s).\nInstance: %s\nLocation: %s\nExpires At: %s\nPlease renew in My Static IPs to avoid interruption.",
			msg.TierDays, endpoint, location, expireText,
		)
		return subject, body
	case constants.LocaleZhTW:
		subject := fmt.Sprintf("靜態 IP 即將到期提醒（剩餘 %d 天內）：%s", msg.TierDays, endpoint)
		body := fmt.Sprintf(
			"您的靜態 IP 實例將在 %d 天內到期。\n實例位址：%s\n所屬地區：%s\n到期時間：%s\n請前往「我的靜態 IP」及時續費以免服務中斷。",
			msg.TierDays, endpoint, location, expireText,
		)
		return subject, body
	default:
		subject := fmt.Sprintf("静态 IP 即将到期提醒（剩余 %d 天内）：%s", msg.TierDays, endpoint)
		body := fmt.Sprintf(
			"您的静态 IP 实例将在 %d 天内到期。\n实例地址：%s\n所属地区：%s\n到期时间：%s\n请前往「我的静态 IP」及时续费以免服务中断。",
			msg.TierDays, endpoint, location, expireText,
		)
		return subject, body
	}
}

func normalizeReminderLocale(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(lower, "en"):
		return constants.LocaleEnUS
	case strings.HasPrefix(lower, "zh-tw") || strings.HasPrefix(lower, "zh-hk") || strings.HasPrefix(lower, "zh-hant"):
		return constants.LocaleZhTW
	default:
		return constants.LocaleZhCN
	}
}

func joinRegion(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, " / ")
}
