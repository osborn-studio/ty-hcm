/**
 * 高德地图 JS API 加载器（单例）
 * Key 与安全密钥经 Vite 环境变量注入（VITE_GLOB_AMAP_KEY / VITE_GLOB_AMAP_SECURITY_JS_CODE），
 * 禁止硬编码（GLOBAL.md 红线）；未配置 Key 时由调用方走降级路径（表单手填仍可用）。
 * SDK 边界对象（AMap 命名空间/实例/回调载荷）统一显式 any，业务侧不依赖其类型。
 */
import AMapLoader from '@amap/amap-jsapi-loader';

// JS API 2.0 要求在加载前经 window 注入安全密钥
declare global {
  interface Window {
    _AMapSecurityConfig?: { securityJsCode: string };
  }
}

// 本模块统一加载的插件清单（联想 / POI 检索 / 逆地理编码 / 行政区划查询）
const AMAP_PLUGINS = [
  'AMap.AutoComplete',
  'AMap.PlaceSearch',
  'AMap.Geocoder',
  'AMap.DistrictSearch',
];

// 加载单例缓存：多处调用共享同一次 SDK 加载
let amapPromise: null | Promise<any> = null;

// 判断地图 Key 是否已配置（未配置时调用方降级为手填模式）
export function isAmapConfigured(): boolean {
  return Boolean(import.meta.env.VITE_GLOB_AMAP_KEY);
}

// 加载高德 JS API（幂等）：resolve 为 AMap 命名空间对象
export function loadAmap(): Promise<any> {
  // 未配置 Key 直接拒绝，由调用方捕获并降级
  if (!isAmapConfigured()) {
    return Promise.reject(new Error('未配置高德地图Key'));
  }
  // 已有加载中/加载完成的单例则直接复用
  if (!amapPromise) {
    // 安全密钥必须先于 load 注入（高德 2.0 约定）
    window._AMapSecurityConfig = {
      securityJsCode: import.meta.env.VITE_GLOB_AMAP_SECURITY_JS_CODE ?? '',
    };
    amapPromise = AMapLoader.load({
      key: import.meta.env.VITE_GLOB_AMAP_KEY,
      plugins: AMAP_PLUGINS,
      version: '2.0',
    }).catch((error) => {
      // 加载失败重置单例允许下次重试，错误上抛由调用方提示
      amapPromise = null;
      throw error;
    });
  }
  return amapPromise;
}
