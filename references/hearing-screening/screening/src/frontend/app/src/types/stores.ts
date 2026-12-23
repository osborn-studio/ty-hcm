// src/frontend/app/src/types/stores.ts
// MINI-HOME 模块：门店契约 TS 类型
// 对齐 docs/modules/mini-home-api-and-sequence.md §3
// 字段一律 camelCase，与后端 proto json_name 对齐

// 门店信息（GET /stores 响应元素，契约 §3.3）
export interface StoreInfo {
  storeId: number
  name: string
  address: string
  phone: string // 无电话时为空串
  latitude: number // 无坐标时为 0
  longitude: number // 无坐标时为 0
  customerServiceQrUrl: string // 无二维码时为空串
  distance: number // 米；未传入坐标时为 0
}

// 门店列表响应（契约 §3.3）
export interface ListStoresResponse {
  stores: StoreInfo[]
}

// 门店详情响应（GET /stores/{storeId}，契约 §3.4）
export interface GetStoreResponse {
  store: StoreInfo
}
