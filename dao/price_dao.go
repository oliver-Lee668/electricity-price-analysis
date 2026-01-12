package dao

import (
	"electricity-price-analysis/db"
	"electricity-price-analysis/entity/do"
	"time"
)

type PriceDao struct{}

func NewPriceDao() PriceDao {
	return PriceDao{}
}

func (d PriceDao) Insert(priceDo do.PriceDo) error {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	if err := db.Table("price").Create(&priceDo).Error; err != nil {
		return err
	}
	return nil
}

// 批量插入
func (d PriceDao) InsertBatch(prices []do.PriceDo) error {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if len(prices) == 0 {
		return nil // 空数据直接返回，避免 panic
	}
	if err := db.Table("price").CreateInBatches(&prices, 100).Error; err != nil {
		return err
	}
	return nil
}


func (d PriceDao) GetAllPrices(startTime, endTime time.Time) ([]do.PriceDo, error) {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	var priceDoList []do.PriceDo
	if err := db.Table("price").Where("time >= ? AND time < ?", startTime, endTime).Find(&priceDoList).Error; err != nil {
		return nil, err
	}
	return priceDoList, nil
}

// GetYesterdayPrices 获取前一天的电价数据
func (d PriceDao) GetYesterdayPrices() ([]do.PriceDo, error) {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer sqlDB.Close()

	// 计算前一天的开始和结束时间（UTC时间）
	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1)
	startTime := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 
	0, 0, time.UTC)
	endTime := startTime.AddDate(0, 0, 1) // 第二天的00:00:00

	var priceDoList []do.PriceDo
	if err := db.Table("price").Where("time >= ? AND time < ?", startTime, endTime).Order("time ASC").
	Find(&priceDoList).Error; err != nil {
		return nil, err
	}
	return priceDoList, nil
}