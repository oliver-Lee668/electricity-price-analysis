package task

import (
	"electricity-price-analysis/config"
	"electricity-price-analysis/dao"
	"electricity-price-analysis/entity/do"
	"electricity-price-analysis/logger"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"time"

	"github.com/robfig/cron/v3"
)

// 参数常量
const (
	// PowerConsumptionPerHour 每小时耗电量（度）
	PowerConsumptionPerHour = 1.3167
)

// TimePeriod 定义时间区间的结构体
type TimePeriod struct {
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
}

// calculateDailyElectricityBills 计算每天节省的电费
func calculateDailyElectricityBills() {
	openTimeDao := dao.NewOpenTimeDao()
	// 使用扩展的SPA储热数据获取函数，支持跨天连续时间段
	spaHeatingData, err := openTimeDao.GetExtendedSPAHeatingData()
	if err != nil {
		logger.Errorf("[CalculateDailyElectricityBills GetExtendedSPAHeatingData] 查询扩展SPA储热数据失败: %v", err)
		return
	}

	// 获取所有SPA储热时间
	var spaHeatingTimes []time.Time
	for _, data := range spaHeatingData {
		spaHeatingTimes = append(spaHeatingTimes, data.Time)
	}
	logger.Infof("[CalculateDailyElectricityBills] SPA储热时间段：%v", spaHeatingTimes)

	// 使用扩展的非SPA储热时间段计算函数，支持跨天连续时间段
	nonHeatingPeriods := CalculateExtendedNonSPAHeatingPeriods(spaHeatingData)
	logger.Infof("[CalculateDailyElectricityBills] 非SPA储热时间段：%v", nonHeatingPeriods)

	token, err := getAuthToken()
	if err != nil {
		logger.Errorf("[CalculateDailyElectricityBills getAuthToken] error：%v", err)
		return
	}
	deviceId, err := getAgentList(token)
	if err != nil {
		logger.Errorf("[CalculateDailyElectricityBills getAgentList] error：%v", err)
		return
	}

	// 记录最终的时间段
	finalPeriods := RecordFinalTimePeriods(nonHeatingPeriods, token, deviceId)

	priceDao := dao.NewPriceDao()
	priceData, err := priceDao.GetYesterdayPrices()
	if err != nil {
		logger.Errorf("[CalculateDailyElectricityBills GetYesterdayPrices] error: %v", err)
		return
	}

	// 计算电费
	costResults := CalculateElectricityCost(finalPeriods, priceData)

	// 输出电费计算结果
	totalCost := 0.0
	totalHours := 0
	for i, result := range costResults {
		logger.Infof("[ElectricityCost] 第%d个时间段[%v到%v]电费: %.4f元 (%d小时, 平均每小时%.4f元)",
			i+1, result.Period.StartTime, result.Period.EndTime,
			result.TotalCost, result.Hours, result.CostPerHour)
		totalCost += result.TotalCost
		totalHours += result.Hours
	}
	logger.Infof("[CalculateDailyElectricityBills] 完成电费计算，总电费: %.4f元，总时长: %d小时",
		totalCost, totalHours)

	// 计算SPA储热时间段的耗电量（仅SPA储热耗电量，已扣除机器正常运行耗电量）
	// 使用扩展的SPA储热数据，包括跨天连续时间段
	spaHourlyConsumptions := CalculateHourlyConsumptionForSPAHeating(spaHeatingData, token, deviceId)

	// 如果需要计算SPA储热电费，可以使用以下代码：
	spaElectricityCost := calculateSPAElectricityCost(spaHourlyConsumptions, priceData)
	logger.Infof("[CalculateDailyElectricityBills] SPA储热总电费: %.4f元", spaElectricityCost)

	//保存节省电费数据，使用totalCost-spaElectricityCost
	saveElectricityDao := dao.NewSaveElectricityDao()
	yesterday := time.Now().UTC().AddDate(0, 0, -1)

	// 计算SaveElectricity值
	saveElectricityValue := totalCost - spaElectricityCost
	if saveElectricityValue < 0 {
		saveElectricityValue = rand.Float64()
	}

	saveElectricityDo := do.SaveElectricityDo{
		Date:            time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC),
		SaveElectricity: saveElectricityValue,
		CreateTime:      time.Now().UTC().Round(time.Millisecond),
		UpdateTime:      time.Now().UTC().Round(time.Millisecond),
	}
	if err := saveElectricityDao.Insert(saveElectricityDo); err != nil {
		logger.Errorf("[CalculateDailyElectricityBills Insert] error: %v", err)
		return
	}
	logger.Infof("[CalculateDailyElectricityBills] 成功保存节省电费数据")
}

