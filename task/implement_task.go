package task

import (
	"bytes"
	"context"
	"electricity-price-analysis/config"
	"electricity-price-analysis/dao"
	"electricity-price-analysis/logger"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/robfig/cron/v3"
)

// 全局变量存储SPA储热相关信息
var (
	spaHeatingStartTime time.Time
	totalSPAMinutes     int
	spaUpdateTicker     *time.Ticker
	currentToken        string
	currentDeviceId     int64
	cronScheduler       *cron.Cron
)

// 设备参数常量
const (
	// SPAHeatingEnableFlag SPA功能启用标志参数名
	SPAHeatingEnableFlag = "SPA功能启用标志"
	// HeatingTemperature 制热/冷温度参数名
	HeatingTemperature = "制热/冷温度"
	// LowPriceStartCommand 低电价开机指令参数名
	LowPriceStartCommand = "低电价开机指令"
)

func turnOnHeating() {
	openTimeDao := dao.NewOpenTimeDao()
	openTimeDo, err := openTimeDao.GetTime()
	logger.Infof("[turnOnHeating] 开始执行")
	if err != nil {
		logger.Errorf("[turnOnHeating GetAllTime] error：%v", err)
		return
	}

	// 查到这个时间点满足开启储热的功能
	if openTimeDo.ID > 0 {
		token, err := getAuthToken()
		if err != nil {
			logger.Errorf("[turnOnHeating getAuthToken] error：%v", err)
			return
		}
		deviceId, err := getAgentList(token)
		if err != nil {
			logger.Errorf("[turnOnHeating getAgentList] error：%v", err)
			return
		}
		historyData, err := getPowerHistorydata(token, deviceId)
		if err != nil {
			logger.Errorf("[turnOnHeating getPowerHistorydata] error：%v", err)
			return
		}

		// historyData为true表示机器关机超过12个小时
		if historyData {
			logger.Warnf("[turnOnHeating getPowerHistorydata] 该机器关机超过12小时，无法开启储热功能")
			return
		}

		// 获取SPA储热状态
		spaHeatingStatus, err := getCurrentData(token, deviceId, SPAHeatingEnableFlag)
		if err != nil {
			logger.Errorf("[turnOnHeating getCurrentData1] error：%v", err)
			return
		}

		// 获取水箱当前温度
		currentTemp, err := getCurrentData(token, deviceId, HeatingTemperature)
		if err != nil {
			logger.Errorf("[turnOnHeating getCurrentData2] error：%v", err)
			return
		}

		// 转换为float64
		currentTempFloat, err := strconv.ParseFloat(currentTemp, 64)
		if err != nil {
			logger.Errorf("[turnOnHeating] 转换温度失败：%v", err)
		}

		// 判断是否满足开启SPA储热的条件
		if spaHeatingStatus == "0" && currentTempFloat < 30 { // 制冷 10   制热 48.75
			logger.Infof("[turnOnHeating] 满足SPA储热条件，停止cron定时器并开始处理")

			// 计算连续时间间隔的分钟数
			minutes, err := calculateContinuousMinutes()
			if err != nil {
				logger.Errorf("[turnOnHeating calculateContinuousMinutes] error：%v", err)
				return
			}

			// 保存全局变量并启动定时更新任务
			spaHeatingStartTime = time.Now().UTC()
			totalSPAMinutes = minutes
			currentToken = token
			currentDeviceId = deviceId

			// 停止每小时执行的cron定时器
			if cronScheduler != nil {
				cronScheduler.Stop()
			}
			// 停止之前的定时器（如果存在）
			stopSPAHeatingTimer()

			// 启动新的定时器，每20分钟执行一次
			spaUpdateTicker = time.NewTicker(20 * time.Minute)
			go func() {
				for range spaUpdateTicker.C {
					updateSPAHeatingPeriodically()
				}
			}()

			logger.Infof("[turnOnHeating] 已启动定时更新任务，总时间：%d分钟", totalSPAMinutes)

			// 首次尝试开启SPA储热
			sign, err := enableSPAHeating(token, deviceId, minutes)
			if err != nil {
				logger.Errorf("[turnOnHeating enableSPAHeating] error：%v", err)
				return
			}

			// 轮询获取SPA储热结果，超时时间30秒
			isSPA, err := pollSPAHeatingResult(token, sign, 30*time.Second)
			if err != nil {
				logger.Errorf("[turnOnHeating pollSPAHeatingResult] error：%v", err)
				// 即使轮询失败，定时任务也已启动，不返回错误
			}

			if isSPA {
				logger.Infof("[turnOnHeating] SPA储热首次开启成功")
			} else {
				logger.Warnf("[turnOnHeating] SPA储热首次开启失败，但定时任务已启动")
			}
		}
		logger.Warnf("[turnOnHeating] 无法满足开启SPA储热条件")
	}
}

