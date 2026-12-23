<script lang="ts" setup>
import type { homeservicev1_LocationPoint } from '#/api/generated/admin/service/v1';

import { onBeforeUnmount, onMounted, ref, watch } from 'vue';

import { loadAmap } from '#/utils/amap';

// HOM-04 检测地点分布图：高德散点，点大小随已检测人次变化，点击显示地点名+人数
const props = defineProps<{ points?: homeservicev1_LocationPoint[] }>();

const container = ref<HTMLDivElement | null>(null);
const errorMsg = ref('');

// SDK 边界对象统一 any（amap.ts 约定：业务侧不依赖其类型）
let amapNs: any = null;
let map: any = null;
let infoWindow: any = null;
const markers: any[] = [];

// 点大小随人数变化（最小 8，对数放大，上限 32）
function radiusFor(count: number): number {
  if (!count || count <= 0) {
    return 8;
  }
  return Math.min(32, 8 + Math.log10(count + 1) * 10);
}

// 清除已绘散点
function clearMarkers() {
  for (const m of markers) {
    m.setMap?.(null);
  }
  markers.length = 0;
}

// 绘制散点
function drawMarkers() {
  if (!amapNs || !map || !infoWindow) {
    return;
  }
  clearMarkers();
  const pts = (props.points ?? []).filter((p) => p.longitude && p.latitude);
  for (const p of pts) {
    const radius = radiusFor(p.testedCount ?? 0);
    const marker = new amapNs.CircleMarker({
      center: [p.longitude, p.latitude],
      radius,
      strokeColor: '#FF6B35',
      strokeWeight: 2,
      strokeOpacity: 0.9,
      fillColor: '#FF6B35',
      fillOpacity: 0.55,
      cursor: 'pointer',
      zIndex: 100,
    });
    marker.setMap(map);
    // 鼠标悬停提示（mouseover 弹地点名+人数，mouseout 关闭）
    marker.on('mouseover', () => {
      infoWindow.setContent(
        `<div style="padding:4px 6px;font-size:12px"><div style="font-weight:600">${p.placeName || '(未命名地点)'}</div><div>已检测 ${p.testedCount ?? 0} 人</div></div>`,
      );
      infoWindow.open(map, [p.longitude, p.latitude]);
    });
    marker.on('mouseout', () => {
      infoWindow.close();
    });
    markers.push(marker);
  }
}

// 初始化地图
async function initMap() {
  if (!container.value) {
    return;
  }
  try {
    amapNs = await loadAmap();
  } catch {
    errorMsg.value = '地图加载失败（未配置高德 Key）';
    return;
  }
  const pts = (props.points ?? []).filter((p) => p.longitude && p.latitude);
  // 中心：首个点 or 默认上海
  const center = pts.length ? [pts[0]!.longitude, pts[0]!.latitude] : [121.4737, 31.2304];
  map = new amapNs.Map(container.value, {
    zoom: 11,
    center,
    mapStyle: 'amap://styles/whitesmoke',
  });
  // CircleMarker / InfoWindow 按需加载插件
  amapNs.plugin(['AMap.CircleMarker'], () => {
    infoWindow = new amapNs.InfoWindow({
      offset: new amapNs.Pixel(0, -16),
      closeWhenClickMap: true,
    });
    drawMarkers();
  });
}

watch(
  () => props.points,
  () => drawMarkers(),
);

onMounted(initMap);

onBeforeUnmount(() => {
  clearMarkers();
  map?.destroy?.();
  map = null;
});
</script>

<template>
  <div
    v-if="errorMsg"
    class="flex h-[360px] items-center justify-center text-sm text-muted-foreground"
  >
    {{ errorMsg }}
  </div>
  <div
    v-else
    ref="container"
    class="h-[360px] w-full"
  ></div>
</template>
