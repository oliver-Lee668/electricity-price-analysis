package do

import (
	"time"
)

type OpenTimeDo struct {
	ID         int       `gorm:"primary_key;column:id" json:"id"`
	Time       time.Time `gorm:"column:time" json:"time"`
	State      int       `gorm:"column:state" json:"state"`
	CreateTime time.Time `gorm:"column:create_time" json:"createTime"`
	UpdateTime time.Time `gorm:"column:update_time" json:"updateTime"`
}
func (d *OpenTimeDo) TableName() string {
	return "open_time"
}
