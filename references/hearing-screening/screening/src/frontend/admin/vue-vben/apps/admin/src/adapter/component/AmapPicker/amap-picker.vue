<script lang="ts" setup>
/**
 * 高德地图选点组件（STO-R25）
 * 能力：关键字搜索定位（AutoComplete）、点击/拖拽标记微调、逆地理编码回填省市区+经纬度+建议地址。
 * 降级：Key 未配置或 SDK 加载失败时显示提示条，不阻断表单手填。
 * 作为 VbenForm 注册组件使用：modelValue 为 { latitude, longitude }（仅编辑态回显定位，不参与提交），
 * 选点结果经 select 事件回抛，由宿主表单负责写入各业务字段。
 * SDK 边界对象（地图实例/回调载荷）按仓库先例显式 any。
 */
import type { AmapPickResult } from './types';

import { onBeforeUnmount, onMounted, ref, watch } from 'vue';

import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { isAmapConfigured, loadAmap } from '#/utils/amap';

const props = defineProps<{
  // 编辑态回显坐标（表单伪字段 _map 的值，不进入提交载荷）
  modelValue?: { latitude?: number; longitude?: number };
}>();

const emit = defineEmits<{
  // 选点完成：宿主负责把载荷写入 region/address/longitude/latitude
  select: [result: AmapPickResult];
}>();

// 地图容器与搜索输入框引用（AutoComplete 需绑定原生 input 元素）
const mapContainer = ref<HTMLDivElement>();
const searchInputComp = ref<any>();
// 搜索关键字（回车直搜用）
const searchKeyword = ref('');
// 组件状态：loading（SDK 加载中）/ ready（可交互）/ degraded（降级提示）
const status = ref<'degraded' | 'loading' | 'ready'>('loading');

// 地图相关实例（组件内部持有，销毁时释放；SDK 边界对象用 any）
let amapNs: any = null;
let map: any = null;
let marker: any = null;
let geocoder: any = null;
let placeSearch: any = null;

// 默认初始视野中心（仅未回显坐标时使用，非业务数据）
const DEFAULT_CENTER: [number, number] = [116.397_428, 39.909_23];

onMounted(initMap);
onBeforeUnmount(destroyMap);

// 编辑态回显：外部坐标变化时同步标记与视野
watch(
  () => props.modelValue,
  (val) => {
    // 地图未就绪或坐标不完整时忽略（初始化时 initialCenter 已兜底）
    if (map && val?.longitude !== undefined && val?.latitude !== undefined) {
      moveTo([val.longitude, val.latitude], false);
    }
  },
);

// 初始化：Key 判定 → SDK 加载 → 地图装配（任一失败走降级）
async function initMap() {
  // Key 未配置直接降级（表单手填可用）
  if (!isAmapConfigured()) {
    status.value = 'degraded';
    return;
  }
  try {
    amapNs = await loadAmap();
    // 先切 ready 让容器渲染，再在下一帧装配地图
    status.value = 'ready';
    requestAnimationFrame(createMap);
  } catch (error) {
    // 加载失败：降级提示并记录原因
    console.error('高德地图加载失败', error);
    status.value = 'degraded';
  }
}

// 创建地图实例、可拖拽标记与逆地理编码器
function createMap() {
  const center = initialCenter();
  // 门店选点用街道级视野（15 级）
  map = new amapNs.Map(mapContainer.value, { center, zoom: 15 });
  // 可拖拽标记：拖拽结束触发逆地理回填
  marker = new amapNs.Marker({ draggable: true, position: center });
  map.add(marker);
  marker.on('dragend', () => pickAt(markerPosition()));
  // 点击地图任意位置选点
  map.on('click', (e: any) => {
    const lnglat: [number, number] = [e.lnglat.getLng(), e.lnglat.getLat()];
    moveTo(lnglat, false);
    pickAt(lnglat);
  });
  geocoder = new amapNs.Geocoder();
  // POI 检索：承接回车直搜与无坐标联想词的定位
  placeSearch = new amapNs.PlaceSearch({ pageIndex: 1, pageSize: 1 });
  bindSearch();
}

// 初始视野中心：编辑态优先用已有坐标
function initialCenter(): [number, number] {
  const { latitude, longitude } = props.modelValue ?? {};
  // 已有合法坐标（编辑态）直接定位
  if (longitude !== undefined && latitude !== undefined) {
    return [longitude, latitude];
  }
  return DEFAULT_CENTER;
}

// 绑定关键字搜索：AutoComplete 选中候选即定位并选点
function bindSearch() {
  // a-input 实例暴露原生 input 元素（ant-design-vue 约定）
  const inputEl = searchInputComp.value?.input as HTMLInputElement | undefined;
  if (!inputEl) return;
  const auto = new amapNs.AutoComplete({ input: inputEl });
  auto.on('select', (e: any) => {
    const poi = e?.poi;
    if (!poi) return;
    // 带坐标的候选直接定位选点
    if (poi.location) {
      locate([poi.location.getLng(), poi.location.getLat()]);
      return;
    }
    // 区域类候选无坐标：转 POI 检索按名称解析定位
    searchByKeyword(`${poi.district ?? ''}${poi.name ?? ''}`);
  });
}

