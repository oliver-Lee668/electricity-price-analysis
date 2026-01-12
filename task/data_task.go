package task

import (
	"electricity-price-analysis/config"
	"electricity-price-analysis/dao"
	"electricity-price-analysis/entity/do"
	"electricity-price-analysis/logger"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/robfig/cron/v3"
)

func fetch(startTime, endTime string) {
	// 设置请求参数
	params := url.Values{}
	params.Add("securityToken", config.Config.Transparency.Token)
	params.Add("documentType", "A44")
	params.Add("periodStart", startTime)
	params.Add("periodEnd", endTime)
	params.Add("out_Domain", "10YLT-1001A0008Q")
	params.Add("in_Domain", "10YLT-1001A0008Q")

	uslStr := fmt.Sprintf("%s?%s", config.Config.Transparency.Domain, params.Encode())

	// 创建带超时的HTTP客户端
	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	// 创建请求对象
	req, err := http.NewRequest("GET", uslStr, nil)
	if err != nil {
		logger.Errorf("[fetch NewRequest] error: %v", err)
	}
	// 设置请求头
	req.Header.Set("Accept", "application/xml")
	// 发送请求，若 resp 为 nil，则重试
	var resp *http.Response
	for {
		resp, err = client.Do(req)
		if err != nil {
			logger.Errorf("[fetch Do] error: %v", err)
		}
		if resp != nil {
			break
		}
		logger.Warnf("resp is nil，10分钟后重试...")
		time.Sleep(10 * time.Minute)
	}
	defer func() {
		if resp != nil {
			resp.Body.Close()
		}
	}()

	// 检查响应状态
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		logger.Infof("请求失败[%d]: %s\n响应内容: %s",
			resp.StatusCode, resp.Status, body)
	}

	xmlData, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Errorf("[fetch ReadAll] error: %v", err)
	}

	// 解析数据并存入数据库
	startStr, endStr := parseXMLToDB(xmlData)

	// 将其转换为 time.Time
	startT, _ := time.Parse("2006-01-02T15:04Z", startStr)
	endT, _ := time.Parse("2006-01-02T15:04Z", endStr)
	// 查找数据并分析数据
	var priceDao = dao.NewPriceDao()
	priceList, err := priceDao.GetAllPrices(startT, endT)
	if err != nil {
		logger.Errorf("[fetch GetAllPrices] error: %v", err)
	}

	if len(priceList) == 0 {
		logger.Warnf("priceList 为空")
		return
	}

	// 数据分析处理
	dataProcess(priceList)

}

