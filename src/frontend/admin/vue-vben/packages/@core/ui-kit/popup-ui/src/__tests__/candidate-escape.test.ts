// 弹窗和抽屉里展开候选时，Esc 先收候选，再按一次才关这一层。
import type { Component } from 'vue';
import {
  createApp,
  defineComponent,
  h,
  nextTick,
  ref,
  shallowRef,
  Teleport,
} from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

import { useVbenDrawer } from '../drawer';
import { useVbenModal } from '../modal';

// 只读取浮层自己的开关状态。
interface Store {
  state: { isOpen?: boolean };
  subscribe: (run: () => void) => unknown;
}

// 单测里状态库会带进另一份 Vue，开关不会触发重画，这里改用同一份。
vi.mock('@vben-core/shared/store', async (original) => ({
  ...(await original<object>()),
  useStore: (store: Store) => {
    const state = shallowRef(store.state);
    store.subscribe(() => (state.value = store.state));
    return state;
  },
}));

// 与组件库的选择器一致，自己在按键时收起候选，不拦截事件。
const Picker = defineComponent(() => {
  const open = ref(true);
  // 先收起再把事件交给外层。
  const keydown = (event: KeyboardEvent) => {
    if (event.key === 'Escape') open.value = false;
  };
  return () =>
    h('input', {
      'aria-expanded': String(open.value),
      onKeydown: keydown,
      role: 'combobox',
    });
});

// 与组件库的日期框一致：输入框不标明是否展开，日历挂在页面最外层，收起后仍留着。
const Calendar = defineComponent(() => {
  const open = ref(true);
  // 先收起再把事件交给外层。
  const keydown = (event: KeyboardEvent) => {
    if (event.key === 'Escape') open.value = false;
  };
  return () => [
    h('div', { class: 'ant-picker' }, [
      h('input', { 'data-testid': 'day', onKeydown: keydown }),
    ]),
    h(Teleport, { to: 'body' }, [
      h('div', {
        class: 'ant-picker-dropdown',
        style: { display: open.value ? '' : 'none' },
      }),
    ]),
  ];
});

// 两种浮层使用同一套内容，只替换外壳。
async function mount(kind: string, field: Component = Picker) {
  const host = document.createElement('div');
  document.body.append(host);
  let api: { open: () => void; store: Store } | undefined;
  const app = createApp({
    setup() {
      const [Layer, layer] = kind === '弹窗' ? useVbenModal() : useVbenDrawer();
      api = layer;
      return () => h(Layer, { title: '接手' }, () => [h(field), h('textarea')]);
    },
  });
  app.mount(host);
  if (!api) throw new Error('浮层没有建好');
  api.open();
  // 内容挂到页面后再按键。
  await vi.waitFor(() =>
    expect(document.querySelector('textarea')).not.toBeNull(),
  );
  return { api, app };
}

// 按真实事件路径从当前控件冒泡到窗口。
async function escape(selector: string) {
  document.querySelector(selector)?.dispatchEvent(
    new KeyboardEvent('keydown', {
      bubbles: true,
      cancelable: true,
      key: 'Escape',
    }),
  );
  await nextTick();
}

// 浮层是否仍打开以状态为准，不受离场动画影响。
function opened(api: { store: Store }) {
  return !!api.store.state.isOpen;
}

afterEach(() => {
  document.body.innerHTML = '';
});

describe('候选展开时的 Esc', () => {
  it.each(['弹窗', '抽屉'])('%s 先收候选，再按才关闭', async (kind) => {
    const { api, app } = await mount(kind);
    expect(opened(api)).toBe(true);
    await escape('[role="combobox"]');
    expect(
      document
        .querySelector('[role="combobox"]')
        ?.getAttribute('aria-expanded'),
    ).toBe('false');
    expect(opened(api)).toBe(true);
    await escape('[role="combobox"]');
    expect(opened(api)).toBe(false);
    app.unmount();
  });

  it.each(['弹窗', '抽屉'])('%s 焦点在其他控件时照常关闭', async (kind) => {
    const { api, app } = await mount(kind);
    await escape('textarea');
    expect(opened(api)).toBe(false);
    app.unmount();
  });

  it.each(['弹窗', '抽屉'])('%s 先收日历，再按才关闭', async (kind) => {
    const { api, app } = await mount(kind, Calendar);
    await escape('[data-testid="day"]');
    expect(opened(api)).toBe(true);
    await escape('[data-testid="day"]');
    expect(opened(api)).toBe(false);
    app.unmount();
  });

  // 收起的动画还没放完时，日历已经算收起。
  it('日历正在收起时再按就关闭', async () => {
    const { api, app } = await mount('弹窗', Calendar);
    document
      .querySelector('.ant-picker-dropdown')
      ?.classList.add('ant-slide-up-leave-active');
    await escape('[data-testid="day"]');
    expect(opened(api)).toBe(false);
    app.unmount();
  });
});
