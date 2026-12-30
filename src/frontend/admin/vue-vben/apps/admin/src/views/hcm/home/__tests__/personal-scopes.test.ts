// 独立验证本人数据范围的展示、刷新、失效和旧响应隔离。
import { defineComponent, h, KeepAlive, nextTick, ref } from 'vue';

import { mount } from '@vue/test-utils';
import { Alert, Button, Empty } from 'ant-design-vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { registerGlobComp } from '#/registerGlobComp';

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

// 在同一虚拟时间轴模拟在途耗时和定时器，设备墙钟仍可独立回拨。
function mockExpiryTime() {
  vi.useFakeTimers({
    toFake: [
      'setTimeout',
      'clearTimeout',
      'setInterval',
      'clearInterval',
      'setImmediate',
      'clearImmediate',
      'Date',
      'performance',
    ],
  });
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
  // 数据层保留稳定标识和原始时刻，普通 DOM 只展示业务资料。
  it('保留数据层精度且普通页面无内部编码或原始时刻', async () => {
    const original = scopeRow();
    mine.mutateAsync.mockResolvedValue({
      items: [original],
      total: '9007199254740995',
      context: {
        bookId: '1',
        timeZone: 'Asia/Shanghai',
        evaluatedAt: '2026-12-18T00:00:00Z',
      },
    });
    const view = mountScopes();
    expect(view.text()).toContain('hcm.personal.loading');

    await settle();

    expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
    expect(view.text()).toContain('hcm.personal.title');
    expect(view.text()).toContain('hcm.personal.count');
    expect(view.text()).toContain('9007199254740995');
    expect(view.text()).toContain('合成店长');
    expect(view.text()).toContain('工资查看');
    expect(view.text()).toContain('合成门店甲');
    expect(view.text()).toContain('hcm.personal.group');
    expect(view.text()).toContain('合成工资组甲');
    expect(view.text()).toContain('hcm.personal.until');
    expect(view.text()).toContain('2027-01-01 00:00:00（北京时间）');
    expect(view.text()).toContain('hcm.personal.note');
    for (const internal of [
      '9007199254740993',
      'payroll-read',
      'store-001',
      'STORE',
      'STORE-001',
      '2027-01-01T00:00:00+08:00',
    ]) {
      expect(view.text()).not.toContain(internal);
    }
    expect(view.vm.snapshot).toEqual([original]);
    expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  });

  // 权限明细仍是服务端返回的原行，页面翻译默认动作名。
  it('任职执行项不显示技术动作名且保留原范围', async () => {
    const original = scopeRow({
      itemName: '异动term_execute',
      itemId: 'per.term_execute',
    });
    mine.mutateAsync.mockResolvedValue({ items: [original] });
    const view = mountScopes();
    await settle();
    expect(view.text()).toContain('personnelMove.termExecute');
    expect(view.text()).not.toContain('term_execute');
    expect(view.vm.snapshot).toEqual([original]);
  });

  // 名称无法由同版稳定键唯一补齐时，普通页面显示待核对且不暴露标识。
  it('名称缺省显示资料待核对，数据层稳定标识不丢失', async () => {
    const original = scopeRow({
      itemName: '',
      objectName: '',
      roleName: '',
      until: '',
    });
    mine.mutateAsync.mockResolvedValue({ items: [original] });
    const view = mountScopes();
    await settle();

    expect(view.text()).toContain('hcm.personal.pending');
    expect(view.text()).not.toContain('9007199254740993');
    expect(view.text()).not.toContain('payroll-read');
    expect(view.text()).not.toContain('store-001');
    expect(view.vm.snapshot).toEqual([original]);
    expect(view.get('[data-personal="count"]').text()).toContain('1');
  });

  it('展示大整数数量、业务名称和账套截止', async () => {
    mine.mutateAsync.mockResolvedValue({
      context: {
        bookId: '1',
        timeZone: 'Asia/Shanghai',
        evaluatedAt: '2026-12-18T00:00:00Z',
      },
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
    expect(view.text()).not.toContain('9007199254740993');
    expect(view.text()).toContain('工资查看');
    expect(view.text()).not.toContain('payroll-read');
    expect(view.text()).toContain('合成门店甲');
    expect(view.text()).not.toContain('store-001');
    expect(view.text()).not.toContain('STORE');
    expect(view.text()).not.toContain('hcm.personal.key');
    expect(view.text()).not.toContain('STORE-001');
    expect(view.text()).toContain('hcm.personal.group');
    expect(view.text()).toContain('合成工资组甲');
    expect(view.text()).toContain('hcm.personal.until');
    expect(view.text()).toContain('2027-01-01 00:00:00');
    expect(view.text()).not.toContain('2027-01-01T00:00:00+08:00');
    expect(view.text()).toContain('hcm.personal.note');
    expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  });

  // 名称缺省时数据层保留稳定标识，普通展示不串人且给出实际行数。
  it('名称缺省保留数据层稳定映射，普通页提示待核对', async () => {
    const data = {
      items: [
        scopeRow({ itemName: '', objectName: '', roleName: '', until: '' }),
      ],
    };
    mine.mutateAsync.mockResolvedValue(data);
    const view = mountScopes();
    await settle();

    expect(data.items[0]?.roleId).toBe('9007199254740993');
    expect(data.items[0]?.itemId).toBe('payroll-read');
    expect(data.items[0]?.objectId).toBe('store-001');
    expect(view.text()).toContain('hcm.personal.pending');
    expect(view.text()).not.toContain('9007199254740993');
    expect(view.text()).not.toContain('payroll-read');
    expect(view.text()).not.toContain('store-001');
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

  // 与生产入口使用同一个注册函数，避免测试替身补齐缺失的空态组件。
  it.each([{ items: [], total: '0' }, {}])(
    '生产注册下同账零行展示空态正文 %#',
    async (data) => {
      mine.mutateAsync.mockResolvedValue({
        ...data,
        context: scopeContext('2026-12-18T00:00:00Z'),
      });
      const view = track(
        mount(PersonalScopes, {
          global: { plugins: [registerGlobComp] },
          props: { bookId: '1', timeZone: 'Asia/Shanghai' },
        }),
      );
      await settle();

      expect(view.get('[data-personal="count"] span').text()).toBe('0');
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
    mockExpiryTime();
    vi.setSystemTime(new Date('2026-12-18T00:00:00Z'));
    mine.mutateAsync
      .mockResolvedValueOnce({
        context: {
          bookId: '1',
          timeZone: 'Asia/Shanghai',
          evaluatedAt: '2026-12-18T00:00:00Z',
        },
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
      context: {
        bookId: '1',
        timeZone: 'Asia/Shanghai',
        evaluatedAt: '2026-12-18T00:00:00Z',
      },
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

/** 构造同一账套不同服务端判定时刻。 */
function scopeContext(evaluatedAt: string) {
  return { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt };
}

it('设备时间偏差不改变服务端相对到期，计时中修改时钟会保守重核', async () => {
  mockExpiryTime();
  vi.setSystemTime(new Date('2026-12-18T05:00:00Z'));
  mine.mutateAsync
    .mockResolvedValueOnce({
      context: scopeContext('2026-12-18T00:00:00Z'),
      items: [scopeRow({ until: '2026-12-18T00:01:00Z' })],
      total: '1',
    })
    .mockResolvedValueOnce({
      context: scopeContext('2026-12-18T00:01:00Z'),
      items: [],
      total: '0',
    });
  const view = mountScopes();
  await settle();
  await vi.advanceTimersByTimeAsync(59_999);
  expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1);
  await settle();
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  expect(view.emitted('expiry')?.[0]?.[0]).toMatchObject({ bookId: '1' });
});

it('到点先清旧行并发非敏感事件，再读取最新范围', async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-12-18T00:00:00Z'));
  mine.mutateAsync
    .mockResolvedValueOnce({
      context: scopeContext('2026-12-18T00:00:00Z'),
      items: [scopeRow({ until: '2026-12-18T00:01:00Z' })],
      total: '1',
    })
    .mockReturnValueOnce(new Promise(() => {}));
  const view = mountScopes();
  await settle();
  await vi.advanceTimersByTimeAsync(60_000);
  expect(view.findAll('[data-personal="row"]')).toHaveLength(0);
  expect(view.emitted('expiry')?.[0]?.[0]).toEqual({
    bookId: '1',
    generation: 1,
  });
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
});

it('矛盾的有效期限清场并自动重核一次，持续矛盾进入可重试失败态', async () => {
  const invalid = {
    context: scopeContext('2026-12-18T00:01:00Z'),
    items: [scopeRow({ until: '2026-12-18T00:01:00Z' })],
    total: '1',
  };
  mine.mutateAsync
    .mockResolvedValueOnce(invalid)
    .mockResolvedValueOnce(invalid);
  const view = mountScopes();
  await settle();
  await settle();
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  expect(view.findAll('[data-personal="row"]')).toHaveLength(0);
  expect(view.emitted('expiry')).toHaveLength(2);
  expect(view.text()).toContain('hcm.personal.failed');
});

it('15:59:59、16:00、18:00、20:00 分别保留独立来源', async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-12-18T00:00:00Z'));
  const direct = scopeRow({
    roleId: '0',
    roleName: '个人直接授权',
    until: '2026-12-31T08:00:00Z',
  });
  const role = scopeRow({
    objectId: 'store-002',
    objectName: '角色门店',
    until: '2026-12-31T12:00:00Z',
  });
  mine.mutateAsync
    .mockResolvedValueOnce({
      context: scopeContext('2026-12-31T07:00:00Z'),
      items: [direct, role],
      total: '2',
    })
    .mockResolvedValueOnce({
      context: scopeContext('2026-12-31T08:00:00Z'),
      items: [role],
      total: '1',
    })
    .mockResolvedValueOnce({
      context: scopeContext('2026-12-31T12:00:00Z'),
      items: [],
      total: '0',
    });
  const view = mountScopes();
  await settle();
  await vi.advanceTimersByTimeAsync(3_599_000);
  expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  await view.get('[data-testid=personal-expand]').trigger('click');
  expect(view.findAll('[data-personal="row"]')).toHaveLength(2);
  await vi.advanceTimersByTimeAsync(1000);
  await settle();
  expect(view.text()).not.toContain('个人直接授权');
  expect(view.text()).toContain('角色门店');
  await vi.advanceTimersByTimeAsync(7_200_000);
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  expect(view.text()).toContain('角色门店');
  await vi.advanceTimersByTimeAsync(7_200_000);
  await settle();
  expect(view.findAll('[data-personal="row"]')).toHaveLength(0);
  expect(mine.mutateAsync).toHaveBeenCalledTimes(3);
});

// 以相同业务对象对照仅直授或另有角色的服务端响应，四时点分别回读。
it.each([true, false])('四时点不互借期限，存在独立角色 %s', async (dual) => {
  const direct = scopeRow({
    roleId: '0',
    roleName: '个人直接授权',
    until: '2026-12-31T08:00:00Z',
  });
  const role = scopeRow({ until: '2026-12-31T12:00:00Z' });
  const remaining = dual ? [role] : [];
  for (const at of ['07:59:59', '08:00:00', '10:00:00', '12:00:00']) {
    // 16 点至 20 点只剩独立角色，20 点后两组都清空。
    const roles = at === '12:00:00' ? [] : remaining;
    const items = at === '07:59:59' ? [direct, ...roles] : roles;
    mine.mutateAsync.mockResolvedValueOnce({
      context: scopeContext(`2026-12-31T${at}Z`),
      items,
      total: String(items.length),
    });
    const view = mountScopes();
    await settle();
    expect(view.vm.snapshot).toEqual(items);
    if (items.length > 1)
      await view.get('[data-testid=personal-expand]').trigger('click');
    expect(view.text().includes('16:00:00')).toBe(items.includes(direct));
    expect(view.text().includes('20:00:00')).toBe(items.includes(role));
    expect(view.text()).not.toContain('18:00:00');
    view.unmount();
  }
  expect(mine.mutateAsync).toHaveBeenCalledTimes(4);
});

it('设备回拨不能延后分段计时，恢复可见与焦点同批只查一次', async () => {
  mockExpiryTime();
  const context = scopeContext('2026-12-01T00:00:00Z');
  mine.mutateAsync.mockResolvedValue({
    context,
    items: [scopeRow({ until: '2026-12-26T00:00:00Z' })],
  });
  const view = mountScopes();
  await settle();
  vi.setSystemTime(new Date('2000-01-01'));
  await vi.advanceTimersByTimeAsync(2_159_999_999);
  expect(mine.mutateAsync).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1);
  expect(view.emitted('expiry')).toHaveLength(1);
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  document.dispatchEvent(new Event('visibilitychange'));
  window.dispatchEvent(new Event('focus'));
  await settle();
  expect(mine.mutateAsync).toHaveBeenCalledTimes(3);
});

it.each([
  ['2', 'Asia/Shanghai'],
  ['1', 'America/New_York'],
  ['1', 'Bad/Zone'],
  ['1', ''],
])('跨账或时区异常禁止旧范围且只重核一次 %s %s', async (bookId, timeZone) => {
  const context = { ...scopeContext('2026-12-01T00:00:00Z'), bookId, timeZone };
  mine.mutateAsync.mockResolvedValue({ context, items: [scopeRow()] });
  const view = track(
    mount(PersonalScopes, {
      ...mountOptions,
      props: { bookId: '1', timeZone: 'Asia/Shanghai' },
    }),
  );
  await settle();
  await settle();
  expect(view.text()).not.toContain('合成门店甲');
  expect(view.text()).toContain('hcm.personal.timeZone');
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  expect(view.emitted('expiry')?.[0]?.[0]).toEqual({
    bookId: '1',
    generation: 1,
  });
});

it('同对象在不同角色和事项下缺名不借用，并保留原始稳定键', async () => {
  const unknown = scopeRow({
    roleId: '9007199254740994',
    itemId: 'audit',
    objectName: '',
  });
  mine.mutateAsync.mockResolvedValue({
    context: scopeContext('2026-12-01T00:00:00Z'),
    items: [scopeRow(), unknown],
  });
  const view = mountScopes();
  await settle();
  expect(view.vm.snapshot[1]).toEqual(unknown);
  expect(view.findAll('[data-personal="row"]')).toHaveLength(1);
  await view.get('[data-testid=personal-expand]').trigger('click');
  expect(view.findAll('[data-personal="row"]')[1]?.text()).toContain(
    'hcm.personal.pending',
  );
});

// 同一组件接到新账套时，立即作废仍在途的旧查询。
it('切账在途请求不发旧账到期事件，不得覆盖新账', async () => {
  const context = scopeContext('2026-12-01T00:00:00Z');
  let resolveOld!: (value: unknown) => void;
  mine.mutateAsync
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveOld = resolve;
        }),
    )
    .mockResolvedValueOnce({
      context: { ...context, bookId: '2' },
      items: [scopeRow({ objectName: '乙账门店' })],
    });
  const onExpiry = vi.fn();
  const view = track(
    mount(PersonalScopes, {
      ...mountOptions,
      props: { bookId: '1', onExpiry },
    }),
  );
  await view.setProps({ bookId: '2' });
  await settle();
  resolveOld({ context, items: [scopeRow()] });
  await settle();
  expect(mine.mutateAsync).toHaveBeenCalledTimes(2);
  expect(view.text()).toContain('乙账门店');
  expect(view.text()).not.toContain('合成门店甲');
  expect(onExpiry).not.toHaveBeenCalled();
});
