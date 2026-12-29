// 仅当前文档内存持有返回条件，刷新、失权和跨窗不恢复个人内容。
import type { DailyQuery } from './roster-daily';
import type { RosterTarget } from '../../../api/composables/personnel';

import { effectScope, onScopeDispose, shallowRef, watch } from 'vue';

import { onPersonnelClear } from '#/api';

import { rosterPath } from './roster-access';

// 不缓存详情或列表正文。
interface Position extends RosterTarget {
  scroll: number; // 名册滚动位置
}
interface Session {
  valid: () => boolean; // 访问范围仍有效
  until: number; // 最早到期时刻
  go: (path: string) => void; // 由发起页提供的导航
}
interface Visit {
  scope: ReturnType<typeof effectScope>; // 生命周期独立于列表组件
  ref: string; // 一次性随机引用
  position: Position; // 恢复定位依据
  session: Session; // 失效校验
}

// 详情页可订阅引用失效，避免正文跨会话保留。
const visit = shallowRef<Visit>();

// 切账或撤权主动销毁。
export function forgetRoster() {
  forgetDaily();
  visit.value?.scope.stop();
  visit.value = undefined;
}

// 每次读取前都重新确认授权。
function current() {
  const row = visit.value;
  if (row && (!row.session.valid() || !(row.session.until > Date.now())))
    forgetRoster();
  return visit.value;
}

// 列表离开后接手最早截止时刻。超长有效期分段计时，销毁时撤销定时器。
function expireAt(until: number) {
  const delay = () => Math.min(Math.max(until - Date.now(), 0), 2_147_483_647);
  let timer = setTimeout(check, delay());
  // 每次唤醒重新核对真实截止，避免早触发和定时器溢出。
  function check() {
    if (until <= Date.now()) return forgetRoster();
    timer = setTimeout(check, delay());
  }
  onScopeDispose(() => clearTimeout(timer));
}

// 列表卸载后仍同步捕获失权，不让同一轮的新登录覆盖中间状态。
function monitor(session: Session) {
  const scope = effectScope(true);
  scope.run(() => {
    expireAt(session.until);
    watch(
      session.valid,
      (valid) => {
        if (!valid) forgetRoster();
      },
      { flush: 'sync' },
    );
  });
  return scope;
}

// 只使用随机数构造 URL。
export function openRosterRow(position: Position, session: Session) {
  forgetRoster();
  if (
    !session.valid() ||
    !(session.until > Date.now()) ||
    !position.query.snapshot ||
    !position.key
  )
    throw new Error('PER_FORBIDDEN');
  const ref = crypto.randomUUID();
  visit.value = {
    ref,
    scope: monitor(session),
    position: { ...position, query: { ...position.query } },
    session,
  };
  session.go(`${rosterPath}/detail/${ref}`);
  return ref;
}

// 提供独立副本，详情交互不可覆盖列表条件。
export function resolveTarget(ref: string): RosterTarget | undefined {
  const row = current();
  if (!row || row.ref !== ref) return;
  return { key: row.position.key, query: { ...row.position.query } };
}

// 用户明确返回时交由当前路由实例导航。
export function backToRoster() {
  current()?.session.go(rosterPath);
}

// 列表重入仅消费一次，数据须重新经服务端核验。
export function takeReturn() {
  const state = current()?.position;
  forgetRoster();
  return state;
}

// 日名册与办理页只交接定位依据，离开源组件后仍响应统一清场。
let daily:
  | {
      kind: string; // 目标业务
      query: DailyQuery; // 包含日期、行键和原快照的独立副本
      scope: ReturnType<typeof effectScope>; // 独立于来源抽屉
    }
  | undefined;

// 消费、超时和统一清场都撤下监听及临时查询。
function forgetDaily() {
  daily?.scope.stop();
  daily = undefined;
}

// 不保存整行资料，跳转被取消也会在一分钟后自动释放。
export function rememberDaily(kind: string, query: DailyQuery, key?: string) {
  forgetDaily();
  if (!kind || !key || !query.day || !query.snapshot) return;
  const scope = effectScope(true);
  scope.run(() => {
    onPersonnelClear(forgetDaily);
    const timer = setTimeout(forgetDaily, 60_000);
    onScopeDispose(() => clearTimeout(timer));
  });
  // 查询中的数组和筛选对象也需脱离名册绑定。
  const fields = query.fields?.slice();
  const filters = query.filters && { ...query.filters };
  daily = { kind, scope, query: { ...query, fields, filters, key } };
}

// 只消费一次，错人或错业务也立即失效。
export function takeDaily(kind: string, key: string) {
  const pending = daily;
  forgetDaily();
  if (pending?.kind === kind && pending.query.key === key) return pending.query;
}