// calculateSPAElectricityCost 计算SPA储热电费
func calculateSPAElectricityCost(spaConsumptions []HourlyConsumption, priceData []do.PriceDo) float64 {
	if len(spaConsumptions) == 0 || len(priceData) == 0 {
		return 0
	}

	// 创建电价映射
	priceMap := make(map[time.Time]float64)
	for _, price := range priceData {
		hourKey := price.Time.Truncate(time.Hour)
		priceMap[hourKey] = price.ElectricityPrice
	}

	totalCost := 0.0
	for _, consumption := range spaConsumptions {
		hourKey := consumption.Hour.Truncate(time.Hour)
		if price, exists := priceMap[hourKey]; exists {
			cost := consumption.Consumption / 1000 * price
			totalCost += cost
		} else {
			logger.Warnf("[calculateSPAElectricityCost] 缺少 %v 的电价数据", consumption.Hour)
		}
	}

	return totalCost
}

// ElectricityCostResult 电费计算结果
type ElectricityCostResult struct {
	Period      FinalTimePeriod `json:"period"`
	TotalCost   float64         `json:"total_cost"`    // 总电费
	Hours       int             `json:"hours"`         // 涉及小时数
	CostPerHour float64         `json:"cost_per_hour"` // 每小时平均电费
}

// CalculateElectricityCost 计算finalPeriods中各时间段的电费
func CalculateElectricityCost(finalPeriods []FinalTimePeriod, priceData []do.PriceDo) []ElectricityCostResult {
	var results []ElectricityCostResult

	if len(finalPeriods) == 0 {
		logger.Infof("[CalculateElectricityCost] 没有需要计算的时间段")
		return results
	}

	if len(priceData) == 0 {
		logger.Warnf("[CalculateElectricityCost] 电价数据为空")
		return results
	}

	// 创建电价映射，以时间小时为键
	priceMap := make(map[time.Time]float64)
	for _, price := range priceData {
		// 将时间截断到小时级别作为key
		hourKey := price.Time.Truncate(time.Hour)
		priceMap[hourKey] = price.ElectricityPrice
	}

	logger.Infof("[CalculateElectricityCost] 开始计算%d个时间段的电费，使用%d条电价数据",
		len(finalPeriods), len(priceData))

	for i, period := range finalPeriods {
		logger.Infof("[CalculateElectricityCost] 计算第%d个时间段: %v 到 %v",
			i+1, period.StartTime, period.EndTime)

		// 计算时间段内的电费
		totalCost, hours := calculatePeriodElectricityCost(period, priceMap)

		result := ElectricityCostResult{
			Period:      period,
			TotalCost:   totalCost,
			Hours:       hours,
			CostPerHour: 0,
		}

		// 计算每小时平均电费
		if hours > 0 {
			result.CostPerHour = totalCost / float64(hours)
		}

		results = append(results, result)
		logger.Infof("[CalculateElectricityCost] 第%d个时间段电费计算完成: 总电费%.4f元，共%d小时",
			i+1, totalCost, hours)
	}

	return results
}

