package db

import (
	"electricity-price-analysis/config"
	"electricity-price-analysis/logger"

	"gorm.io/gorm"
	"gorm.io/driver/mysql"
)

func NewDB() *gorm.DB {
	url := config.Config.Mysql.Username + ":" + config.Config.Mysql.Password + "@tcp(" + config.Config.Mysql.Host +
		":" + config.Config.Mysql.Port + ")/" + config.Config.Mysql.DbName + "?" + config.Config.Mysql.Parameter
	var err error
	db, err := gorm.Open(mysql.Open(url), &gorm.Config{})
	if err != nil {
		logger.Errorf("[An error occurred while connecting to Mysql] error: %v", err)
	}
	//tableMapper := core.NewPrefixMapper(core.SnakeMapper{}, config.Config.Mysql.TablePrefix)
	//Mysql.SetTableMapper(tableMapper)
	return db
}