func dataProcess(priceList []do.PriceDo) {
	// 提取所有 ElectricityPrice 到一个 slice
	var prices []float64
	for _, priceDo := range priceList {
		prices = append(prices, priceDo.ElectricityPrice)
	}

	// 按照从小到大排序
	sort.Float64s(prices)

	// 查找第七个及以上 >=0 的值
	var selectedPrice float64

	// 确保至少有 7 个元素
	if len(prices) < 7 {
		logger.Warnf("价格数据不足7条")
		return
	}

	// 从索引 6 开始遍历（即第7个元素）
	for i := 6; i < len(prices); i++ {
		if prices[i] >= 0 {
			selectedPrice = prices[i]
			break
		}
	}

	logger.Infof("阈值: %.2f", selectedPrice)

	var markedTimes []time.Time
	// 找到所有 ElectricityPrice < selectedPrice 的索引
	var belowIndices []int
	for i, price := range priceList {
		if price.ElectricityPrice < selectedPrice {
			belowIndices = append(belowIndices, i)
		}
	}

	if len(belowIndices) > 0 {
		// === 逻辑1：分段处理所有连续 < selectedPrice 的片段，每段中找最小值并尽量标记3个时间 ===
		var currentSegment []int // 当前连续段

		for i, price := range priceList {
			if price.ElectricityPrice < selectedPrice {
				currentSegment = append(currentSegment, i)
			} else {
				if len(currentSegment) > 0 {
					// 处理当前段
					markFromSegment(priceList, currentSegment, selectedPrice, &markedTimes)
					currentSegment = nil // 清空段
				}
			}
		}

		// 处理最后一个可能未结束的段
		if len(currentSegment) > 0 {
			markFromSegment(priceList, currentSegment, selectedPrice, &markedTimes)
		}

		// === 逻辑2：分段处理连续 < selectedPrice 的片段，并在每段中检测交替波动模式中的谷底 ===
		var currentSegment2 []int // 当前连续段的索引集合

		for i, price := range priceList {
			if price.ElectricityPrice < selectedPrice {
				currentSegment2 = append(currentSegment2, i)
			} else {
				if len(currentSegment2) > 0 {
					// 处理当前段
					markValleysFromSegment(priceList, currentSegment2, &markedTimes)
					currentSegment2 = nil
				}
			}
		}

		// 处理最后一个可能未结束的段
		if len(currentSegment2) > 0 {
			markValleysFromSegment(priceList, currentSegment2, &markedTimes)
		}
	}

	// === 逻辑3：标记大于 selectedPrice 的谷底元素，且其下一个元素增长 >=20 的情况 ===
	for i := 1; i < len(priceList)-1; i++ {
		curr := priceList[i].ElectricityPrice
		prev := priceList[i-1].ElectricityPrice
		next := priceList[i+1].ElectricityPrice

		// 判断是否是谷底，并且当前价格 >= selectedPrice
		if curr < prev && curr < next && curr >= selectedPrice {
			if next-curr >= 20 {
				markedTimes = append(markedTimes, priceList[i].Time)
				logger.Infof("标记时间 (逻辑3): %v", priceList[i].Time)
			}
		}
	}

	// === 逻辑4：相邻元素都 > selectedPrice 且增长 >=50，则标记前一个元素的 Time ===
	for i := 1; i < len(priceList); i++ {
		prevPrice := priceList[i-1].ElectricityPrice
		currPrice := priceList[i].ElectricityPrice

		if prevPrice >= selectedPrice && currPrice >= selectedPrice && (currPrice-prevPrice >= 50) {
			markedTimes = append(markedTimes, priceList[i-1].Time)
			logger.Infof("标记时间 (逻辑4): %v", priceList[i-1].Time)
		}
	}

	// 去重 markedTimes
	timeMap := make(map[time.Time]bool)
	var uniqueMarkedTimes []time.Time
	for _, t := range markedTimes {
		if _, exists := timeMap[t]; !exists {
			timeMap[t] = true
			uniqueMarkedTimes = append(uniqueMarkedTimes, t)
		}
	}
	logger.Infof("加热开启的时间列表: %v", uniqueMarkedTimes)

	openTimeDao := dao.NewOpenTimeDao()
	openTimeDolist := []do.OpenTimeDo{}
	for _, markedTime := range uniqueMarkedTimes {
		openTimeDo := do.OpenTimeDo{
			Time:       markedTime.UTC(),
			CreateTime: time.Now().UTC().Round(time.Millisecond),
			UpdateTime: time.Now().UTC().Round(time.Millisecond),
		}
		openTimeDolist = append(openTimeDolist, openTimeDo)
	}
	if err := openTimeDao.InsertBatch(openTimeDolist); err != nil {
		logger.Errorf("[dataProcess InsertBatch] error: %v", err)
	}

}

func markFromSegment(priceList []do.PriceDo, segment []int, selectedPrice float64, markedTimes *[]time.Time) {
	// 找出段内最小值的位置
	minIdx := segment[0]
	minValue := priceList[minIdx].ElectricityPrice

	for _, idx := range segment {
		if priceList[idx].ElectricityPrice < minValue {
			minIdx = idx
			minValue = priceList[idx].ElectricityPrice
		}
	}

	var candidates []int
	candidates = append(candidates, minIdx)

	// 向后查找最多两个元素
	for i := 1; i <= 2 && minIdx+i < len(priceList); i++ {
		if priceList[minIdx+i].ElectricityPrice < selectedPrice {
			candidates = append(candidates, minIdx+i)
			if len(candidates) == 3 {
				break
			}
		}
	}

	// 如果还不够，向前查找
	if len(candidates) < 3 {
		for i := 1; i <= 2 && minIdx-i >= 0; i++ {
			if priceList[minIdx-i].ElectricityPrice < selectedPrice {
				candidates = append([]int{minIdx - i}, candidates...)
				if len(candidates) == 3 {
					break
				}
			}
		}
	}

	// 去重 + 添加到 markedTimes
	seen := make(map[int]bool)
	var uniqueCandidates []int
	for _, idx := range candidates {
		if !seen[idx] {
			seen[idx] = true
			uniqueCandidates = append(uniqueCandidates, idx)
		}
	}

	// 只保留 segment 内部的 index
	var finalCandidates []int
	for _, idx := range uniqueCandidates {
		for _, segIdx := range segment {
			if segIdx == idx {
				finalCandidates = append(finalCandidates, idx)
				break
			}
		}
	}

	// 标记最终选中的时间
	for _, idx := range finalCandidates {
		*markedTimes = append(*markedTimes, priceList[idx].Time)
		logger.Infof("标记时间 (逻辑1): %v", priceList[idx].Time)
	}
}

