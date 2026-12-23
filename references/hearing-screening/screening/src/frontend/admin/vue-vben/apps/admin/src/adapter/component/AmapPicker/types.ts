/**
 * 高德地图选点组件类型定义
 */

// 选点回抛载荷：省市区名称 + 经纬度（6 位小数）+ 建议详细地址
export interface AmapPickResult {
  address: string;
  city: string;
  district: string;
  latitude: number;
  longitude: number;
  province: string;
}
