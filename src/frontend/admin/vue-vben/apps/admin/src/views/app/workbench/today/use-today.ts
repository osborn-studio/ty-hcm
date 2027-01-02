// 各块分别读取：一块失败只影响自己。人事资料失权时立即撤下旧内容，再把还有权限的重读一次。
import type { BlockKey, Found } from './source';

import {
  computed,
  onActivated,
  onDeactivated,
  onMounted,
  onUnmounted,
  reactive,
} from 'vue';
import { useRouter } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { personnelFailure, personnelGuard, usePersonnel } from '#/api';

import { hasRosterRoutes, isDailyMenu } from '../../personnel/roster-access';
import { arrange } from './order';
import { itemsOf, readBlock, todayKeys, todayOf } from './source';

/** 一块现在的情况。denied 是后端收回了权限，整块不出现；stale 是内容已撤下、等着重读。 */
export interface Block {
  found?: Found;
  phase: 'denied' | 'failed' | 'loading' | 'ready' | 'stale';
}

type Blocks = Map<BlockKey, Block>;
type Load = (key: BlockKey) => Promise<void>;

/** 今日页的取数和排序。 */
export function useToday() {
  const keys = useKeys();
  const blocks: Blocks = reactive(
    new Map<BlockKey, Block>(keys.map((key) => [key, { phase: 'stale' }])),
  );
  const load = useLoader(blocks);
  bindPage(blocks, load);
  // 人数不影响要做的事，单独显示。
  const people = computed(() => blocks.get('people'));
  return { ...summary(blocks), load, people };
}

/** 把各块的情况合成页面要显示的内容。 */
function summary(blocks: Blocks) {
  const work = computed(() =>
    [...blocks].filter(
      ([key, { phase }]) => key !== 'people' && phase !== 'denied',
    ),
  );
  // 已经读到的块。
  const found = computed(() => foundIn(work.value));
  const today = computed(() => todayOf(Object.values(found.value)));
  return {
    // 能看的几块全被收回，和「没有事」是两回事。一块都没下发的不算。
    denied: computed(() => {
      const mine = [...blocks].filter(([key]) => key !== 'people');
      return mine.length > 0 && work.value.length === 0;
    }),
    failed: computed(() => keysIn(work.value, 'failed')),
    loading: computed(() =>
      work.value.some(([, { phase }]) => ['loading', 'stale'].includes(phase)),
    ),
    plan: computed(() => arrange(itemsOf(found.value), today.value)),
    rest: computed(() => restIn(work.value)),
    today,
    work,
  };
}

/** 各块读到的东西，没读到的不列。 */
function foundIn(blocks: [BlockKey, Block][]) {
  return Object.fromEntries(
    blocks.flatMap(([key, { found }]) => (found ? [[key, found]] : [])),
  );
}

/** 还有几件没读出来的清单。 */
function restIn(blocks: [BlockKey, Block][]) {
  return blocks.flatMap(([key, { found }]) =>
    found?.rest ? [{ count: found.rest, key }] : [],
  );
}

/** 处在某种情况的块。 */
function keysIn(blocks: [BlockKey, Block][], phase: Block['phase']) {
  return blocks.flatMap(([key, block]) => (block.phase === phase ? [key] : []));
}

/** 能读哪几块。花名册还要确认是新版名册菜单，旧版没有这个接口。 */
function useKeys() {
  const router = useRouter();
  const routes = useAccessStore().accessRoutes as Parameters<
    typeof isDailyMenu
  >[0];
  const roster = hasRosterRoutes(routes) && isDailyMenu(routes);
  return todayKeys((name) => router.hasRoute(name)).filter(
    (key) => key !== 'people' || roster,
  );
}

/** 读一块并记下结果。别处失权会让在途请求作废，作废的再读，次数有上限。 */
function useLoader(blocks: Blocks) {
  const turns = new Map<BlockKey, number>(); // 每块最新一次读取
  async function load(key: BlockKey, left = blocks.size): Promise<void> {
    const turn = (turns.get(key) ?? 0) + 1;
    turns.set(key, turn);
    blocks.set(key, { phase: 'loading' });
    const result = await attempt(key);
    // 期间又读过一次的，以新的为准。
    if (turns.get(key) !== turn) return;
    if (result !== 'cancelled') blocks.set(key, result);
    else if (left > 0) await load(key, left - 1);
    else blocks.set(key, { phase: 'failed' });
  }
  return (key: BlockKey) => load(key);
}

/** 读一次。一块分几次读，读到一半失权的整块作废。 */
async function attempt(key: BlockKey): Promise<'cancelled' | Block> {
  const check = personnelGuard();
  try {
    const found = await readBlock(key);
    check();
    return { found, phase: 'ready' };
  } catch (error) {
    const failure = personnelFailure(error);
    if (failure === 'cancelled') return failure;
    return {
      phase: failure === 403 || failure === 404 ? 'denied' : 'failed',
    };
  }
}

/** 切走超过这么久再回来就重读。 */
const AWAY = 5 * 60_000;

/** 进入、回到页面时重读，离开和失权时撤下内容。 */
function bindPage(blocks: Blocks, load: Load) {
  const access = useAccessStore();
  let active = false; // 页面正在显示
  const reload = (phases: Block['phase'][]) => {
    for (const [key, { phase }] of blocks)
      if (phases.includes(phase)) void load(key);
  };
  usePersonnel(() => {
    clear(blocks);
    // 退出登录或菜单还没核好时只撤内容，不再发请求。在途的由它自己重读。
    if (active && access.accessToken && access.isAccessChecked)
      reload(['stale']);
  });
  bindShown((shown) => {
    if (shown && !active) reload(['stale', 'failed']);
    if (!shown) clear(blocks);
    active = shown;
  });
  bindAway(() => active && reload(['ready', 'failed']));
}

/** 撤下读到的内容，等着重读。没有权限的块不再打扰。 */
function clear(blocks: Blocks) {
  for (const [key, { phase }] of blocks)
    if (phase === 'ready') blocks.set(key, { phase: 'stale' });
}

/** 页面显示和离开时各报一次，页签缓存的进出也算。 */
export function bindShown(change: (shown: boolean) => void) {
  onMounted(() => change(true));
  onActivated(() => change(true));
  onDeactivated(() => change(false));
  onUnmounted(() => change(false));
}

/** 切走超过五分钟再回来时报一次，日期和件数可能已经变了。 */
export function bindAway(back: () => void) {
  let hidden = Date.now(); // 切到别的窗口的时刻
  const visibility = () => {
    if (document.hidden) hidden = Date.now();
    else if (Date.now() - hidden > AWAY) back();
  };
  onMounted(() => document.addEventListener('visibilitychange', visibility));
  onUnmounted(() =>
    document.removeEventListener('visibilitychange', visibility),
  );
}
