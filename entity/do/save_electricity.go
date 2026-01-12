package do

import "time"

type SaveElectricityDo struct {
	ID              int       `gorm:"primary_key;column:id" json:"id"`
	Date            time.Time `gorm:"column:date" json:"date"`
	SaveElectricity float64   `gorm:"column:save_electricity" json:"saveElectricity"`
	CreateTime      time.Time `gorm:"column:create_time" json:"createTime"`
	UpdateTime      time.Time `gorm:"column:update_time" json:"updateTime"`
}

func (d *SaveElectricityDo) TableName() string {
	return "save_electricity"
}
