package main

import (
	"electricity-price-analysis/config"
	"electricity-price-analysis/logger"

	"electricity-price-analysis/router"
	"electricity-price-analysis/task"

	"github.com/gin-gonic/gin"
)

func main() {
	config.LoadConfig()
	logger.Setup()

	task.StartDailyTask()
	task.ImplementTask()
	task.SettlementTask()
	r := gin.Default()
	r.SetTrustedProxies(nil)
	router.SetupRouter(r)
	r.Run(":8080")
}