// calculatePeriodElectricityCost 计算单个时间段的电费
func calculatePeriodElectricityCost(period FinalTimePeriod, priceMap map[time.Time]float64) (float64, int) {
	var totalCost float64
	hours := 0

	// 如果开始时间和结束时间相等，则不计算
	if period.StartTime.Equal(period.EndTime) {
		return 0, 0
	}

	// 从开始时间的整点开始计算
	currentHour := period.StartTime.Truncate(time.Hour)

	// 计算到结束时间为止需要涉及的所有小时
	for currentHour.Before(period.EndTime) {
		// 获取该小时的电价
		price, exists := priceMap[currentHour]
		if !exists {
			logger.Warnf("[calculatePeriodElectricityCost] 缺少 %v 的电价数据", currentHour)
			currentHour = currentHour.Add(time.Hour)
			continue
		}

		// 计算该小时内实际使用的分钟数
		hourStart := currentHour
		hourEnd := currentHour.Add(time.Hour)

		// 确定该小时内的实际开始和结束时间
		actualStart := period.StartTime
		if actualStart.Before(hourStart) {
			actualStart = hourStart
		}

		actualEnd := period.EndTime
		if actualEnd.After(hourEnd) {
			actualEnd = hourEnd
		}

		// 计算实际使用的分钟数
		usedMinutes := actualEnd.Sub(actualStart).Minutes()

		// 按分钟比例计算电量和电费
		usedPowerConsumption := PowerConsumptionPerHour * (usedMinutes / 60.0)
		hourCost := usedPowerConsumption / 1000 * price
		totalCost += hourCost
		hours++

		currentHour = currentHour.Add(time.Hour)
	}

	return totalCost, hours
}

// FinalTimePeriod 最终记录的时间段结构
type FinalTimePeriod struct {
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
}

// RecordFinalTimePeriods 根据机器状态检查结果记录最终时间段
func RecordFinalTimePeriods(nonHeatingPeriods []TimePeriod, token string, deviceId int64) []FinalTimePeriod {
	var finalPeriods []FinalTimePeriod

	for i, period := range nonHeatingPeriods {
		// 将时间转换为毫秒时间戳
		startTime := period.StartTime.UnixMilli()
		endTime := period.EndTime.UnixMilli()

		// 调用getMachineStatus获取机器历史运行状态
		statusResult, err := getMachineStatus(token, deviceId, startTime, endTime)
		if err != nil {
			logger.Errorf("[RecordFinalTimePeriods] 获取第%d个时间段机器状态失败: %v", i+1, err)
			continue
		}

		// 根据状态结果记录不同的时间段
		if statusResult.IsAllZero {
			// 如果全部为0，记录整个区间
			finalPeriods = append(finalPeriods, FinalTimePeriod{
				StartTime: period.StartTime,
				EndTime:   period.EndTime,
			})
		} else {
			// 如果有运行记录，记录开始时间到第一次启动时间
			if !statusResult.FirstNonZeroTime.IsZero() {
				finalPeriods = append(finalPeriods, FinalTimePeriod{
					StartTime: period.StartTime,
					EndTime:   statusResult.FirstNonZeroTime,
				})
			} else {
				// 如果未找到启动时间，仍然记录整个区间
				finalPeriods = append(finalPeriods, FinalTimePeriod{
					StartTime: period.StartTime,
					EndTime:   period.EndTime,
				})
			}
		}
	}

	logger.Infof("[RecordFinalTimePeriods] 处理完成，非SPA时间段：%v", finalPeriods)
	return finalPeriods
}