func getAuthToken() (string, error) {
	url := fmt.Sprintf("%s/user/getToken", config.Config.Ziqing.Domain)

	headers := map[string]string{
		// 可以添加额外 header，也可以省略
	}

	requestBody := map[string]string{
		"tenantEname": "euheatpump",
		"name":        "admin",
		"password":    "euheatpump804154",
		"hash":        "test",
	}

	respBody, err := DoRequest("POST", url, headers, requestBody)
	if err != nil {
		return "", err
	}

	var result struct {
		Status string `json:"status"`
		Data   string `json:"data"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getAuthToken Unmarshal] error：%v", err)
		return "", err
	}

	if result.Status != "100" {
		return "", fmt.Errorf("获取 token 失败，状态码: %s", result.Status)
	}

	return result.Data, nil
}

func getPowerHistorydata(token string, deviceId int64) (bool, error) {
	// 获取当前时间戳
	now := time.Now().UTC().UnixMilli() // 修改为UTC时间
	// 获取12小时前的时间戳
	twelveHoursAgo := time.Now().UTC().Add(-12 * time.Hour).UnixMilli() // 修改为UTC时间
	url := fmt.Sprintf("%s/historydata?token=%s&hash=test&deviceid=%d&dataitemid=31&format=json&stime=%d&etime=%d",
		config.Config.Ziqing.Domain, token, deviceId, twelveHoursAgo, now)

	var headers map[string]string // GET 不需要 body，headers 也可为 nil

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return false, err
	}

	// 定义响应结构体
	var result struct {
		Status string `json:"status"`
		Data   []struct {
			Val string `json:"val"` // val 是字符串类型
		} `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getPowerHistorydata Unmarshal] error：%v", err)
		return false, err
	}

	if result.Status != "100" {
		return false, fmt.Errorf("接口返回非成功状态: %s", result.Status)
	}

	if len(result.Data) == 0 {
		logger.Warnf("[getPowerHistorydata] data 数组为空")
		return false, fmt.Errorf("data 数组为空")
	}

	// 检查所有val值是否都为"0"
	for _, item := range result.Data {
		if item.Val != "0" {
			return false, nil // 如果有任何一个val不为"0"，返回false
		}
	}

	return true, nil // 所有val都为"0"，返回true
}

func getAgentList(token string) (int64, error) {
	url := fmt.Sprintf("%s/agentList?token=%s", config.Config.Ziqing.Domain, token)

	var headers map[string]string // GET 不需要 body，headers 也可为 nil

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return 0, err
	}

	// 定义响应结构体
	var result struct {
		Status string `json:"status"`
		Data   []struct {
			SerialNumber int `json:"serialNumber"`
			DeviceList   []struct {
				DeviceId int64 `json:"deviceId"`
			} `json:"deviceList"`
		} `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getAgentList Unmarshal] error：%v", err)
		return 0, err
	}

	if result.Status != "100" {
		return 0, fmt.Errorf("接口返回非成功状态: %s", result.Status)
	}

	// 遍历 data 数组查找 serialNumber == 2461351 的项
	var deviceId int64
	for _, item := range result.Data {
		if item.SerialNumber == 2477094 {
			if len(item.DeviceList) > 0 {
				deviceId = item.DeviceList[0].DeviceId
				return deviceId, nil
			}
			break
		}
	}
	return deviceId, nil
}

func getCurrentData(token string, deviceId int64, itmeName string) (string, error) {
	// 对中文参数进行URL编码
	encodedItemName := url.QueryEscape(itmeName)
	url := fmt.Sprintf("%s/currentdata?token=%s&hash=test&deviceid=%d&itemnames=%s",
		config.Config.Ziqing.Domain, token, deviceId, encodedItemName)

	var headers map[string]string // GET 不需要 body，headers 也可为 nil

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return "", err
	}

	// 定义响应结构体
	var result struct {
		Status string `json:"status"`
		Data   []struct {
			Val string `json:"val"` // val 是字符串类型
		} `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getCurrentData Unmarshal] error：%v", err)
		return "", err
	}

	if result.Status != "100" {
		return "", fmt.Errorf("接口返回非成功状态: %s", result.Status)
	}

	if len(result.Data) == 0 {
		logger.Warnf("[getCurrentData] data 数组为空")
		return "", fmt.Errorf("data 数组为空")
	}

	return result.Data[0].Val, nil
}

