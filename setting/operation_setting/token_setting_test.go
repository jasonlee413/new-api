package operation_setting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func unix(t *testing.T, y int, m time.Month, d int, h, min, s int) int64 {
	return time.Date(y, m, d, h, min, s, 0, time.Local).Unix()
}

func TestNormalizeTokenQuotaResetPeriod(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"daily", "daily", TokenQuotaResetPeriodDaily},
		{"weekly", "weekly", TokenQuotaResetPeriodWeekly},
		{"monthly", "monthly", TokenQuotaResetPeriodMonthly},
		{"quarterly", "quarterly", TokenQuotaResetPeriodQuarterly},
		{"yearly", "yearly", TokenQuotaResetPeriodYearly},
		{"never", "never", TokenQuotaResetPeriodNever},
		{"trims whitespace", "  monthly  ", TokenQuotaResetPeriodMonthly},
		{"unknown falls back to never", "hourly", TokenQuotaResetPeriodNever},
		{"empty falls back to never", "", TokenQuotaResetPeriodNever},
		{"uppercase is not a valid period", "MONTHLY", TokenQuotaResetPeriodNever},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, NormalizeTokenQuotaResetPeriod(tt.in))
		})
	}
}

func TestNextTokenQuotaResetTime(t *testing.T) {
	tests := []struct {
		name   string
		period string
		base   int64
		want   int64
	}{
		{
			name:   "daily advances one day",
			period: TokenQuotaResetPeriodDaily,
			base:   unix(t, 2026, 1, 1, 0, 0, 0),
			want:   unix(t, 2026, 1, 2, 0, 0, 0),
		},
		{
			name:   "daily crosses year boundary",
			period: TokenQuotaResetPeriodDaily,
			base:   unix(t, 2026, 12, 31, 23, 59, 59),
			want:   unix(t, 2027, 1, 1, 0, 0, 0),
		},
		{
			name:   "weekly from monday",
			period: TokenQuotaResetPeriodWeekly,
			base:   unix(t, 2026, 1, 5, 10, 0, 0), // Monday
			want:   unix(t, 2026, 1, 12, 0, 0, 0),
		},
		{
			name:   "weekly from sunday",
			period: TokenQuotaResetPeriodWeekly,
			base:   unix(t, 2026, 1, 4, 23, 0, 0), // Sunday
			want:   unix(t, 2026, 1, 5, 0, 0, 0),
		},
		{
			name:   "weekly from saturday",
			period: TokenQuotaResetPeriodWeekly,
			base:   unix(t, 2026, 1, 3, 0, 0, 0), // Saturday
			want:   unix(t, 2026, 1, 5, 0, 0, 0),
		},
		{
			name:   "monthly advances to next month first day",
			period: TokenQuotaResetPeriodMonthly,
			base:   unix(t, 2026, 1, 15, 8, 0, 0),
			want:   unix(t, 2026, 2, 1, 0, 0, 0),
		},
		{
			name:   "monthly crosses year boundary",
			period: TokenQuotaResetPeriodMonthly,
			base:   unix(t, 2026, 12, 31, 0, 0, 0),
			want:   unix(t, 2027, 1, 1, 0, 0, 0),
		},
		{
			name:   "quarterly from Q1",
			period: TokenQuotaResetPeriodQuarterly,
			base:   unix(t, 2026, 1, 15, 0, 0, 0),
			want:   unix(t, 2026, 4, 1, 0, 0, 0),
		},
		{
			name:   "quarterly from end of Q1",
			period: TokenQuotaResetPeriodQuarterly,
			base:   unix(t, 2026, 3, 31, 0, 0, 0),
			want:   unix(t, 2026, 4, 1, 0, 0, 0),
		},
		{
			name:   "quarterly from end of Q2",
			period: TokenQuotaResetPeriodQuarterly,
			base:   unix(t, 2026, 6, 30, 0, 0, 0),
			want:   unix(t, 2026, 7, 1, 0, 0, 0),
		},
		{
			name:   "quarterly from end of Q3",
			period: TokenQuotaResetPeriodQuarterly,
			base:   unix(t, 2026, 9, 30, 0, 0, 0),
			want:   unix(t, 2026, 10, 1, 0, 0, 0),
		},
		{
			name:   "quarterly from end of Q4 crosses year",
			period: TokenQuotaResetPeriodQuarterly,
			base:   unix(t, 2026, 12, 31, 0, 0, 0),
			want:   unix(t, 2027, 1, 1, 0, 0, 0),
		},
		{
			name:   "yearly advances to next year",
			period: TokenQuotaResetPeriodYearly,
			base:   unix(t, 2026, 5, 5, 0, 0, 0),
			want:   unix(t, 2027, 1, 1, 0, 0, 0),
		},
		{
			name:   "yearly from year end",
			period: TokenQuotaResetPeriodYearly,
			base:   unix(t, 2026, 12, 31, 0, 0, 0),
			want:   unix(t, 2027, 1, 1, 0, 0, 0),
		},
		{
			name:   "never returns zero",
			period: TokenQuotaResetPeriodNever,
			base:   unix(t, 2026, 1, 1, 0, 0, 0),
			want:   0,
		},
		{
			name:   "invalid period returns zero",
			period: "bogus",
			base:   unix(t, 2026, 1, 1, 0, 0, 0),
			want:   0,
		},
		{
			name:   "empty period returns zero",
			period: "",
			base:   unix(t, 2026, 1, 1, 0, 0, 0),
			want:   0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NextTokenQuotaResetTime(tt.base, tt.period)
			require.Equal(t, tt.want, got)
		})
	}
}
