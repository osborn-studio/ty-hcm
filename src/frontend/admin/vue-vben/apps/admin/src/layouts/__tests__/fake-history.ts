// 单测环境的历史不会真的前进后退，这里按浏览器的规矩做一份：go 是异步的，到了才通知页面。
import { vi } from 'vitest';

// 一条历史记录。
interface Entry {
  state: unknown; // 随记录保存的内容
  url: string; // 完整地址
}

/** 换上假的历史和地址，返回查看和操作它的方法。 */
export function fakeHistory(first = 'http://127.0.0.1/#/app/list') {
  const entries: Entry[] = [{ state: null, url: first }];
  let index = 0;
  let exits = 0; // 在第一条记录上再返回的次数，相当于退出应用
  const now = () => entries[index] as Entry;
  const full = (url?: null | string | URL) =>
    url ? new URL(String(url), now().url).href : now().url;
  // 走到目标记录后通知页面。没有这条记录时什么都不发生。
  const go = (delta = 0) => {
    setTimeout(() => {
      if (index + delta < 0) exits++;
      if (!entries[index + delta]) return;
      index += delta;
      // 单测环境造的事件不带 state，自己补上。
      const event = Object.assign(new Event('popstate'), {
        state: now().state,
      });
      window.dispatchEvent(event);
    });
  };
  const history = {
    back: () => go(-1),
    forward: () => go(1),
    go,
    pushState(state: unknown, _: string, url?: null | string) {
      entries.splice(index + 1, entries.length, { state, url: full(url) });
      index++;
    },
    replaceState(state: unknown, _: string, url?: null | string) {
      entries[index] = { state, url: full(url) };
    },
    get length() {
      return entries.length;
    },
    get state() {
      return now().state;
    },
  };
  // 地址跟着当前记录走，路由按它判断到了哪一页。
  const location = new Proxy({} as Location, {
    get: (_, key) => Reflect.get(new URL(now().url), key),
  });
  vi.stubGlobal('history', history);
  vi.stubGlobal('location', location);
  return {
    exits: () => exits,
    hash: () => new URL(now().url).hash,
    index: () => index,
    length: () => entries.length,
  };
}

/** 等历史走到位、页面处理完。 */
export function rest(ms = 250) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