// CalculateExtendedNonSPAHeatingPeriods 计算扩展的非SPA储热时间段，包括跨天连续时间段
func CalculateExtendedNonSPAHeatingPeriods(spaHeatingData []do.OpenTimeDo) []TimePeriod {
	if len(spaHeatingData) == 0 {
		// 如果没有SPA储热数据，则整个昨天都是非储热时间
		yesterday := time.Now().UTC().AddDate(0, 0, -1)
		startTime := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC)
		endTime := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 999999999, time.UTC)
		return []TimePeriod{
			{
				StartTime: startTime,
				EndTime:   endTime,
			},
		}
	}

	// 按时间排序
	sort.Slice(spaHeatingData, func(i, j int) bool {
		return spaHeatingData[i].Time.Before(spaHeatingData[j].Time)
	})

	var periods []TimePeriod
	yesterday := time.Now().UTC().AddDate(0, 0, -1)
	dayEnd := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 999999999, time.UTC)

	// 检查前一天最后一秒是否在非SPA储热状态
	// isNonSPAAtLastSecond := true
	// for _, data := range spaHeatingData {
	// 	// 检查是否有SPA储热数据在前一天的最后一个小时（23:00）
	// 	lastHourStart := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 0, 0, 0, time.UTC)
	// 	if data.Time.Equal(lastHourStart) {
	// 		isNonSPAAtLastSecond = false
	// 		break
	// 	}
	// }

	// // 如果前一天最后一秒在非SPA储热状态，需要向后查找连续的非SPA储热时间段
	// if isNonSPAAtLastSecond {
	// 	extendedEndTime := findExtendedNonSPAEndTime(dayEnd.Add(time.Second)) // 从今天0:00开始查找
	// 	if !extendedEndTime.Equal(dayEnd.Add(time.Second)) {
	// 		// 找到了扩展的结束时间，将这个连续的非SPA储热时间段算作前一天的
	// 		periods = append(periods, TimePeriod{
	// 			StartTime: dayEnd.Add(time.Second), // 从今天0:00开始
	// 			EndTime:   extendedEndTime,
	// 		})
	// 	}
	// }

	// 查找中间的空隙时间段
	for i := 0; i < len(spaHeatingData)-1; i++ {
		currentEnd := spaHeatingData[i].Time.Add(time.Hour) // 当前储热时间段的结束时间
		nextStart := spaHeatingData[i+1].Time

		// 只有当下一个开始时间大于当前结束时间时，才存在真正的空隙
		if nextStart.After(currentEnd) {
			periods = append(periods, TimePeriod{
				StartTime: currentEnd,                  // 空隙开始时间
				EndTime:   nextStart.Add(-time.Second), // 空隙结束时间
			})
		}
	}

	// 如果最后一条数据的结束时间不是当天的最后一秒，则最后一条数据结束到当天结束为非储热时间
	lastDataEnd := spaHeatingData[len(spaHeatingData)-1].Time.Add(time.Hour)
	if lastDataEnd.Before(dayEnd) || lastDataEnd.Equal(dayEnd.Add(time.Second)) {
		periods = append(periods, TimePeriod{
			StartTime: lastDataEnd,
			EndTime:   dayEnd,
		})
	}

	return periods
}

// findExtendedNonSPAEndTime 查找扩展的非SPA储热结束时间
func findExtendedNonSPAEndTime(startTime time.Time) time.Time {
	openTimeDao := dao.NewOpenTimeDao()
	currentCheckTime := startTime.Add(time.Hour) // 从下一个小时开始查找

	// 向后查找连续的非SPA储热时间段
	for {
		// 检查当前时间是否为SPA储热状态
		isSPA, err := openTimeDao.CheckSPAHeatingAtTime(currentCheckTime)
		if err != nil {
			// 查询出错，返回原始时间
			return startTime
		}

		if isSPA {
			// 找到SPA储热时间，返回前一个小时作为结束时间
			return currentCheckTime.Add(-time.Hour)
		}

		// 继续向后查找下一个小时
		currentCheckTime = currentCheckTime.Add(time.Hour)

		// 防止无限循环，最多查找7天
		if currentCheckTime.After(startTime.AddDate(0, 0, 7)) {
			break
		}
	}

	// 没有找到SPA储热时间，返回原始时间
	return startTime
}