// 定位选点：移动标记视野并触发逆地理回填
function locate(lnglat: [number, number]) {
  moveTo(lnglat, true);
  pickAt(lnglat);
}

// 关键字 POI 检索定位（回车直搜 / 无坐标联想词共用）
function searchByKeyword(keyword: string) {
  const kw = keyword.trim();
  // 空关键字或地图未就绪不处理
  if (!kw || !placeSearch) return;
  placeSearch.search(kw, (status: string, result: any) => {
    const loc = result?.poiList?.pois?.[0]?.location;
    // 检索到 POI 即定位，否则提示更换关键字
    if (status === 'complete' && loc) {
      locate([loc.getLng(), loc.getLat()]);
    } else {
      notification.warning({ message: $t('page.store.map.searchNoResult') });
    }
  });
}

// 回车直搜：不依赖联想下拉，直接按输入关键字定位
function onSearchEnter() {
  searchByKeyword(searchKeyword.value);
}

// 读取标记当前坐标
function markerPosition(): [number, number] {
  const pos = marker?.getPosition();
  return [
    pos?.getLng() ?? DEFAULT_CENTER[0],
    pos?.getLat() ?? DEFAULT_CENTER[1],
  ];
}

// 移动标记与视野（zoomIn=true 时缩放到 16 级，用于搜索定位）
function moveTo(lnglat: [number, number], zoomIn: boolean) {
  marker?.setPosition(lnglat);
  map?.setCenter(lnglat);
  // 搜索定位需要拉近视野便于微调
  if (zoomIn) {
    map?.setZoom(16);
  }
}

// 逆地理编码并回抛选点结果
function pickAt(lnglat: [number, number]) {
  geocoder?.getAddress(lnglat, (geoStatus: string, result: any) => {
    // 逆地理失败（配额/网络）：仅回抛坐标，省市区留给用户手选
    const regeocode =
      geoStatus === 'complete' && result?.regeocode ? result.regeocode : null;
    emit('select', buildResult(lnglat, regeocode));
  });
}

// 组装回抛载荷：经纬度 6 位小数；直辖市/直筒子市空档用上级名称补齐
// （宿主侧再经 matchRegionPath 与同源级联树对齐，见 amap-district）
function buildResult(lnglat: [number, number], regeocode: any): AmapPickResult {
  const comp = regeocode?.addressComponent ?? {};
  // 高德对直辖市可能返回空数组而非空串，统一收敛为字符串
  const asText = (v: any): string => (typeof v === 'string' ? v : '');
  const province: string = asText(comp.province);
  // 直辖市 city 为空 → 用省名补齐；区县为空 → 用市名补齐
  const city: string = asText(comp.city) || province;
  const district: string = asText(comp.district) || city;
  return {
    address: suggestAddress(regeocode, [province, city, district]),
    city,
    district,
    latitude: Number(lnglat[1].toFixed(6)),
    longitude: Number(lnglat[0].toFixed(6)),
    province,
  };
}

// 建议详细地址：完整地址剥离省市区前缀，仅留街道门牌（允许用户手动修正）
function suggestAddress(regeocode: any, parts: string[]): string {
  let address: string = regeocode?.formattedAddress ?? '';
  // 逐级剥离省/市/区前缀（直辖市省市同名时第二次剥离自然不命中）
  for (const part of parts) {
    if (part && address.startsWith(part)) {
      address = address.slice(part.length);
    }
  }
  return address;
}

// 销毁地图释放资源（抽屉关闭即组件卸载）
function destroyMap() {
  map?.destroy();
  map = null;
  marker = null;
  geocoder = null;
  placeSearch = null;
  amapNs = null;
}
</script>

<template>
  <div class="w-full">
    <!-- 降级提示：Key 未配置或加载失败时不阻断表单手填（STO-R25 降级原则） -->
    <a-alert
      v-if="status === 'degraded'"
      :message="$t('page.store.map.degradedHint')"
      show-icon
      type="warning"
    />
    <template v-else>
      <!-- 关键字搜索框（AutoComplete 绑定其原生 input；回车直搜兜底无坐标候选） -->
      <a-input
        ref="searchInputComp"
        v-model:value="searchKeyword"
        allow-clear
        class="mb-2"
        :placeholder="$t('page.store.map.searchPlaceholder')"
        @press-enter="onSearchEnter"
      />
      <!-- 地图容器：点击或拖拽标记选点 -->
      <div ref="mapContainer" class="h-72 w-full rounded border"></div>
      <!-- 操作提示 -->
      <div class="text-muted-foreground mt-1 text-xs">
        {{ $t('page.store.map.pickHint') }}
      </div>
    </template>
  </div>
</template>

<style>
/* 高德搜索联想下拉默认 z-index 低于 Vben 抽屉，提升层级保证下拉可见可点 */
.amap-sug-result {
  z-index: 2100;
}
</style>
