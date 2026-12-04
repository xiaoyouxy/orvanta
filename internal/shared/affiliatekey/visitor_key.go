package affiliatekey

import "strings"

const (
	// ChannelNamespacePrefix reserves the prefix used by trusted server-side channel adapters.
	ChannelNamespacePrefix = "channel:"
	// TelegramChannelPrefix prefixes default Telegram Bot affiliate visitor keys.
	TelegramChannelPrefix = "channel:tg:"
)

// TelegramVisitorKey returns the explicit visitor key if provided, or falls back to
// the namespaced Telegram channel visitor key for channelUserID.
func TelegramVisitorKey(rawVisitorKey, channelUserID string) string {
	if trimmed := strings.TrimSpace(rawVisitorKey); trimmed != "" {
		return trimmed
	}
	channelID := strings.TrimSpace(channelUserID)
	if channelID == "" {
		return ""
	}
	return TelegramChannelPrefix + channelID
}

// IsReservedChannelVisitorKey reports whether rawVisitorKey uses the reserved channel namespace.
func IsReservedChannelVisitorKey(rawVisitorKey string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawVisitorKey)), ChannelNamespacePrefix)
}

// SanitizePublicVisitorKey trims rawVisitorKey and drops keys in the reserved channel namespace
// so public web endpoints cannot forge or read server-side channel attribution keys.
func SanitizePublicVisitorKey(rawVisitorKey string) string {
	trimmed := strings.TrimSpace(rawVisitorKey)
	if IsReservedChannelVisitorKey(trimmed) {
		return ""
	}
	return trimmed
}