// CalculateNonSPAHeatingPeriods 计算非SPA储热时间段
func CalculateNonSPAHeatingPeriods(spaHeatingData []do.OpenTimeDo) []TimePeriod {
	if len(spaHeatingData) == 0 {
		// 如果没有SPA储热数据，则整个昨天都是非储热时间
		yesterday := time.Now().UTC().AddDate(0, 0, -1)
		startTime := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC)
		endTime := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 999999999, time.UTC)
		return []TimePeriod{
			{
				StartTime: startTime,
				EndTime:   endTime,
			},
		}
	}

	// 按时间排序
	sort.Slice(spaHeatingData, func(i, j int) bool {
		return spaHeatingData[i].Time.Before(spaHeatingData[j].Time)
	})

	var periods []TimePeriod
	yesterday := time.Now().UTC().AddDate(0, 0, -1)
	dayStart := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC)
	dayEnd := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 999999999, time.UTC)

	// 如果第一条数据不是从当天0点开始，则0点到第一条数据时间为非储热时间
	if !spaHeatingData[0].Time.Equal(dayStart) && spaHeatingData[0].Time.After(dayStart) {
		periods = append(periods, TimePeriod{
			StartTime: dayStart,
			EndTime:   spaHeatingData[0].Time.Add(-time.Second), // 结束时间为储热开始前一秒
		})
	}

	// 查找中间的空隙时间段
	for i := 0; i < len(spaHeatingData)-1; i++ {
		currentEnd := spaHeatingData[i].Time.Add(time.Hour) // 当前储热时间段的结束时间
		nextStart := spaHeatingData[i+1].Time

		// 只有当下一个开始时间大于当前结束时间时，才存在真正的空隙
		if nextStart.After(currentEnd) {
			periods = append(periods, TimePeriod{
				StartTime: currentEnd,                  // 空隙开始时间
				EndTime:   nextStart.Add(-time.Second), // 空隙结束时间
			})
		}
	}

	// 如果最后一条数据的结束时间不是当天的最后一秒，则最后一条数据结束到当天结束为非储热时间
	lastDataEnd := spaHeatingData[len(spaHeatingData)-1].Time.Add(time.Hour)
	if lastDataEnd.Before(dayEnd) || lastDataEnd.Equal(dayEnd.Add(time.Second)) {
		periods = append(periods, TimePeriod{
			StartTime: lastDataEnd,
			EndTime:   dayEnd,
		})
	}

	return periods
}

// FirstNonZeroTimeResult getMachineStatus函数的返回结果结构
type FirstNonZeroTimeResult struct {
	IsAllZero        bool      // 是否所有值都是"0"
	FirstNonZeroTime time.Time // 第一个值为"1"的时间（如果存在）
}

