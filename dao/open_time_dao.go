package dao

import (
	"electricity-price-analysis/db"
	"electricity-price-analysis/entity/do"
	"time"
)

type OpenTimeDao struct{}

func NewOpenTimeDao() OpenTimeDao {
	return OpenTimeDao{}
}

func (d OpenTimeDao) Insert(openTimeDo do.OpenTimeDo) error {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	if err := db.Table("open_time").Create(&openTimeDo).Error; err != nil {
		return err
	}
	return nil
}

// 批量插入
func (d OpenTimeDao) InsertBatch(openTimeDoList []do.OpenTimeDo) error {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if len(openTimeDoList) == 0 {
		return nil // 空数据直接返回，避免 panic
	}
	if err := db.Table("open_time").CreateInBatches(&openTimeDoList, 100).Error; err != nil {
		return err
	}
	return nil
}

func (d OpenTimeDao) GetTime() (do.OpenTimeDo, error) {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return do.OpenTimeDo{}, err
	}
	defer sqlDB.Close()

	var openTimeDo do.OpenTimeDo

	// 获取当前时间，并重置秒和纳秒为 0
	now := time.Now().UTC() // 使用 UTC 时间构造
	startOfMinute := time.Date(now.Year(), now.Month(), now.Day(),
		now.Hour(), now.Minute(), 0, 0, time.UTC)
	endOfMinute := startOfMinute.Add(time.Minute)

	if err := db.Table("open_time").
		Where("time >= ? AND time < ?", startOfMinute, endOfMinute).
		First(&openTimeDo).Error; err != nil {
		return do.OpenTimeDo{}, err
	}
	return openTimeDo, nil
}

// GetOpenTimesByHour 根据指定小时查询该小时内的所有开启时间数据
func (d OpenTimeDao) GetOpenTimesByHour(hourTime time.Time) ([]do.OpenTimeDo, error) {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	// 构造小时的开始和结束时间
	startOfHour := time.Date(hourTime.Year(), hourTime.Month(), hourTime.Day(),
		hourTime.Hour(), 0, 0, 0, time.UTC)
	endOfHour := startOfHour.Add(time.Hour)

	var openTimes []do.OpenTimeDo
	if err := db.Table("open_time").
		Where("time >= ? AND time < ?", startOfHour, endOfHour).
		Order("time ASC").
		Find(&openTimes).Error; err != nil {
		return nil, err
	}

	return openTimes, nil
}

// UpdateStateByTimeRange 更新指定时间范围内记录的state字段
func (d OpenTimeDao) UpdateStateByTimeRange(startTime, endTime time.Time, state int) error {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if err := db.Table("open_time").
		Where("time >= ? AND time <= ?", startTime, endTime).
		Update("state", state).Error; err != nil {
		return err
	}
	return nil
}

// GetSPAHeatingDataByDateRange 根据日期范围获取SPA储热数据
func (d OpenTimeDao) GetSPAHeatingDataByDateRange(startDate, endDate time.Time) ([]do.OpenTimeDo, error) {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	var spaHeatingData []do.OpenTimeDo
	if err := db.Table("open_time").
		Where("time >= ? AND time < ? AND state = ?", startDate, endDate, 1).
		Order("time ASC").
		Find(&spaHeatingData).Error; err != nil {
		return nil, err
	}

	return spaHeatingData, nil
}

// CheckSPAHeatingAtTime 检查指定时间是否为SPA储热状态
func (d OpenTimeDao) CheckSPAHeatingAtTime(checkTime time.Time) (bool, error) {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return false, err
	}
	defer sqlDB.Close()

	var count int64
	if err := db.Table("open_time").
		Where("time = ? AND state = ?", checkTime, 1).
		Count(&count).Error; err != nil {
		return false, err
	}

	return count > 0, nil
}

// GetYesterdaySPAHeatingData 获取前一天开启SPA储热的时间点数据
func (d OpenTimeDao) GetYesterdaySPAHeatingData() ([]do.OpenTimeDo, error) {
	// 获取当前时间
	now := time.Now().UTC()

	// 计算前一天的开始和结束时间
	yesterday := now.AddDate(0, 0, -1)
	startOfYesterday := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(),
		0, 0, 0, 0, time.UTC)
	endOfYesterday := startOfYesterday.Add(24 * time.Hour)

	return d.GetSPAHeatingDataByDateRange(startOfYesterday, endOfYesterday)
}

// GetExtendedSPAHeatingData 获取扩展的SPA储热数据，包括跨天连续时间段
func (d OpenTimeDao) GetExtendedSPAHeatingData() ([]do.OpenTimeDo, error) {
	// 获取当前时间
	now := time.Now().UTC()

	// 计算前一天的开始时间
	yesterday := now.AddDate(0, 0, -1)
	startOfYesterday := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(),
		0, 0, 0, 0, time.UTC)

	// 检查前一天0点是否在SPA储热状态
	isSPAAtMidnight, err := d.CheckSPAHeatingAtTime(startOfYesterday)
	if err != nil {
		return nil, err
	}

	// 如果前一天0点不在SPA储热状态，直接返回前一天的数据
	if !isSPAAtMidnight {
		return d.GetYesterdaySPAHeatingData()
	}

	// 如果前一天0点在SPA储热状态，需要向前查找连续的SPA储热时间段
	var extendedSPAData []do.OpenTimeDo
	currentCheckTime := startOfYesterday.Add(-time.Hour) // 从前一天23点开始向前查找

	// 向前查找连续的SPA储热时间段，只收集连续的小时
	for {
		isSPA, err := d.CheckSPAHeatingAtTime(currentCheckTime)
		if err != nil {
			return nil, err
		}

		if !isSPA {
			// 找到非SPA储热时间，停止查找
			break
		}

		// 添加这个连续的SPA储热时间到扩展数据中
		extendedSPAData = append([]do.OpenTimeDo{{
			Time:  currentCheckTime,
			State: 1,
		}}, extendedSPAData...) // 插入到开头，保持时间顺序

		// 继续向前查找前一个小时
		currentCheckTime = currentCheckTime.Add(-time.Hour)
	}

	// 获取前一天的SPA储热数据
	yesterdaySPAData, err := d.GetYesterdaySPAHeatingData()
	if err != nil {
		return nil, err
	}

	// 合并扩展的SPA储热数据和前一天的数据
	extendedSPAData = append(extendedSPAData, yesterdaySPAData...)
	return extendedSPAData, nil
}
