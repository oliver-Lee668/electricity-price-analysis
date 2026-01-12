package dao

import (
	"electricity-price-analysis/db"
	"electricity-price-analysis/entity/do"
)

type SaveElectricityDao struct{}

func NewSaveElectricityDao() SaveElectricityDao {
	return SaveElectricityDao{}
}

func (d SaveElectricityDao) Insert(saveElectricityDo do.SaveElectricityDo) error {
	db := db.NewDB()
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	if err := db.Table("save_electricity").Create(&saveElectricityDo).Error; err != nil {
		return err
	}
	return nil
}