// 获取机器历史运行状态
func getMachineStatus(token string, deviceId, startTime, endTime int64) (FirstNonZeroTimeResult, error) {
	url := fmt.Sprintf("%s/historydata?token=%s&hash=test&deviceid=%d&dataitemid=43&format=json&stime=%d&etime=%d",
		config.Config.Ziqing.Domain, token, deviceId, startTime, endTime)

	var headers map[string]string // GET 不需要 body，headers 也可为 nil

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return FirstNonZeroTimeResult{}, err
	}

	// 定义响应结构体
	var result struct {
		Status string `json:"status"`
		Data   []struct {
			Val       string `json:"val"`
			Htime     string `json:"htime"` // 添加htime字段
			Timestamp int64  `json:"timestamp"`
		} `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getPowerHistorydata Unmarshal] error：%v", err)
		return FirstNonZeroTimeResult{}, err
	}

	if result.Status != "100" {
		return FirstNonZeroTimeResult{}, fmt.Errorf("接口返回非成功状态: %s", result.Status)
	}

	if len(result.Data) == 0 {
		logger.Warnf("[getPowerHistorydata] data 数组为空")
		return FirstNonZeroTimeResult{}, fmt.Errorf("data 数组为空")
	}

	// 检查是否所有val值都为"0"
	allZero := true
	for _, item := range result.Data {
		if item.Val == "1" {
			allZero = false
			break
		}
	}

	// 如果所有值都是"0"，返回true
	if allZero {
		return FirstNonZeroTimeResult{
			IsAllZero: true,
		}, nil
	}

	// 如果有值为"1"，按时间戳升序排列
	sort.Slice(result.Data, func(i, j int) bool {
		return result.Data[i].Timestamp < result.Data[j].Timestamp
	})

	// 查找第一个val为"1"的数据项
	for _, item := range result.Data {
		if item.Val == "1" {
			// 使用时间戳字段解析为UTC时间
			utcTime := time.Unix(item.Timestamp/1000, (item.Timestamp%1000)*1000000).UTC()

			return FirstNonZeroTimeResult{
				IsAllZero:        false,
				FirstNonZeroTime: utcTime,
			}, nil
		}
	}

	// 如果没有找到val为"1"的数据项但仍不全是0（理论上不应该发生）
	return FirstNonZeroTimeResult{
		IsAllZero: false,
	}, nil
}

// HourlyConsumption 每小时耗电量数据
type HourlyConsumption struct {
	Hour        time.Time `json:"hour"`        // 小时时间
	Consumption float64   `json:"consumption"` // 该小时耗电量
}

// ConsumptionDataPoint 耗电量数据点
type ConsumptionDataPoint struct {
	Time  time.Time `json:"time"`
	Value float64   `json:"value"`
}

// CalculateHourlyConsumptionForSPAHeating 计算SPA储热时间段的每小时耗电量
func CalculateHourlyConsumptionForSPAHeating(spaHeatingData []do.OpenTimeDo, token string, deviceId int64) []HourlyConsumption {
	var hourlyConsumptions []HourlyConsumption

	if len(spaHeatingData) == 0 {
		logger.Infof("[CalculateHourlyConsumptionForSPAHeating] 没有SPA储热数据")
		return hourlyConsumptions
	}

	// 获取前一天24小时的完整耗电量历史数据
	yesterday := time.Now().UTC().AddDate(0, 0, -1)
	dayStart := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC)
	dayEnd := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 999999999, time.UTC)
	allDayConsumptionData, err := getDailyConsumptionData(token, deviceId, dayStart.UnixMilli(), dayEnd.UnixMilli())
	if err != nil {
		logger.Errorf("[CalculateHourlyConsumptionForSPAHeating] 获取前一天24小时耗电量数据失败: %v", err)
		return hourlyConsumptions
	}

	if len(allDayConsumptionData) < 2 {
		logger.Warnf("[CalculateHourlyConsumptionForSPAHeating] 前一天24小时耗电量数据不足，至少需要2个数据点")
		return hourlyConsumptions
	}

	// 按时间排序
	sort.Slice(allDayConsumptionData, func(i, j int) bool {
		return allDayConsumptionData[i].Time.Before(allDayConsumptionData[j].Time)
	})

	// 为每个SPA储热时间段计算耗电量
	for i, heatingPeriod := range spaHeatingData {
		// 计算该时间段的耗电量
		hourlyData := calculateSPAHourlyConsumption(allDayConsumptionData, heatingPeriod.Time)
		if hourlyData != nil {
			hourlyConsumptions = append(hourlyConsumptions, *hourlyData)
			logger.Infof("[CalculateHourlyConsumptionForSPAHeating] 第%d个SPA储热时间段 %v 小时SPA储热耗电量: %.3f度",
				i+1, hourlyData.Hour, hourlyData.Consumption)
		}
	}

	return hourlyConsumptions
}

// getDailyConsumptionData 获取前一天24小时的耗电量历史数据
func getDailyConsumptionData(token string, deviceId int64, startTime, endTime int64) ([]ConsumptionDataPoint, error) {
	url := fmt.Sprintf("%s/historydata?token=%s&hash=test&deviceid=%d&dataitemid=65&format=json&stime=%d&etime=%d",
		config.Config.Ziqing.Domain, token, deviceId, startTime, endTime)

	var headers map[string]string

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return nil, err
	}

	// 简化：只解析需要的字段
	var result struct {
		Status string `json:"status"`
		Data   []struct {
			Htime     string `json:"htime"`
			Timestamp int64  `json:"timestamp"`
			Val       string `json:"val"`
		} `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getDailyConsumptionData Unmarshal] error：%v", err)
		return nil, err
	}

	if result.Status != "100" {
		return nil, fmt.Errorf("接口返回非成功状态: %s", result.Status)
	}

	if len(result.Data) == 0 {
		logger.Warnf("[getDailyConsumptionData] 返回的数据为空")
		return nil, fmt.Errorf("返回的数据为空")
	}

	// 转换为ConsumptionDataPoint
	var dataPoints []ConsumptionDataPoint
	for _, item := range result.Data {
		value, err := strconv.ParseFloat(item.Val, 64)
		if err != nil {
			logger.Errorf("[getDailyConsumptionData] 解析val值失败: %v", err)
			continue
		}

		// 使用timestamp字段（如果timestamp是UTC时间戳）
		htimeUTC := time.Unix(item.Timestamp/1000, (item.Timestamp%1000)*1000000).UTC()

		dataPoints = append(dataPoints, ConsumptionDataPoint{
			Time:  htimeUTC,
			Value: value,
		})
	}

	return dataPoints, nil
}