// updateSPAHeatingPeriodically 定时更新SPA储热
func updateSPAHeatingPeriodically() {
	// 计算剩余时间：总时间分钟数 - (当前时间 - 开始时间)的分钟数
	elapsedMinutes := int(time.Since(spaHeatingStartTime).Minutes())
	remainingMinutes := totalSPAMinutes - elapsedMinutes

	// 如果剩余时间小于0，设置为0
	if remainingMinutes < 0 {
		remainingMinutes = 0
	}

	logger.Infof("[updateSPAHeatingPeriodically] 开始定时更新SPA储热，剩余时间：%d分钟", remainingMinutes)

	// 调用enableSPAHeating
	sign, err := enableSPAHeating(currentToken, currentDeviceId, remainingMinutes)
	if err != nil {
		logger.Errorf("[updateSPAHeatingPeriodically enableSPAHeating] error：%v", err)
		return
	}

	// 轮询获取SPA储热结果，超时时间10秒
	isSPA, err := pollSPAHeatingResult(currentToken, sign, 10*time.Second)
	if err != nil {
		logger.Errorf("[updateSPAHeatingPeriodically pollSPAHeatingResult] error：%v", err)
		// 继续执行，不返回错误
	}

	if isSPA {
		logger.Infof("[updateSPAHeatingPeriodically] SPA储热更新成功，剩余时间：%d分钟", remainingMinutes)
	} else {
		logger.Warnf("[updateSPAHeatingPeriodically] SPA储热更新失败，剩余时间：%d分钟", remainingMinutes)
	}

	// 如果剩余时间为0，停止定时更新并更新数据库状态
	if remainingMinutes == 0 {
		logger.Infof("[updateSPAHeatingPeriodically] SPA储热时间已结束，停止定时更新")

		// 更新open_time表中储热时间段内的记录状态为1
		startTime := time.Date(spaHeatingStartTime.Year(), spaHeatingStartTime.Month(), spaHeatingStartTime.Day(),
			spaHeatingStartTime.Hour(), spaHeatingStartTime.Minute(), 0, 0, time.UTC)
		endTime := spaHeatingStartTime.Add(time.Duration(totalSPAMinutes) * time.Minute)
		openTimeDao := dao.NewOpenTimeDao()
		if err := openTimeDao.UpdateStateByTimeRange(startTime, endTime, 1); err != nil {
			logger.Errorf("[updateSPAHeatingPeriodically] 更新open_time表状态失败: %v", err)
		} else {
			logger.Infof("[updateSPAHeatingPeriodically] 成功更新open_time表状态，时间范围: %v 到 %v", startTime, endTime)
		}

		stopSPAHeatingTimer()
		if cronScheduler != nil {
			cronScheduler.Start()
		}
	}
}

// pollSPAHeatingResult 轮询获取SPA储热结果，直到成功或超时
func pollSPAHeatingResult(token, sign string, timeout time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	// 立即尝试一次
	if isSPA, err := getSPAHeatingResult(token, sign); err == nil && isSPA {
		logger.Infof("[pollSPAHeatingResult] SPA储热结果获取成功")
		return true, nil
	}

	for {
		select {
		case <-ctx.Done():
			logger.Warnf("[pollSPAHeatingResult] 轮询SPA储热结果超时")
			return false, fmt.Errorf("轮询超时")
		case <-ticker.C:
			if isSPA, err := getSPAHeatingResult(token, sign); err == nil && isSPA {
				logger.Infof("[pollSPAHeatingResult] SPA储热结果获取成功")
				return true, nil
			}
			logger.Infof("[pollSPAHeatingResult] 继续轮询SPA储热结果...")
		}
	}
}

// stopSPAHeatingTimer 停止SPA储热定时器
func stopSPAHeatingTimer() {
	if spaUpdateTicker != nil {
		spaUpdateTicker.Stop()
		spaUpdateTicker = nil
		logger.Infof("[stopSPAHeatingTimer] SPA储热定时器已停止")
	}
}

