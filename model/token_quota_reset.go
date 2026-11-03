package model

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ResetDueTokenQuota 把全部「非无限额度且周期上限大于 0」的令牌的剩余额度
// 重置为各自的上限（remain_quota = quota_limit），已用额度保持不变。
// 仅把因额度耗尽被置为「已耗尽」的令牌恢复为启用，手动停用/已过期的令牌不动。
// 重置前先 flush 一次批量更新，避免未落库的额度增量在重置后被写回、覆盖新额度。
// 按主键游标分批处理，返回重置的令牌数量。
func ResetDueTokenQuota(batchSize int) (int, error) {
	if batchSize <= 0 {
		batchSize = 500
	}
	FlushBatchUpdate()

	total := 0
	lastId := 0
	for {
		var tokens []Token
		err := DB.Where("id > ? AND unlimited_quota = ? AND quota_limit > 0", lastId, false).
			Order("id asc").
			Limit(batchSize).
			Find(&tokens).Error
		if err != nil {
			return total, err
		}
		if len(tokens) == 0 {
			break
		}
		for i := range tokens {
			if err := resetSingleTokenQuota(&tokens[i]); err != nil {
				common.SysLog("failed to reset token quota for token id " + strconv.Itoa(tokens[i].Id) + ": " + err.Error())
			}
		}
		lastId = tokens[len(tokens)-1].Id
		total += len(tokens)
		if len(tokens) < batchSize {
			break
		}
	}
	return total, nil
}

func resetSingleTokenQuota(token *Token) error {
	if token == nil {
		return nil
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{
			"remain_quota": token.QuotaLimit,
		}
		if token.Status == common.TokenStatusExhausted {
			updates["status"] = common.TokenStatusEnabled
		}
		return tx.Model(&Token{}).Where("id = ?", token.Id).Updates(updates).Error
	})
	if err != nil {
		return err
	}
	// 失效 Redis 缓存，否则请求仍会读到旧额度
	if common.RedisEnabled && token.Key != "" {
		_ = invalidateTokenCacheForMutation(token.Key)
	}
	return nil
}
