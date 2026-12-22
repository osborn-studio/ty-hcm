// 独立验证本人数据范围的展示、刷新、失效和旧响应隔离。
import { defineComponent, h, KeepAlive, nextTick, ref } from 'vue';

import { mount } from '@vue/test-utils';
import { Alert, Button, Empty } from 'ant-design-vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import PersonalScopes from '../personal-scopes.vue';

// 请求替身只暴露任务约定的本人范围 mutation。
const mine = vi.hoisted(() => ({ mutateAsync: vi.fn() }));
vi.mock('#/api', () => ({ useHcmAllocations: () => ({ mine }) }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 已挂载组件统一在用后清理，避免监听器泄漏到其他用例。
const mountedViews: { unmount: () => void }[] = [];
const mountOptions = {
  global: { components: { AAlert: Alert, AButton: Button, AEmpty: Empty } },
};

/** 记录需要自动卸载的组件。 */
function track<T extends { unmount: () => void }>(view: T): T {
  mountedViews.push(view);
  return view;
}

/** 挂载无属性的独立个人范围组件。 */
function mountScopes() {
  return track(mount(PersonalScopes, mountOptions));
}

/** 等待 mutation 链和 Vue 渲染完成，不依赖真实计时器。 */
async function settle() {
  await Promise.resolve();
  await nextTick();
  await Promise.resolve();
  await nextTick();
}

/** 挂载由 KeepAlive 缓存的工作台宿主。 */
function mountCachedScopes() {
  const visible = ref(true);
  const Host = defineComponent({
    setup() {
      return () =>
        h(KeepAlive, null, {
          default: () => (visible.value ? h(PersonalScopes) : null),
        });
    },
  });
  return { host: track(mount(Host, mountOptions)), visible };
}

/** 生成一条完整的合成数据范围。 */
function scopeRow(overrides: Record<string, string> = {}) {
  return {
    group: '合成工资组甲',
    itemId: 'payroll-read',
    itemName: '工资查看',
    key: 'STORE-001',
    kind: 'STORE',
    objectId: 'store-001',
    objectName: '合成门店甲',
    roleId: '9007199254740993',
    roleName: '合成店长',
    until: '2027-01-01T00:00:00+08:00',
    ...overrides,
  };
}

beforeEach(() => {
  mine.mutateAsync.mockReset();
});

afterEach(() => {
  // 逆序卸载宿主和组件，再恢复计时器及间谍。
  for (const view of mountedViews.reverse()) view.unmount();
  mountedViews.length = 0;
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('个人数据范围展示', () => {
  // 计数保持十进制字符串，角色、事项和对象身份完整可核对。
  it('展示标题、大整数数量及全部范围字段', async () => {
    mine.mutateAsync.mockResolvedValue({
      items: [scopeRow()],
      total: '9007199254740995',
    });
    const view = mountScopes();
    expect(view.text()).toContain('hcm.personal.loading');

    await settle();

    expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
    expect(view.text()).toContain('hcm.personal.title');
    expect(view.text()).toContain('hcm.personal.count');
    expect(view.text()).toContain('9007199254740995');
    expect(view.text()).toContain('合成店长');
    expect(view.text()).toContain('9007199254740993');
    expect(view.text()).toContain('工资查看');
    expect(view.text()).toContain('payroll-read');
    expect(view.text()).toContain('合成门店甲');
    expect(view.text()).toContain('store-001');
    expect(view.text()).toContain('STORE');
    expect(view.text()).toContain('hcm.personal.key');
    expect(view.text()).toContain('STORE-001');
    expect(view.text()).toContain('hcm.personal.group');
    expect(view.text()).toContain('合成工资组甲');
    expect(view.text()).toContain('hcm.personal.until');
    expect(view.text()).toContain('2027-01-01T00:00:00+08:00');
    expect(view.text()).toContain('hcm.personal.note');
    expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  });

  // 名称和总数为可选字段，缺省时仍须保留稳定标识并给出实际行数。
  it('名称缺省显示稳定标识，总数缺省按条目数展示', async () => {
    mine.mutateAsync.mockResolvedValue({
      items: [
        scopeRow({ itemName: '', objectName: '', roleName: '', until: '' }),
      ],
    });
    const view = mountScopes();
    await settle();

    expect(view.text()).toContain('9007199254740993');
    expect(view.text()).toContain('payroll-read');
    expect(view.text()).toContain('store-001');
    expect(view.get('[data-personal="count"]').text()).toContain('1');
  });

  // 空数组与缺省 items 都是无结果，不得误报为读取失败。
  it.each([{ items: [], total: '0' }, {}])(
    '区分无结果状态 %#',
    async (data) => {
      mine.mutateAsync.mockResolvedValue(data);
      const view = mountScopes();
      await settle();

      expect(view.text()).toContain('hcm.personal.empty');
      expect(view.text()).not.toContain('hcm.personal.failed');
      expect(view.findAll('[data-personal="row"]')).toHaveLength(0);
    },
  );

  // 失败与空结果分开呈现，刷新成功后清除错误。
  it('读取失败可重试并恢复正常内容', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    mine.mutateAsync
      .mockRejectedValueOnce(new Error('synthetic-read-failure'))
      .mockResolvedValueOnce({ items: [scopeRow()], total: '1' });
    const view = mountScopes();
    await settle();

    expect(view.text()).toContain('hcm.personal.failed');
    expect(view.text()).not.toContain('hcm.personal.empty');
    expect(view.findAll('[data-personal="row"]')).toHaveLength(0);

    await view.get('[data-personal="refresh"]').trigger('click');
    await settle();
    expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
    expect(view.text()).not.toContain('hcm.personal.failed');
    expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  });
});

describe('个人数据范围生命周期', () => {
  // 新请求一开始便清空旧行，避免等待期间继续显示旧范围。
  it('手动刷新立即清空旧结果', async () => {
    let resolveSecond: ((value: object) => void) | undefined;
    mine.mutateAsync
      .mockResolvedValueOnce({ items: [scopeRow()], total: '1' })
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveSecond = resolve;
        }),
      );
    const view = mountScopes();
    await settle();
    expect(view.text()).toContain('合成门店甲');

    await view.get('[data-personal="refresh"]').trigger('click');
    expect(view.findAll('[data-personal="row"]')).toHaveLength(0);
    expect(view.text()).toContain('hcm.personal.loading');
    expect(view.text()).not.toContain('合成门店甲');

    resolveSecond?.({
      items: [scopeRow({ objectName: '合成门店乙' })],
      total: '1',
    });
    await settle();
    expect(view.text()).toContain('合成门店乙');
  });

  // KeepAlive 首次挂载只查一次，重新激活时重新清空并查询。
  it('重新激活页面时清空并重查', async () => {
    let resolveReactivated: ((value: object) => void) | undefined;
    mine.mutateAsync
      .mockResolvedValueOnce({ items: [scopeRow()], total: '1' })
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveReactivated = resolve;
        }),
      );
    const { host, visible } = mountCachedScopes();
    await settle();
    expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
    expect(host.text()).toContain('合成门店甲');

    visible.value = false;
    await nextTick();
    visible.value = true;
    await nextTick();
    await nextTick();
    expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
    expect(host.findAll('[data-personal="row"]')).toHaveLength(0);
    expect(host.text()).toContain('hcm.personal.loading');

    resolveReactivated?.({
      items: [scopeRow({ objectName: '重新激活门店' })],
      total: '1',
    });
    await settle();
    expect(host.text()).toContain('重新激活门店');
  });

  // 框架关闭自动焦点查询，因此组件显式响应窗口焦点。
  it('窗口重新获得焦点时刷新', async () => {
    mine.mutateAsync
      .mockResolvedValueOnce({ items: [], total: '0' })
      .mockResolvedValueOnce({ items: [scopeRow()], total: '1' });
    const view = mountScopes();
    await settle();

    window.dispatchEvent(new Event('focus'));
    await settle();
    expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
    expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  });

  // 多个截止时间只按最早时点触发，避免较晚授权掩盖先失效条目。
  it('最早授权截止时自动刷新', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-18T00:00:00Z'));
    mine.mutateAsync
      .mockResolvedValueOnce({
        items: [
          scopeRow({ until: '2026-12-18T00:02:00Z' }),
          scopeRow({ objectId: 'store-002', until: '2026-12-18T00:01:00Z' }),
        ],
        total: '2',
      })
      .mockResolvedValueOnce({ items: [], total: '0' });
    mountScopes();
    await settle();

    await vi.advanceTimersByTimeAsync(59_999);
    expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    await settle();
    expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  });

  // 较晚发出的请求拥有最新代次，先发出的迟到结果不能覆盖它。
  it('并发查询只保留最后一次结果', async () => {
    let resolveFirst: ((value: object) => void) | undefined;
    mine.mutateAsync
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveFirst = resolve;
        }),
      )
      .mockResolvedValueOnce({
        items: [scopeRow({ objectName: '最新范围', roleId: 'role-current' })],
        total: '1',
      });
    const view = mountScopes();
    window.dispatchEvent(new Event('focus'));
    await settle();
    expect(view.text()).toContain('最新范围');

    resolveFirst?.({
      items: [scopeRow({ objectName: '过期范围' })],
      total: '99',
    });
    await settle();
    expect(view.text()).toContain('最新范围');
    expect(view.text()).not.toContain('过期范围');
    expect(view.text()).not.toContain('99');
  });

  // 上一组件实例的迟到响应不得进入新会话实例。
  it('卸载后的旧响应不会污染重新挂载的会话', async () => {
    let resolveOld: ((value: object) => void) | undefined;
    mine.mutateAsync
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveOld = resolve;
        }),
      )
      .mockResolvedValueOnce({
        items: [scopeRow({ objectName: '新会话范围' })],
        total: '1',
      });
    const oldView = mountScopes();
    oldView.unmount();
    const newView = mountScopes();
    await settle();

    resolveOld?.({
      items: [scopeRow({ objectName: '旧会话范围' })],
      total: '1',
    });
    await settle();
    expect(newView.text()).toContain('新会话范围');
    expect(newView.text()).not.toContain('旧会话范围');
  });

  // 卸载同时移除焦点监听和截止计时器，不能触发后台重查。
  it('卸载后清理焦点监听与截止计时器', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-18T00:00:00Z'));
    mine.mutateAsync.mockResolvedValue({
      items: [scopeRow({ until: '2026-12-18T00:01:00Z' })],
      total: '1',
    });
    const view = mountScopes();
    await settle();
    view.unmount();

    await vi.advanceTimersByTimeAsync(120_000);
    window.dispatchEvent(new Event('focus'));
    await settle();
    expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
  });
});

it('直授只显示来源，无虚构角色编号', async () => {
  mine.mutateAsync.mockResolvedValue({
    items: [scopeRow({ roleId: '0', roleName: '个人直接授权' })],
    total: '1',
  });
  const view = mountScopes();
  await settle();
  expect(view.text()).toContain('个人直接授权');
  expect(view.findAll('*').some((node) => node.text().trim() === '0')).toBe(
    false,
  );
});
