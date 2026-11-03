package operation_setting

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/setting/config"
)

// 令牌额度周期重置的周期枚举
const (
	TokenQuotaResetPeriodNever     = "never"
	TokenQuotaResetPeriodDaily     = "daily"
	TokenQuotaResetPeriodWeekly    = "weekly"
	TokenQuotaResetPeriodMonthly   = "monthly"
	TokenQuotaResetPeriodQuarterly = "quarterly"
	TokenQuotaResetPeriodYearly    = "yearly"
)

// TokenSetting 令牌相关配置
type TokenSetting struct {
	MaxUserTokens int `json:"max_user_tokens"` // 每用户最大令牌数量

	// 额度周期重置：全局开关 + 周期 + 上次重置时间戳（Unix 秒）
	QuotaResetEnabled  bool   `json:"quota_reset_enabled"`
	QuotaResetPeriod   string `json:"quota_reset_period"`
	QuotaResetLastTime int64  `json:"quota_reset_last_time"`
}

// NormalizeTokenQuotaResetPeriod 归一化周期值，非法值返回 never。
func NormalizeTokenQuotaResetPeriod(period string) string {
	switch strings.TrimSpace(period) {
	case TokenQuotaResetPeriodDaily, TokenQuotaResetPeriodWeekly, TokenQuotaResetPeriodMonthly,
		TokenQuotaResetPeriodQuarterly, TokenQuotaResetPeriodYearly:
		return strings.TrimSpace(period)
	default:
		return TokenQuotaResetPeriodNever
	}
}

// NextTokenQuotaResetTime 返回 base 之后的下一个自然周期起点（Unix 秒，服务器本地时区）：
// daily=次日 00:00，weekly=下周一 00:00，monthly=次月 1 号 00:00，
// quarterly=下一季度首月 1 号 00:00，yearly=次年 1 月 1 号 00:00。
// never 或非法周期返回 0。
func NextTokenQuotaResetTime(baseUnix int64, period string) int64 {
	period = NormalizeTokenQuotaResetPeriod(period)
	if period == TokenQuotaResetPeriodNever {
		return 0
	}
	base := time.Unix(baseUnix, 0)
	loc := base.Location()
	midnight := time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, loc)
	var next time.Time
	switch period {
	case TokenQuotaResetPeriodDaily:
		next = midnight.AddDate(0, 0, 1)
	case TokenQuotaResetPeriodWeekly:
		weekday := int(base.Weekday()) // Sunday=0
		if weekday == 0 {
			weekday = 7
		}
		next = midnight.AddDate(0, 0, 8-weekday)
	case TokenQuotaResetPeriodMonthly:
		next = time.Date(base.Year(), base.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
	case TokenQuotaResetPeriodQuarterly:
		quarterStartMonth := ((int(base.Month()) - 1) / 3) * 3 + 1
		next = time.Date(base.Year(), time.Month(quarterStartMonth), 1, 0, 0, 0, 0, loc).AddDate(0, 3, 0)
	case TokenQuotaResetPeriodYearly:
		next = time.Date(base.Year(), 1, 1, 0, 0, 0, 0, loc).AddDate(1, 0, 0)
	default:
		return 0
	}
	return next.Unix()
}

// 默认配置
var tokenSetting = TokenSetting{
	MaxUserTokens: 1000, // 默认每用户最多 1000 个令牌
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("token_setting", &tokenSetting)
}

// GetTokenSetting 获取令牌配置
func GetTokenSetting() *TokenSetting {
	return &tokenSetting
}

// GetMaxUserTokens 获取每用户最大令牌数量
func GetMaxUserTokens() int {
	return GetTokenSetting().MaxUserTokens
}
