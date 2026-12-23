// Package geo 提供地理距离计算工具函数。
// 用于 mobile-server 门店距离排序等场景。
package geo

import "math"

// Distance 计算两点间的地表距离（米），使用球面余弦定理。
// lng1/lat1 = 点 A 经度/纬度（度），lng2/lat2 = 点 B 经度/纬度（度）。
// 坐标系须一致（均为 gcj02 或均为 wgs84），不支持混合坐标系。
// 返回值单位为米。
// 参考旧系统 gateway/internal/biz/center.go:770-780。
func Distance(lng1, lat1, lng2, lat2 float64) float64 {
	// 地球平均半径（米）
	const radius = 6371000.0
	// 度→弧度转换系数
	rad := math.Pi / 180.0

	// 将经纬度从度转为弧度
	lat1Rad := lat1 * rad
	lng1Rad := lng1 * rad
	lat2Rad := lat2 * rad
	lng2Rad := lng2 * rad

	// 经度差
	theta := lng2Rad - lng1Rad

	// 球面余弦定理：cos(d) = sin(φ1)·sin(φ2) + cos(φ1)·cos(φ2)·cos(Δλ)
	cosDist := math.Sin(lat1Rad)*math.Sin(lat2Rad) +
		math.Cos(lat1Rad)*math.Cos(lat2Rad)*math.Cos(theta)

	// 浮点精度 clamp，防止 math.Acos 因 |x| > 1 返回 NaN
	if cosDist > 1.0 {
		cosDist = 1.0
	}
	if cosDist < -1.0 {
		cosDist = -1.0
	}

	// 反余弦得到弧度距离，乘以地球半径得到米
	return math.Acos(cosDist) * radius
}
