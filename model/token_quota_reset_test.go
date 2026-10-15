package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedTokenForQuotaReset(t *testing.T, token *Token) {
	t.Helper()
	require.NoError(t, DB.Create(token).Error)
}

func getTokenForQuotaReset(t *testing.T, id int) Token {
	t.Helper()
	var token Token
	require.NoError(t, DB.Where("id = ?", id).First(&token).Error)
	return token
}

// TestTokenUpdatePersistsQuotaLimit 回归验证：编辑令牌时周期额度上限（quota_limit）
// 会随填写的额度一起持久化，避免重置任务使用过期的旧上限。
func TestTokenUpdatePersistsQuotaLimit(t *testing.T) {
	truncateTables(t)

	token := &Token{
		Id:             71001,
		UserId:         701,
		Key:            "test-update-quota-limit",
		Name:           "test",
		Status:         common.TokenStatusEnabled,
		CreatedTime:    1,
		AccessedTime:   1,
		ExpiredTime:    -1,
		RemainQuota:    100,
		QuotaLimit:     100,
		UnlimitedQuota: false,
	}
	seedTokenForQuotaReset(t, token)

	// 模拟管理员编辑令牌，把额度从 100 改成 200
	token.RemainQuota = 200
	token.QuotaLimit = 200
	require.NoError(t, token.Update())

	reloaded := getTokenForQuotaReset(t, token.Id)
	assert.Equal(t, 200, reloaded.RemainQuota)
	assert.Equal(t, 200, reloaded.QuotaLimit)
}

// TestTokenUpdateClearsQuotaLimitForUnlimited 无限额度令牌的上限应被清零。
func TestTokenUpdateClearsQuotaLimitForUnlimited(t *testing.T) {
	truncateTables(t)

	token := &Token{
		Id:             71002,
		UserId:         701,
		Key:            "test-update-quota-limit-unlimited",
		Name:           "test",
		Status:         common.TokenStatusEnabled,
		CreatedTime:    1,
		AccessedTime:   1,
		ExpiredTime:    -1,
		RemainQuota:    0,
		QuotaLimit:     100,
		UnlimitedQuota: false,
	}
	seedTokenForQuotaReset(t, token)

	// 改成无限额度，quota_limit 应归零
	token.RemainQuota = 0
	token.UnlimitedQuota = true
	token.QuotaLimit = 0
	require.NoError(t, token.Update())

	reloaded := getTokenForQuotaReset(t, token.Id)
	assert.True(t, reloaded.UnlimitedQuota)
	assert.Zero(t, reloaded.QuotaLimit)
}

// TestTokenUpdatePersistsUnlimitedQuotaFalse 回归验证：把无限额度令牌改成有限额度时，
// unlimited_quota=false 与剩余额度必须一起持久化。
func TestTokenUpdatePersistsUnlimitedQuotaFalse(t *testing.T) {
	truncateTables(t)

	token := &Token{
		Id:             71006,
		UserId:         701,
		Key:            "test-update-unlimited-false",
		Name:           "test",
		Status:         common.TokenStatusEnabled,
		CreatedTime:    1,
		AccessedTime:   1,
		ExpiredTime:    -1,
		RemainQuota:    -100,
		QuotaLimit:     0,
		UnlimitedQuota: true,
	}
	seedTokenForQuotaReset(t, token)

	// 改成有限额度
	token.RemainQuota = 5000
	token.QuotaLimit = 5000
	token.UnlimitedQuota = false
	require.NoError(t, token.Update())

	reloaded := getTokenForQuotaReset(t, token.Id)
	assert.False(t, reloaded.UnlimitedQuota)
	assert.Equal(t, 5000, reloaded.RemainQuota)
	assert.Equal(t, 5000, reloaded.QuotaLimit)
}

// TestResetDueTokenQuotaRestoresRemainQuotaToLimit 到期重置：剩余额度恢复为上限，
// 已用额度不清零，无限额度与上限为 0 的令牌不参与。
func TestResetDueTokenQuotaRestoresRemainQuotaToLimit(t *testing.T) {
	truncateTables(t)

	limited := &Token{
		Id:             71003,
		UserId:         701,
		Key:            "test-reset-limited",
		Name:           "limited",
		Status:         common.TokenStatusExhausted,
		CreatedTime:    1,
		AccessedTime:   1,
		ExpiredTime:    -1,
		RemainQuota:    0,
		UsedQuota:      500,
		QuotaLimit:     1000,
		UnlimitedQuota: false,
	}
	unlimited := &Token{
		Id:             71004,
		UserId:         701,
		Key:            "test-reset-unlimited",
		Name:           "unlimited",
		Status:         common.TokenStatusEnabled,
		CreatedTime:    1,
		AccessedTime:   1,
		ExpiredTime:    -1,
		RemainQuota:    -30,
		UsedQuota:      30,
		QuotaLimit:     0,
		UnlimitedQuota: true,
	}
	zeroLimit := &Token{
		Id:             71005,
		UserId:         701,
		Key:            "test-reset-zero-limit",
		Name:           "zero-limit",
		Status:         common.TokenStatusEnabled,
		CreatedTime:    1,
		AccessedTime:   1,
		ExpiredTime:    -1,
		RemainQuota:    77,
		UsedQuota:      23,
		QuotaLimit:     0,
		UnlimitedQuota: false,
	}
	seedTokenForQuotaReset(t, limited)
	seedTokenForQuotaReset(t, unlimited)
	seedTokenForQuotaReset(t, zeroLimit)

	count, err := ResetDueTokenQuota(500)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	reloadedLimited := getTokenForQuotaReset(t, limited.Id)
	assert.Equal(t, 1000, reloadedLimited.RemainQuota)
	assert.Equal(t, 500, reloadedLimited.UsedQuota)
	assert.Equal(t, common.TokenStatusEnabled, reloadedLimited.Status)

	// 无限额度与上限为 0 的令牌保持原值
	reloadedUnlimited := getTokenForQuotaReset(t, unlimited.Id)
	assert.Equal(t, -30, reloadedUnlimited.RemainQuota)
	reloadedZeroLimit := getTokenForQuotaReset(t, zeroLimit.Id)
	assert.Equal(t, 77, reloadedZeroLimit.RemainQuota)
}
