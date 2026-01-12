package do

import "time"

type PriceDo struct {
	ID               int       `gorm:"primary_key;column:id" json:"id"`
	Time             time.Time `gorm:"column:time" json:"time"`
	ElectricityPrice float64   `gorm:"column:electricity_price" json:"electricityPrice"` //  电价
	CreateTime       time.Time `gorm:"column:create_time" json:"createTime"`
	UpdateTime       time.Time `gorm:"column:update_time" json:"updateTime"`
}

func (d *PriceDo) TableName() string {
	return "price"
}
