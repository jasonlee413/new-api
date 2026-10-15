package service

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"
)

const (
	tokenQuotaResetTickInterval = 1 * time.Minute
	tokenQuotaResetBatchSize    = 500
)

var (
	tokenQuotaResetOnce    sync.Once
	tokenQuotaResetRunning atomic.Bool
)

// StartTokenQuotaResetTask 启动令牌额度周期重置的后台任务（仅主节点）。
// 每 1 分钟检查一次，到期把非无限额度令牌的剩余额度恢复为各自上限。
func StartTokenQuotaResetTask() {
	tokenQuotaResetOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			logger.LogInfo(context.Background(), fmt.Sprintf("token quota reset task started: tick=%s", tokenQuotaResetTickInterval))
			ticker := time.NewTicker(tokenQuotaResetTickInterval)
			defer ticker.Stop()
			for range ticker.C {
				runTokenQuotaResetOnce()
			}
		})
	})
}

func runTokenQuotaResetOnce() {
	if !tokenQuotaResetRunning.CompareAndSwap(false, true) {
		return
	}
	defer tokenQuotaResetRunning.Store(false)

	s := operation_setting.GetTokenSetting()
	if !s.QuotaResetEnabled {
		return
	}
	period := operation_setting.NormalizeTokenQuotaResetPeriod(s.QuotaResetPeriod)
	if period == operation_setting.TokenQuotaResetPeriodNever {
		return
	}
	now := common.GetTimestamp()
	// 首次启用：只记录起始时间戳并跳过本次，避免一开启就把存量剩余额度抹平。
	if s.QuotaResetLastTime == 0 {
		_ = model.UpdateOption("token_setting.quota_reset_last_time", strconv.FormatInt(now, 10))
		return
	}
	next := operation_setting.NextTokenQuotaResetTime(s.QuotaResetLastTime, period)
	if next == 0 || now < next {
		return
	}
	count, err := model.ResetDueTokenQuota(tokenQuotaResetBatchSize)
	if err != nil {
		logger.LogWarn(context.Background(), fmt.Sprintf("token quota reset failed: %v", err))
		return
	}
	_ = model.UpdateOption("token_setting.quota_reset_last_time", strconv.FormatInt(now, 10))
	if count > 0 {
		logger.LogInfo(context.Background(), fmt.Sprintf("token quota reset done: period=%s, count=%d, at=%d", period, count, now))
	}
}

// ResetTokenQuotaNow 管理员手动触发一次立即重置（不依赖开关），并刷新周期锚点。
// 返回本次重置的令牌数量。
func ResetTokenQuotaNow() (int, error) {
	now := common.GetTimestamp()
	count, err := model.ResetDueTokenQuota(tokenQuotaResetBatchSize)
	if err != nil {
		return 0, err
	}
	_ = model.UpdateOption("token_setting.quota_reset_last_time", strconv.FormatInt(now, 10))
	logger.LogInfo(context.Background(), fmt.Sprintf("token quota reset (manual) done: count=%d, at=%d", count, now))
	return count, nil
}