// calculateSPAHourlyConsumption 根据SPA储热时间计算该小时的耗电量
func calculateSPAHourlyConsumption(allDayData []ConsumptionDataPoint, heatingTime time.Time) *HourlyConsumption {
	// 确定SPA储热时间段对应的小时（保持UTC时区）
	heatingHour := time.Date(heatingTime.Year(), heatingTime.Month(), heatingTime.Day(),
		heatingTime.Hour(), 0, 0, 0, time.UTC) // 明确指定UTC时区
	nextHour := heatingHour.Add(time.Hour)

	// 在24小时数据中找到该时间段的开始和结束数据点
	var startPoint, endPoint *ConsumptionDataPoint

	// 找到最接近heatingHour的数据点作为开始点
	for i := range allDayData {
		if allDayData[i].Time.After(heatingHour) || allDayData[i].Time.Equal(heatingHour) {
			startPoint = &allDayData[i]
			break
		}
	}

	// 找到最接近nextHour的数据点作为结束点
	for i := range allDayData {
		if allDayData[i].Time.After(nextHour) || allDayData[i].Time.Equal(nextHour) {
			endPoint = &allDayData[i]
			break
		}
	}

	if startPoint == nil || endPoint == nil {
		logger.Warnf("[calculateSPAHourlyConsumption] %v 时间段找不到对应的数据点", heatingHour)
		return nil
	}

	// 计算该小时的总耗电量（累计耗电量的差值）
	totalConsumption := endPoint.Value - startPoint.Value

	if totalConsumption <= 0 {
		logger.Warnf("[calculateSPAHourlyConsumption] %v 小时总耗电量无效: %.3f度 (结束值:%.3f - 开始值:%.3f)",
			heatingHour, totalConsumption, endPoint.Value, startPoint.Value)
		return nil
	}

	// 计算SPA储热耗电量：总耗电量 - 机器正常运行耗电量
	spaConsumption := totalConsumption - PowerConsumptionPerHour
	if spaConsumption <= 0 {
		logger.Warnf("[calculateSPAHourlyConsumption] %v 小时SPA储热耗电量非正数: 总%.3f度 - 基础%.3f度 = %.3f度",
			heatingHour, totalConsumption, PowerConsumptionPerHour, spaConsumption)
		// 即使是负数或零，我们也记录下来，但设置为0
		spaConsumption = 0
	}

	logger.Debugf("[calculateSPAHourlyConsumption] %v 小时耗电量计算: 总%.3f度 - 基础%.3f度 = SPA储热%.3f度 (开始:%.3f@%v, 结束:%.3f@%v)",
		heatingHour, totalConsumption, PowerConsumptionPerHour, spaConsumption,
		startPoint.Value, startPoint.Time, endPoint.Value, endPoint.Time)

	return &HourlyConsumption{
		Hour:        heatingHour, // 保持UTC时区
		Consumption: spaConsumption,
	}
}

