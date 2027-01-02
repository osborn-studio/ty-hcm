// 菜单和页面用到的图标都要随页面打包，不向外部图标服务取图。
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

import { _api, iconLoaded, loadIcon } from '@iconify/vue';
import { expect, it, vi } from 'vitest';

import '../index';

const web = resolve(import.meta.dirname, '../../../../../..'); // 前端根目录
const routes = resolve(web, '../../../backend/app/admin/service/internal'); // 菜单由后端下发
const names = /["'`]((?:lucide|mdi):[a-z0-9-]+)["'`]/g; // 两套图标的写法

// 收集一个目录里写明的图标名，跳过依赖、产物和测试。
function used(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((item) => {
    const path = join(dir, item.name);
    if (item.isDirectory())
      return /^(?:node_modules|dist|__tests__)$/.test(item.name)
        ? []
        : used(path);
    if (!/\.(?:go|ts|tsx|vue)$/.test(item.name) || /[._]test\./.test(item.name))
      return [];
    return [...readFileSync(path, 'utf8').matchAll(names)].map(
      (match) => match[1] as string,
    );
  });
}

it('前端页面和后端菜单用到的图标都在本地', () => {
  const found = [join(web, 'apps'), join(web, 'packages'), routes].flatMap(
    (dir) => used(dir),
  );
  // 两处都要真的找到图标，避免目录搬走后测试空过。
  expect(found).toContain('lucide:building-2');
  expect(found).toContain('mdi:keyboard-esc');
  expect([...new Set(found)].filter((name) => !iconLoaded(name))).toEqual([]);
});

it('遇到没有打包的图标也不访问外部地址', async () => {
  // 图标库载入时就记下了取图函数，只能从它自己的入口替换。
  const fetch = vi.fn().mockResolvedValue(new Response('{}'));
  _api.setFetch(fetch);
  await loadIcon('lucide:not-packed-icon').catch(() => undefined);
  expect(fetch).not.toHaveBeenCalled();
});
