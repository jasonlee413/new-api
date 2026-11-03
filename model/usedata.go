package model

import (
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// QuotaData 柱状图数据
type QuotaData struct {
	Id          int    `json:"id"`
	UserID      int    `json:"user_id" gorm:"index"`
	Username    string `json:"username" gorm:"index:idx_qdt_model_user_name,priority:2;size:64;default:''"`
	DisplayName string `json:"display_name" gorm:"-:all"` // filled in-memory, not persisted
	ModelName   string `json:"model_name" gorm:"index:idx_qdt_model_user_name,priority:1;size:64;default:''"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint;index:idx_qdt_created_at,priority:2"`
	UseGroup    string `json:"use_group" gorm:"index;size:64;default:''"`
	TokenID     int    `json:"token_id" gorm:"index;default:0"`
	ChannelID   int    `json:"channel_id" gorm:"index;default:0"`
	NodeName    string `json:"node_name" gorm:"index;size:64;default:''"`
	TokenUsed   int    `json:"token_used" gorm:"default:0"`
	Count       int    `json:"count" gorm:"default:0"`
	Quota       int    `json:"quota" gorm:"default:0"`
}

type QuotaDataLogParams struct {
	UserID    int
	Username  string
	ModelName string
	Quota     int
	CreatedAt int64
	TokenUsed int
	UseGroup  string
	TokenID   int
	ChannelID int
	NodeName  string
}

func UpdateQuotaData() {
	for {
		if common.DataExportEnabled {
			common.SysLog(common.LogText("updating dashboard data..."))
			SaveQuotaDataCache()
		}
		time.Sleep(time.Duration(common.DataExportInterval) * time.Minute)
	}
}

var CacheQuotaData = make(map[string]*QuotaData)
var CacheQuotaDataLock = sync.Mutex{}

func logQuotaDataCache(quotaData *QuotaData) {
	key := fmt.Sprintf("%d\x00%s\x00%s\x00%d\x00%s\x00%d\x00%d\x00%s",
		quotaData.UserID,
		quotaData.Username,
		quotaData.ModelName,
		quotaData.CreatedAt,
		quotaData.UseGroup,
		quotaData.TokenID,
		quotaData.ChannelID,
		quotaData.NodeName,
	)
	count := quotaData.Count
	quota := quotaData.Quota
	tokenUsed := quotaData.TokenUsed
	cachedQuotaData, ok := CacheQuotaData[key]
	if ok {
		cachedQuotaData.Count += count
		cachedQuotaData.Quota += quota
		cachedQuotaData.TokenUsed += tokenUsed
		quotaData = cachedQuotaData
	}
	CacheQuotaData[key] = quotaData
}

func LogQuotaData(params QuotaDataLogParams) {
	// 只精确到小时
	createdAt := params.CreatedAt - (params.CreatedAt % 3600)
	quotaData := &QuotaData{
		UserID:    params.UserID,
		Username:  params.Username,
		ModelName: params.ModelName,
		CreatedAt: createdAt,
		UseGroup:  params.UseGroup,
		TokenID:   params.TokenID,
		ChannelID: params.ChannelID,
		NodeName:  params.NodeName,
		Count:     1,
		Quota:     params.Quota,
		TokenUsed: params.TokenUsed,
	}

	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	logQuotaDataCache(quotaData)
}

func SaveQuotaDataCache() {
	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	size := len(CacheQuotaData)
	// 如果缓存中有数据，就保存到数据库中
	// 1. 先查询数据库中是否有数据
	// 2. 如果有数据，就更新数据
	// 3. 如果没有数据，就插入数据
	for _, quotaData := range CacheQuotaData {
		quotaDataDB := &QuotaData{}
		DB.Table("quota_data").
			Where("user_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ?",
				quotaData.UserID, quotaData.Username, quotaData.ModelName, quotaData.CreatedAt, quotaData.UseGroup, quotaData.TokenID, quotaData.ChannelID, quotaData.NodeName).
			First(quotaDataDB)
		if quotaDataDB.Id > 0 {
			//quotaDataDB.Count += quotaData.Count
			//quotaDataDB.Quota += quotaData.Quota
			//DB.Table("quota_data").Save(quotaDataDB)
			increaseQuotaData(quotaData)
		} else {
			DB.Table("quota_data").Create(quotaData)
		}
	}
	CacheQuotaData = make(map[string]*QuotaData)
	common.SysLog(common.LogText("saved dashboard data, %d records", size))
}

func increaseQuotaData(quotaData *QuotaData) {
	err := DB.Table("quota_data").
		Where("user_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ?",
			quotaData.UserID, quotaData.Username, quotaData.ModelName, quotaData.CreatedAt, quotaData.UseGroup, quotaData.TokenID, quotaData.ChannelID, quotaData.NodeName).
		Updates(map[string]any{
			"count":      gorm.Expr("count + ?", quotaData.Count),
			"quota":      gorm.Expr("quota + ?", quotaData.Quota),
			"token_used": gorm.Expr("token_used + ?", quotaData.TokenUsed),
		}).Error
	if err != nil {
		common.SysLog(common.LogText("increaseQuotaData error: %s", err))
	}
}

// GetQuotaDataByUsernames queries quota data filtered by a set of usernames (IN) and token IDs (IN).
func GetQuotaDataByUsernames(usernames []string, tokenIds []int, startTime int64, endTime int64) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	query := DB.Table("quota_data").
		Select("user_id, username, model_name, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("created_at >= ? and created_at <= ?", startTime, endTime)
	if len(usernames) > 0 {
		query = query.Where("username IN ?", usernames)
	}
	if len(tokenIds) > 0 {
		query = query.Where("token_id IN ?", tokenIds)
	}
	err = query.
		Group("user_id, username, model_name, created_at").
		Find(&quotaDatas).Error
	return quotaDatas, err
}

func GetQuotaDataByUserId(userId int, startTime int64, endTime int64, tokenIds []int) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	query := DB.Table("quota_data").
		Select("user_id, username, model_name, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("user_id = ? and created_at >= ? and created_at <= ?", userId, startTime, endTime)
	if len(tokenIds) > 0 {
		query = query.Where("token_id IN ?", tokenIds)
	}
	err = query.
		Group("user_id, username, model_name, created_at").
		Find(&quotaDatas).Error
	return quotaDatas, err
}

func GetQuotaDataGroupByUser(startTime int64, endTime int64) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	err = DB.Table("quota_data").
		Select("user_id, username, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("created_at >= ? and created_at <= ?", startTime, endTime).
		Group("user_id, username, created_at").
		Find(&quotaDatas).Error
	if err != nil {
		return nil, err
	}
	if err = fillQuotaUserDisplayNames(quotaDatas); err != nil {
		return nil, err
	}
	return quotaDatas, nil
}

func GetAllQuotaDates(startTime int64, endTime int64, usernames []string, tokenIds []int) (quotaData []*QuotaData, err error) {
	if len(usernames) > 0 {
		return GetQuotaDataByUsernames(usernames, tokenIds, startTime, endTime)
	}
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	// only select model_name, sum(count) as count, sum(quota) as quota, model_name, created_at from quota_data group by model_name, created_at;
	//err = DB.Table("quota_data").Where("created_at >= ? and created_at <= ?", startTime, endTime).Find(&quotaDatas).Error
	query := DB.Table("quota_data").
		Select("model_name, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used, created_at").
		Where("created_at >= ? and created_at <= ?", startTime, endTime)
	if len(tokenIds) > 0 {
		query = query.Where("token_id IN ?", tokenIds)
	}
	err = query.Group("model_name, created_at").Find(&quotaDatas).Error
	return quotaDatas, err
}

// GetDistinctQuotaUsernames returns the distinct usernames that have quota
// data, used to populate the admin username filter options.
func GetDistinctQuotaUsernames() ([]string, error) {
	var usernames []string
	err := DB.Table("quota_data").
		Where("username != ''").
		Distinct().
		Order("username").
		Pluck("username", &usernames).Error
	return usernames, err
}

// ============================================================================
// Token (Key) quota data queries
// ============================================================================

// TokenQuotaData is the result shape for per-token quota aggregation.
type TokenQuotaData struct {
	TokenID     int    `json:"token_id"`
	TokenName   string `json:"token_name"`
	UserID      int    `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	CreatedAt   int64  `json:"created_at"`
	Count       int    `json:"count"`
	Quota       int    `json:"quota"`
	TokenUsed   int    `json:"token_used"`
}

// GetQuotaDataGroupByToken aggregates quota data grouped by token_id and created_at.
// If usernames is non-empty, it further filters by those usernames.
// Admin only: no user_id restriction.
func GetQuotaDataGroupByToken(startTime int64, endTime int64, usernames []string) ([]*TokenQuotaData, error) {
	var rows []*TokenQuotaData
	query := DB.Table("quota_data").
		Select("token_id, user_id, username, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("created_at >= ? and created_at <= ?", startTime, endTime).
		Where("token_id > 0") // exclude records without a token
	if len(usernames) > 0 {
		query = query.Where("username IN ?", usernames)
	}
	err := query.
		Group("token_id, user_id, username, created_at").
		Order("quota DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if err = fillTokenNames(rows); err != nil {
		return nil, err
	}
	if err = fillTokenUserDisplayNames(rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// GetDistinctQuotaTokenUsernames returns the distinct usernames that have
// token-level quota data, used to populate the admin username filter options.
func GetDistinctQuotaTokenUsernames() ([]string, error) {
	var usernames []string
	err := DB.Table("quota_data").
		Where("token_id > 0").
		Where("username != ''").
		Distinct().
		Order("username").
		Pluck("username", &usernames).Error
	return usernames, err
}

// GetQuotaDataByUserToken aggregates quota data grouped by token_id and created_at,
// restricted to the given user_id. Used for normal users viewing their own keys.
func GetQuotaDataByUserToken(userId int, startTime int64, endTime int64) ([]*TokenQuotaData, error) {
	var rows []*TokenQuotaData
	err := DB.Table("quota_data").
		Select("token_id, user_id, username, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("user_id = ? and created_at >= ? and created_at <= ?", userId, startTime, endTime).
		Where("token_id > 0").
		Group("token_id, user_id, username, created_at").
		Order("quota DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if err = fillTokenNames(rows); err != nil {
		return nil, err
	}
	if err = fillTokenUserDisplayNames(rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// ModelQuotaData is the result shape for per-model quota aggregation of a
// single token, used by the dashboard key drill-down view.
type ModelQuotaData struct {
	ModelName string `json:"model_name"`
	Count     int    `json:"count"`
	Quota     int    `json:"quota"`
	TokenUsed int    `json:"token_used"`
}

// GetQuotaDataGroupByModel aggregates quota data by model for a single token
// within a time range. When userId > 0 the query is additionally restricted to
// that user, which keeps non-admin callers from reading other users' keys.
func GetQuotaDataGroupByModel(tokenId int, userId int, startTime int64, endTime int64) ([]*ModelQuotaData, error) {
	var rows []*ModelQuotaData
	query := DB.Table("quota_data").
		Select("model_name, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("token_id = ? and created_at >= ? and created_at <= ?", tokenId, startTime, endTime)
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	err := query.
		Group("model_name").
		Order("quota DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// GetUserQuotaDataGroupByModel aggregates quota data by model for a single
// user (matched by the username snapshot) within a time range, powering the
// dashboard user drill-down view.
func GetUserQuotaDataGroupByModel(username string, startTime int64, endTime int64) ([]*ModelQuotaData, error) {
	var rows []*ModelQuotaData
	err := DB.Table("quota_data").
		Select("model_name, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("username = ? and created_at >= ? and created_at <= ?", username, startTime, endTime).
		Group("model_name").
		Order("quota DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// fillTokenNames batch-loads token names from the tokens table and assigns them
// to TokenQuotaData rows. Deleted tokens leave TokenName empty so the frontend
// can render a localized "deleted" label.
func fillTokenNames(rows []*TokenQuotaData) error {
	tokenIDSet := make(map[int]struct{})
	tokenIDs := make([]int, 0)
	for _, row := range rows {
		if row.TokenID == 0 {
			continue
		}
		if _, ok := tokenIDSet[row.TokenID]; ok {
			continue
		}
		tokenIDSet[row.TokenID] = struct{}{}
		tokenIDs = append(tokenIDs, row.TokenID)
	}
	if len(tokenIDs) == 0 {
		return nil
	}

	var tokens []struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := DB.Model(&Token{}).Select("id, name").Where("id IN ?", tokenIDs).Find(&tokens).Error; err != nil {
		return err
	}
	tokenNameByID := make(map[int]string, len(tokens))
	for _, token := range tokens {
		tokenNameByID[token.Id] = token.Name
	}
	for _, row := range rows {
		if name := tokenNameByID[row.TokenID]; name != "" {
			row.TokenName = name
		}
	}
	return nil
}

// loadUserDisplayNames batch-loads non-empty display names keyed by user id.
// Empty display names are omitted so callers fall back to the username.
func loadUserDisplayNames(userIDs []int) (map[int]string, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	var users []struct {
		Id          int    `gorm:"column:id"`
		DisplayName string `gorm:"column:display_name"`
	}
	if err := DB.Model(&User{}).Select("id, display_name").Where("id IN ?", userIDs).Find(&users).Error; err != nil {
		return nil, err
	}
	displayNameByID := make(map[int]string, len(users))
	for _, user := range users {
		if user.DisplayName != "" {
			displayNameByID[user.Id] = user.DisplayName
		}
	}
	return displayNameByID, nil
}

// fillQuotaUserDisplayNames attaches display names to user-level quota rows.
func fillQuotaUserDisplayNames(rows []*QuotaData) error {
	userIDSet := make(map[int]struct{})
	userIDs := make([]int, 0)
	for _, row := range rows {
		if row.UserID == 0 {
			continue
		}
		if _, ok := userIDSet[row.UserID]; ok {
			continue
		}
		userIDSet[row.UserID] = struct{}{}
		userIDs = append(userIDs, row.UserID)
	}
	displayNameByID, err := loadUserDisplayNames(userIDs)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if name := displayNameByID[row.UserID]; name != "" {
			row.DisplayName = name
		}
	}
	return nil
}

// fillTokenUserDisplayNames attaches display names to token-level quota rows.
func fillTokenUserDisplayNames(rows []*TokenQuotaData) error {
	userIDSet := make(map[int]struct{})
	userIDs := make([]int, 0)
	for _, row := range rows {
		if row.UserID == 0 {
			continue
		}
		if _, ok := userIDSet[row.UserID]; ok {
			continue
		}
		userIDSet[row.UserID] = struct{}{}
		userIDs = append(userIDs, row.UserID)
	}
	displayNameByID, err := loadUserDisplayNames(userIDs)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if name := displayNameByID[row.UserID]; name != "" {
			row.DisplayName = name
		}
	}
	return nil
}