func markValleysFromSegment(priceList []do.PriceDo, segment []int, markedTimes *[]time.Time) {
	for i := segment[0]; i <= segment[len(segment)-1]; i++ {
		// 确保不越界
		if i+1 >= len(priceList) || i-1 < 0 {
			break
		}

		curr := priceList[i].ElectricityPrice
		prev := priceList[i-1].ElectricityPrice
		next := priceList[i+1].ElectricityPrice

		// 判断是否是谷底：前一个 > 当前 < 后一个
		if curr < prev && curr < next {
			*markedTimes = append(*markedTimes, priceList[i].Time)
			logger.Infof("标记时间 (逻辑2): %v", priceList[i].Time)
		}
	}
}

// median4 计算4个值的中位数
func median4(p0, p1, p2, p3 float64) float64 {
	values := []float64{p0, p1, p2, p3}
	sort.Float64s(values)
	// 返回中间两个值的平均
	return (values[1] + values[2]) / 2.0
}

// clamp 将值限制在[lo, hi]范围内
func clamp(value, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, value))
}

// mergeHourPrice 合并一个小时内4个15分钟的电价数据
func mergeHourPrice(p0, p1, p2, p3 float64) float64 {
	med := median4(p0, p1, p2, p3)

	lo := math.Min(med*0.7, med*1.3)
	hi := math.Max(med*0.7, med*1.3)

	p0 = clamp(p0, lo, hi)
	p1 = clamp(p1, lo, hi)
	p2 = clamp(p2, lo, hi)
	p3 = clamp(p3, lo, hi)

	result := p0*0.15 + p1*0.35 + p2*0.35 + p3*0.15
	// 保留小数点后2位
	return math.Round(result*100) / 100
}

// fillMissingPositions 填补缺失的position数据点
// 当position不连续时(如14->17),用前一个position的价格填补缺失的position(15,16)
func fillMissingPositions(points []do.Point) []do.Point {
	if len(points) == 0 {
		return points
	}

	// 找到最大的position值
	maxPosition := points[0].Position
	for _, point := range points {
		if point.Position > maxPosition {
			maxPosition = point.Position
		}
	}

	// 创建一个map存储现有的position和对应的价格
	positionMap := make(map[int]float64)
	for _, point := range points {
		positionMap[point.Position] = point.Price
	}

	// 填补缺失的position
	filledPoints := []do.Point{}
	lastPrice := points[0].Price // 用于填补的价格

	for pos := 1; pos <= maxPosition; pos++ {
		if price, exists := positionMap[pos]; exists {
			// position存在,使用原始价格
			filledPoints = append(filledPoints, do.Point{
				Position: pos,
				Price:    price,
			})
			lastPrice = price // 更新最后的价格
		} else {
			// position缺失,使用前一个position的价格填补
			logger.Infof("填补缺失的position %d,使用价格: %.2f", pos, lastPrice)
			filledPoints = append(filledPoints, do.Point{
				Position: pos,
				Price:    lastPrice,
			})
		}
	}

	return filledPoints
}

