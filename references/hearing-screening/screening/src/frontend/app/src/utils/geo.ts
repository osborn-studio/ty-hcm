// src/frontend/app/src/utils/geo.ts
// MINI-HOME 模块：地理距离计算工具
// Haversine 公式（前端用，数值稳定性优于球面余弦定律，短距离误差 <0.1%）
// 坐标系统：GCJ-02（中国国家标准）

const EARTH_RADIUS_METERS = 6371000 // 地球平均半径（米）

/**
 * 角度转弧度
 */
function toRadians(degrees: number): number {
  return (degrees * Math.PI) / 180
}

/**
 * Haversine 公式计算两点间球面距离（米）
 * @param lat1 纬度 1（度）
 * @param lng1 经度 1（度）
 * @param lat2 纬度 2（度）
 * @param lng2 经度 2（度）
 * @returns 距离（米），保留整数
 */
export function haversineDistance(
  lat1: number,
  lng1: number,
  lat2: number,
  lng2: number,
): number {
  const dLat = toRadians(lat2 - lat1)
  const dLng = toRadians(lng2 - lng1)
  const a =
    Math.sin(dLat / 2) * Math.sin(dLat / 2) +
    Math.cos(toRadians(lat1)) *
      Math.cos(toRadians(lat2)) *
      Math.sin(dLng / 2) *
      Math.sin(dLng / 2)
  const c = 2 * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a))
  return Math.round(EARTH_RADIUS_METERS * c)
}

/**
 * 格式化距离文案
 * @param meters 距离（米）
 * @returns 格式化字符串：<1000m 显示"Xm"，≥1000m 显示"X.Xkm"（保留 1 位小数）
 */
export function formatDistance(meters: number): string {
  if (meters < 1000) {
    return `${meters}m`
  }
  const km = meters / 1000
  return `${km.toFixed(1)}km`
}
