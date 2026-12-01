package monitoring

import "time"

const (
	// RetainDays 是历史文件保留的自然日数量。
	RetainDays = 3
	// SamplePoints 是历史查询的目标返回点数。
	SamplePoints = 300
)

// WindowStart 按保留规则限制查询窗口起点。
func WindowStart(now time.Time, since int64) int64 {
	return max(now.Unix()-max(since, 1), RetentionCutoff(now))
}

// BucketWidth 根据目标点数计算时间桶宽度，最少 1 秒。
func BucketWidth(from, to int64) int64 {
	return max((to-from+SamplePoints-1)/SamplePoints, 1)
}

// RetentionCutoff 和文件保留规则一致，以本地日期为边界。
func RetentionCutoff(now time.Time) int64 {
	year, month, day := now.Date()
	return time.Date(year, month, day-RetainDays+1, 0, 0, 0, 0, now.Location()).Unix()
}

// minStaleAfter 为超过采集间隔的采样轮次保留最短有效期（秒）。
const minStaleAfter = 60

// SampleMaxAge 返回采集记录判定为过期的秒数（3 倍采集间隔，不低于下限）；
// 采集间隔不合法（采集未启动）时返回 0，表示不过滤。
func SampleMaxAge(interval int) int64 {
	if interval <= 0 {
		return 0
	}
	return max(3*int64(interval), minStaleAfter)
}
