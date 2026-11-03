package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func syncPlanQuotaForTest(t *testing.T, planId int, totalAmount int64) int {
	t.Helper()
	now := GetDBTimestamp()
	var count int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err2 error
		count, err2 = SyncPlanQuotaToActiveSubscriptionsTx(tx, planId, totalAmount, now)
		return err2
	})
	require.NoError(t, err)
	return count
}

func TestSyncPlanQuotaToActiveSubscriptionsTxIncreasesTotal(t *testing.T) {
	truncateTables(t)

	now := GetDBTimestamp()
	plan := &SubscriptionPlan{
		Id:            7101,
		Title:         "Pro",
		PriceAmount:   10,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   1000,
	}
	seedSubscriptionResetPlan(t, plan)
	activeEnd := now + 30*24*3600
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7201, UserId: 101, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 300, StartTime: now - 3600, EndTime: activeEnd, Status: "active", LastResetTime: now - 3600, NextResetTime: now + 120})
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7202, UserId: 102, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 500, StartTime: now - 3600, EndTime: activeEnd, Status: "active", LastResetTime: now - 3600, NextResetTime: now + 120})

	count := syncPlanQuotaForTest(t, plan.Id, 5000)

	assert.Equal(t, 2, count)
	for _, id := range []int{7201, 7202} {
		sub := getSubscriptionResetSub(t, id)
		assert.EqualValues(t, 5000, sub.AmountTotal)
		assert.EqualValues(t, now-3600, sub.LastResetTime)
		assert.EqualValues(t, now+120, sub.NextResetTime)
	}
	assert.EqualValues(t, 300, getSubscriptionResetSub(t, 7201).AmountUsed)
	assert.EqualValues(t, 500, getSubscriptionResetSub(t, 7202).AmountUsed)
}

func TestSyncPlanQuotaToActiveSubscriptionsTxClampsOverused(t *testing.T) {
	truncateTables(t)

	now := GetDBTimestamp()
	plan := &SubscriptionPlan{
		Id:            7301,
		Title:         "Team",
		PriceAmount:   20,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   1000,
	}
	seedSubscriptionResetPlan(t, plan)
	activeEnd := now + 30*24*3600
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7401, UserId: 201, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 800, StartTime: now - 3600, EndTime: activeEnd, Status: "active"})
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7402, UserId: 202, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 200, StartTime: now - 3600, EndTime: activeEnd, Status: "active"})

	count := syncPlanQuotaForTest(t, plan.Id, 500)

	assert.Equal(t, 2, count)
	overused := getSubscriptionResetSub(t, 7401)
	assert.EqualValues(t, 500, overused.AmountTotal)
	assert.EqualValues(t, 500, overused.AmountUsed)
	underused := getSubscriptionResetSub(t, 7402)
	assert.EqualValues(t, 500, underused.AmountTotal)
	assert.EqualValues(t, 200, underused.AmountUsed)
}

func TestSyncPlanQuotaToActiveSubscriptionsTxSkipsExpiredAndCancelled(t *testing.T) {
	truncateTables(t)

	now := GetDBTimestamp()
	plan := &SubscriptionPlan{
		Id:            7501,
		Title:         "Business",
		PriceAmount:   30,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   3000,
	}
	seedSubscriptionResetPlan(t, plan)
	activeEnd := now + 30*24*3600
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7601, UserId: 301, PlanId: plan.Id, AmountTotal: 3000, AmountUsed: 100, StartTime: now - 3600, EndTime: activeEnd, Status: "active"})
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7602, UserId: 302, PlanId: plan.Id, AmountTotal: 3000, AmountUsed: 200, StartTime: now - 7200, EndTime: now - 1, Status: "active"})
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7603, UserId: 303, PlanId: plan.Id, AmountTotal: 3000, AmountUsed: 300, StartTime: now - 3600, EndTime: activeEnd, Status: "cancelled"})

	count := syncPlanQuotaForTest(t, plan.Id, 9999)

	assert.Equal(t, 1, count)
	assert.EqualValues(t, 9999, getSubscriptionResetSub(t, 7601).AmountTotal)
	assert.EqualValues(t, 100, getSubscriptionResetSub(t, 7601).AmountUsed)
	assert.EqualValues(t, 3000, getSubscriptionResetSub(t, 7602).AmountTotal)
	assert.EqualValues(t, 200, getSubscriptionResetSub(t, 7602).AmountUsed)
	assert.EqualValues(t, 3000, getSubscriptionResetSub(t, 7603).AmountTotal)
	assert.EqualValues(t, 300, getSubscriptionResetSub(t, 7603).AmountUsed)
}

func TestSyncPlanQuotaToActiveSubscriptionsTxNoMatch(t *testing.T) {
	truncateTables(t)

	plan := &SubscriptionPlan{
		Id:            7701,
		Title:         "Empty",
		PriceAmount:   10,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   1000,
	}
	seedSubscriptionResetPlan(t, plan)

	count := syncPlanQuotaForTest(t, plan.Id, 5000)

	assert.Zero(t, count)
}

func TestSyncPlanQuotaToActiveSubscriptionsTxUnlimitedNoClamp(t *testing.T) {
	truncateTables(t)

	now := GetDBTimestamp()
	plan := &SubscriptionPlan{
		Id:            7801,
		Title:         "Unlimited",
		PriceAmount:   10,
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		TotalAmount:   0,
	}
	seedSubscriptionResetPlan(t, plan)
	activeEnd := now + 30*24*3600
	seedSubscriptionResetSub(t, &UserSubscription{Id: 7901, UserId: 401, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 800, StartTime: now - 3600, EndTime: activeEnd, Status: "active"})

	count := syncPlanQuotaForTest(t, plan.Id, 0)

	assert.Equal(t, 1, count)
	sub := getSubscriptionResetSub(t, 7901)
	assert.Zero(t, sub.AmountTotal)
	assert.EqualValues(t, 800, sub.AmountUsed)
}

func TestSyncPlanQuotaToActiveSubscriptionsTxInvalidArgs(t *testing.T) {
	truncateTables(t)

	_, err := SyncPlanQuotaToActiveSubscriptionsTx(nil, 1, 100, 0)
	require.Error(t, err)

	_, err = SyncPlanQuotaToActiveSubscriptionsTx(DB, 0, 100, 0)
	require.Error(t, err)

	_, err = SyncPlanQuotaToActiveSubscriptionsTx(DB, 1, -1, 0)
	require.Error(t, err)
}