func parseXMLToDB(xmlData []byte) (startStr, endStr string) {
	var doc do.PublicationMarketDocument
	if err := xml.Unmarshal(xmlData, &doc); err != nil {
		return "", ""
	}

	// Define the correct layout for parsing
	const layout = "2006-01-02T15:04Z"

	// Parse start time with the correct layout
	startTime, err := time.Parse(layout, doc.TimeSeries.Period.TimeInterval.Start)
	if err != nil {
		logger.Errorf("[parseXMLToDB Parse] error: %v", err)
		return "", ""
	}

	// 判断是否为夏令时(根据当前时间判断)
	isDSTTime := isDST(time.Now().UTC())

	// 填补缺失的position数据点
	filledPoints := fillMissingPositions(doc.TimeSeries.Period.Points)

	logger.Infof("电价数据：")
	prices := []do.PriceDo{}

	if isDSTTime {
		// 夏令时：每小时一条数据，按现有逻辑处理
		for _, point := range filledPoints {
			pointTime := startTime.Add(time.Duration(point.Position-1) * time.Hour)
			logger.Infof("%s: %.2f \n", pointTime.Format("2006-01-02 15:04"), point.Price)

			priceDo := do.PriceDo{
				Time:             pointTime,
				ElectricityPrice: point.Price,
				CreateTime:       time.Now().UTC().Round(time.Millisecond),
				UpdateTime:       time.Now().UTC().Round(time.Millisecond),
			}
			prices = append(prices, priceDo)
		}
	} else {
		// 冬令时：每15分钟一条数据，需要合并为每小时一条
		for i := 0; i < len(filledPoints); i += 4 {
			// 确保有足够的数据点进行合并
			if i+3 >= len(filledPoints) {
				break
			}

			// 获取4个15分钟的电价数据
			p0 := filledPoints[i].Price
			p1 := filledPoints[i+1].Price
			p2 := filledPoints[i+2].Price
			p3 := filledPoints[i+3].Price

			// 合并电价
			mergedPrice := mergeHourPrice(p0, p1, p2, p3)

			// 计算时间（使用第一个点的位置，但按小时计算）
			hourIndex := i / 4
			pointTime := startTime.Add(time.Duration(hourIndex) * time.Hour)
			logger.Infof("%s: %.2f (合并自: %.2f, %.2f, %.2f, %.2f)\n",
				pointTime.Format("2006-01-02 15:04"), mergedPrice, p0, p1, p2, p3)

			priceDo := do.PriceDo{
				Time:             pointTime,
				ElectricityPrice: mergedPrice,
				CreateTime:       time.Now().UTC().Round(time.Millisecond),
				UpdateTime:       time.Now().UTC().Round(time.Millisecond),
			}
			prices = append(prices, priceDo)
		}
	}

	var priceDao = dao.NewPriceDao()
	if err := priceDao.InsertBatch(prices); err != nil {
		logger.Errorf("[parseXMLToDB InsertBatch] error: %v", err)
		return "", ""
	}
	return doc.TimeSeries.Period.TimeInterval.Start, doc.TimeSeries.Period.TimeInterval.End
}

// isDST 判断给定时间是否处于欧洲夏令时
// 欧洲夏令时：从3月最后一个周日01:00开始，到10月最后一个周日01:00结束
func isDST(t time.Time) bool {
	year := t.Year()

	// 计算3月最后一个周日
	marchLastDay := time.Date(year, time.April, 1, 1, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	marchLastSunday := marchLastDay
	for marchLastSunday.Weekday() != time.Sunday {
		marchLastSunday = marchLastSunday.AddDate(0, 0, -1)
	}
	dstStart := marchLastSunday

	// 计算10月最后一个周日
	octoberLastDay := time.Date(year, time.November, 1, 1, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	octoberLastSunday := octoberLastDay
	for octoberLastSunday.Weekday() != time.Sunday {
		octoberLastSunday = octoberLastSunday.AddDate(0, 0, -1)
	}
	dstEnd := octoberLastSunday

	// 判断当前时间是否在夏令时范围内
	return t.After(dstStart) && t.Before(dstEnd)
}

// StartDailyTask 启动每天21:30点执行的定时任务
func StartDailyTask() {
	c := cron.New(cron.WithLocation(time.UTC)) // cron.WithSeconds()
	c.AddFunc("30 21 * * *", func() {
		now := time.Now().UTC()

		// 判断是否为夏令时（夏令时使用22:00，冬令时使用23:00）
		hour := 23 // 默认冬令时使用23:00
		if isDST(now) {
			hour = 22 // 夏令时使用22:00
		}

		// 构造当天的指定时间
		currentDay := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC)
		// 构造次日的指定时间
		nextDay := currentDay.AddDate(0, 0, 1)
		// 格式化为 YYYYMMDDHHMM
		startTime := currentDay.Format("200601021504")
		endTime := nextDay.Format("200601021504")
		fetch(startTime, endTime)
	})
	c.Start()

	// fetch("202601072300", "202601082300")
}
