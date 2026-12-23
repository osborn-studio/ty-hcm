/**
 * 省市区级联数据源（与地图服务同源，STO-R25）
 * 优先经高德行政区划接口（DistrictSearch，level=country+subdistrict=3 一次拉取全量树）
 * 构建三级级联选项并做会话级缓存；地图不可用（Key 未配置/加载失败/查询失败）时
 * 回退到静态行政区划包 element-china-area-data，保证表单永远可用。
 */
import { pcaTextArr } from 'element-china-area-data';

import { loadAmap } from '#/utils/amap';

// 级联选项结构（value=label=行政区划名称，与既有落库口径一致）
export interface DistrictOption {
  children?: DistrictOption[];
  label: string;
  value: string;
}

// 会话级缓存 key：同一浏览器会话仅拉取一次全量行政区划树（结构变更时升版失效旧缓存）
const CACHE_KEY = 'amap-district-tree-v2';

// 查询超时上限：JSAPI 在鉴权失败（如安全密钥缺失）时可能不回调，超时即走静态回退
const SEARCH_TIMEOUT_MS = 6000;

// 高德行政区划节点（仅声明本模块用到的字段，SDK 边界对象）
interface AmapDistrictNode {
  districtList?: AmapDistrictNode[];
  level: string;
  name: string;
}

// 叶子节点（区县级）构造
function leaf(name: string): DistrictOption {
  return { label: name, value: name };
}

// 构建"区县"级：仅保留区县层级（直筒子市如东莞的下级是镇 street，需过滤），
// 无区县时用市名补齐，保证三级路径完整
function buildDistrictLevel(city: AmapDistrictNode): DistrictOption[] {
  const districts = (city.districtList ?? []).filter(
    (d) => d.level === 'district',
  );
  // 空档补齐：东莞/中山/省直辖县级行政区划等无区县市
  if (districts.length === 0) {
    return [leaf(city.name)];
  }
  return districts.map((d) => leaf(d.name));
}

// 构建"市"级：直辖市/特别行政区（子节点直接是区县）用省名补一层市级节点
function buildCityLevel(province: AmapDistrictNode): DistrictOption[] {
  const children = province.districtList ?? [];
  // 子节点已是区县级 → 直辖市/特别行政区，市名=省名（与逆地理 city 为空时的补齐一致）
  if (children.length > 0 && children[0]?.level === 'district') {
    return [
      {
        label: province.name,
        value: province.name,
        children: children.map((d) => leaf(d.name)),
      },
    ];
  }
  // 常规省份：逐市构建区县级
  return children.map((city) => ({
    label: city.name,
    value: city.name,
    children: buildDistrictLevel(city),
  }));
}

// 高德省份列表 → 三级级联选项树（含同名补档）
function normalizeTree(provinces: AmapDistrictNode[]): DistrictOption[] {
  return provinces.map((province) => ({
    label: province.name,
    value: province.name,
    children: buildCityLevel(province),
  }));
}

// 经高德 DistrictSearch 拉取全国三级行政区划树（带超时保护）
function searchCountryTree(amap: any): Promise<AmapDistrictNode[]> {
  return new Promise((resolve, reject) => {
    // 鉴权失败等场景 JSAPI 可能不回调，超时兜底保证回退路径可达
    const timer = setTimeout(
      () => reject(new Error('行政区划查询超时')),
      SEARCH_TIMEOUT_MS,
    );
    // level=country + subdistrict=3：一次查询返回 省→市→区县 全量
    const search = new amap.DistrictSearch({
      level: 'country',
      subdistrict: 3,
    });
    search.search('中国', (status: string, result: any) => {
      // 回调已到达，取消超时兜底
      clearTimeout(timer);
      // 成功时取国家节点下的省份列表，否则按失败上抛走回退
      if (status === 'complete' && result?.districtList?.[0]?.districtList) {
        resolve(result.districtList[0].districtList);
      } else {
        reject(new Error(`行政区划查询失败:${status}`));
      }
    });
  });
}

// 读取会话缓存（解析失败按未命中处理，不抛错）
function readCache(): DistrictOption[] | null {
  try {
    const raw = sessionStorage.getItem(CACHE_KEY);
    return raw ? (JSON.parse(raw) as DistrictOption[]) : null;
  } catch {
    // 缓存损坏视为未命中，走正常拉取
    return null;
  }
}

// 逆地理省市区 → 级联树路径匹配（同源对齐）：
// 以区县名在省下反查所属市，天然兼容直辖市（regeo 无市名而树为"北京城区"）、
// 重庆双城区、直筒子市补档等命名差异；树中无法命中时原样返回（级联显示原文）
export async function matchRegionPath(
  province: string,
  city: string,
  district: string,
): Promise<[string, string, string]> {
  const options = await fetchDistrictOptions();
  const prov = options.find((p) => p.value === province);
  // 省未命中（如回退静态树命名差异）：按原值返回，不做强行改写
  if (!prov) {
    return [province, city || province, district || city || province];
  }
  // 优先以区县名定位所属市（覆盖直辖市 city 为空、命名不一致场景）
  const target = district || city || province;
  for (const c of prov.children ?? []) {
    if ((c.children ?? []).some((d) => d.value === target)) {
      return [province, c.value, target];
    }
  }
  // 区县未命中：尝试市名命中后取市下补档项，仍失败则原样返回
  const cityNode = (prov.children ?? []).find((c) => c.value === city);
  if (cityNode) {
    return [province, cityNode.value, cityNode.children?.[0]?.value ?? city];
  }
  return [province, city || province, target];
}

// 获取省市区级联选项：缓存 → 同源拉取 → 静态回退（永不 reject）
export async function fetchDistrictOptions(): Promise<DistrictOption[]> {
  // 命中会话缓存直接返回
  const cached = readCache();
  if (cached) {
    return cached;
  }
  try {
    // 同源路径：高德行政区划 → 构建三级树 → 写缓存
    const amap = await loadAmap();
    const tree = normalizeTree(await searchCountryTree(amap));
    sessionStorage.setItem(CACHE_KEY, JSON.stringify(tree));
    return tree;
  } catch (error) {
    // 回退路径：静态行政区划包保证表单可用，并记录失败原因
    console.error('行政区划同源数据获取失败，回退静态数据', error);
    return pcaTextArr as unknown as DistrictOption[];
  }
}