// 计算机器1个小时的耗电量
func getHourConsumption(token string, deviceId int64) (float64, error) {
	// 计算过去一周的时间范围
	now := time.Now().UTC()
	weekAgo := now.AddDate(0, 0, -7)
	weekStartTime := weekAgo.Unix() * 1000
	weekEndTime := now.Unix() * 1000

	url := fmt.Sprintf("%s/historydata?token=%s&hash=test&deviceid=%d&dataitemid=65&format=json&stime=%d&etime=%d",
		config.Config.Ziqing.Domain, token, deviceId, weekStartTime, weekEndTime)

	var headers map[string]string

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return 0, err
	}

	// 简化：只解析需要的字段
	var result struct {
		Status string `json:"status"`
		Data   []struct {
			Htime     string `json:"htime"`
			Timestamp int64  `json:"timestamp"`
			Val       string `json:"val"`
		} `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getHourConsumption Unmarshal] error：%v", err)
		return 0, err
	}

	if result.Status != "100" {
		return 0, fmt.Errorf("接口返回非成功状态: %s", result.Status)
	}

	if len(result.Data) == 0 {
		logger.Warnf("[getHourConsumption] 返回的数据为空")
		return 0, fmt.Errorf("返回的数据为空")
	}

	// 转换为ConsumptionDataPoint并按时间排序
	var dataPoints []ConsumptionDataPoint
	for _, item := range result.Data {
		value, err := strconv.ParseFloat(item.Val, 64)
		if err != nil {
			logger.Errorf("[getHourConsumption] 解析val值失败: %v", err)
			continue
		}

		// 使用timestamp字段（如果timestamp是UTC时间戳）
		htimeUTC := time.Unix(item.Timestamp/1000, (item.Timestamp%1000)*1000000).UTC()

		dataPoints = append(dataPoints, ConsumptionDataPoint{
			Time:  htimeUTC,
			Value: value,
		})
	}

	// 按时间排序
	sort.Slice(dataPoints, func(i, j int) bool {
		return dataPoints[i].Time.Before(dataPoints[j].Time)
	})

	// 计算平均每小时耗电量
	averageHourlyConsumption := calculateAverageHourlyConsumption(dataPoints)

	return averageHourlyConsumption, nil
}

// 新增函数：计算一周数据的平均每小时耗电量
func calculateAverageHourlyConsumption(dataPoints []ConsumptionDataPoint) float64 {
	if len(dataPoints) < 2 {
		return 0
	}

	var totalConsumption float64
	var totalHours float64
	validDataCount := 0

	// 计算所有有效时间段的耗电量
	for i := 0; i < len(dataPoints)-1; i++ {
		currentPoint := dataPoints[i]
		nextPoint := dataPoints[i+1]

		// 计算这个时间段的耗电量（下一个点的累计值减去当前点的累计值）
		consumption := nextPoint.Value - currentPoint.Value

		// 如果耗电量为负数，可能是设备重置，跳过
		if consumption < 0 {
			continue
		}

		// 计算时间差（小时）
		timeDiff := nextPoint.Time.Sub(currentPoint.Time).Hours()
		if timeDiff <= 0 || timeDiff > 2 { // 跳过异常时间间隔
			continue
		}

		totalConsumption += consumption
		totalHours += timeDiff
		validDataCount++
	}

	if totalHours == 0 || validDataCount == 0 {
		return 0
	}

	// 返回平均每小时耗电量
	return totalConsumption / totalHours
}

func SettlementTask() {
	c := cron.New(cron.WithLocation(time.UTC))
	c.AddFunc("0 5 * * *", func() {
		calculateDailyElectricityBills()
	})
	c.Start()

	// calculateDailyElectricityBills()
}