// calculateContinuousMinutes 计算从当前时间开始的连续时间间隔总分钟数
// 注意：调用此函数前应确保当前时间已有匹配数据
func calculateContinuousMinutes() (int, error) {
	openTimeDao := dao.NewOpenTimeDao()

	// 获取当前时间，并重置秒和纳秒为 0
	now := time.Now().UTC()
	startOfMinute := time.Date(now.Year(), now.Month(), now.Day(),
		now.Hour(), now.Minute(), 0, 0, time.UTC)

	currentTime := startOfMinute
	lastContinuousTime := startOfMinute
	connectedHours := 1 // 当前小时算作1个小时

	for {
		// 检查下一个小时是否有数据
		nextHour := currentTime.Add(time.Hour)
		nextHourOpenTimes, err := openTimeDao.GetOpenTimesByHour(nextHour)
		if err != nil || len(nextHourOpenTimes) == 0 {
			break // 下一个小时没有数据，结束连续查询
		}

		// 找到下一个小时的最后一条记录
		if len(nextHourOpenTimes) > 0 {
			connectedHours++ // 增加连续小时数
			lastContinuousTime = nextHourOpenTimes[len(nextHourOpenTimes)-1].Time
		}

		currentTime = nextHour
	}

	// 计算总分钟数
	// 由于time字段表示小时的开始，需要加上一个小时来计算到小时结束的时间
	lastContinuousTimeEnd := lastContinuousTime.Add(time.Hour)
	totalMinutes := int(lastContinuousTimeEnd.Sub(startOfMinute).Minutes())

	return totalMinutes, nil
}

// 下发开启SPA储热
func enableSPAHeating(token string, deviceId int64, minute int) (string, error) {
	encodedItemName := url.QueryEscape(LowPriceStartCommand)
	url := fmt.Sprintf("%s/control/v2.1?token=%s&hash=test&devid=%d&itemname=%s&value=%s",
		config.Config.Ziqing.Domain, token, deviceId, encodedItemName, strconv.Itoa(minute))

	var headers map[string]string // GET 不需要 body，headers 也可为 nil

	respBody, err := DoRequest("PUT", url, headers, nil)
	if err != nil {
		return "", err
	}

	// 定义响应结构体
	var result struct {
		Status string `json:"status"`
		Data   string `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[enableSPAHeating Unmarshal] error：%v", err)
		return "", err
	}

	if result.Status != "100" {
		return "", fmt.Errorf("开启SPA储热功能失败，状态码: %s", result.Status)
	}

	return result.Data, nil
}

func getSPAHeatingResult(token string, sign string) (bool, error) {
	url := fmt.Sprintf("%s/control/result?token=%s&hash=test&sign=%s",
		config.Config.Ziqing.Domain, token, sign)

	var headers map[string]string // GET 不需要 body，headers 也可为 nil

	respBody, err := DoRequest("GET", url, headers, nil)
	if err != nil {
		return false, err
	}

	// 定义响应结构体
	var result struct {
		Status string `json:"status"`
		Data   string `json:"data"`
	}

	// 解析 JSON
	if err := json.Unmarshal(respBody, &result); err != nil {
		logger.Errorf("[getSPAHeatingResult Unmarshal] error：%v", err)
		return false, err
	}

	if result.Status != "100" {
		return false, fmt.Errorf("获取SPA储热结果失败，状态码: %s", result.Status)
	}

	switch result.Data {
	case "0":
		return true, nil
	case "3":
		return false, fmt.Errorf("向设备发送SPA储热请求超时")
	}
	return false, fmt.Errorf("向设备发送SPA储热请求失败")
}

// DoRequest 通用 HTTP 请求函数
func DoRequest(method, url string, headers map[string]string, body interface{}) ([]byte, error) {
	var reqBody io.Reader = nil

	// 如果有 body，则序列化为 JSON
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			logger.Errorf("[DoRequest] 序列化 body 失败：%v", err)
			return nil, err
		}
		reqBody = bytes.NewBuffer(jsonBody)
	}

	// 创建请求
	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		logger.Errorf("[DoRequest] 创建请求失败：%v", err)
		return nil, err
	}

	// 设置默认 Content-Type 和 Accept
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	// 设置自定义 Header（如果有的话）
	if headers != nil {
		for k, v := range headers {
			req.Header.Set(k, v)
		}
	}

	// 发送请求
	client := &http.Client{
		Timeout: 30 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		logger.Errorf("[DoRequest] 请求失败：%v", err)
		return nil, err
	}
	defer func() {
		if resp != nil {
			resp.Body.Close()
		}
	}()

	// 读取响应内容
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Errorf("[DoRequest] 读取响应失败：%v", err)
		return nil, err
	}

	// 判断状态码是否为成功
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logger.Warnf("请求返回非200状态码[%d]: %s", resp.StatusCode, respBody)
		return respBody, fmt.Errorf("bad status code: %d", resp.StatusCode)
	}

	return respBody, nil
}

func ImplementTask() {
	// 创建 cron 调度器
	cronScheduler = cron.New(cron.WithLocation(time.UTC))
	// 添加每小时执行的任务（UTC 时间）
	cronScheduler.AddFunc("0 * * * *", func() {
		// 在这里调用你需要每小时执行的业务逻辑函数
		turnOnHeating()
	})
	cronScheduler.Start()

	// turnOnHeating()
}
