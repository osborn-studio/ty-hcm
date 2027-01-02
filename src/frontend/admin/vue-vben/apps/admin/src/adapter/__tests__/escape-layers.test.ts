// 用真实的日期框、下拉框和弹窗核对：Esc 一次只收一层。
import type { App, Component } from 'vue';
import { createApp, h, nextTick, shallowRef } from 'vue';

import { useVbenModal } from '@vben/common-ui';

import { DatePicker, Select } from 'ant-design-vue';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import EntryAnswer from '#/views/app/my-entry/entry-answer.vue';

import { initComponentAdapter } from '../component';

// 只读取弹窗自己的开关状态。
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
// 单测环境解析不了图标文件，这里用不到图标。
vi.mock('../../../../../packages/icons/src/svg/load', () => ({}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
// 资料核对区会带上传输层，这里只看弹窗和下拉。
vi.mock('#/views/app/my-entry/entry-review.vue', () => ({
  default: { template: '<div/>' },
}));
vi.mock('#/views/app/my-entry/shared', () => ({
  entryFields: () => [{ key: 'phone' }],
  entryLabel: (key: string) => key,
  entryMaterials: () => [],
}));

let app: App | undefined; // 本条用例的页面

// 每条用例各自挂一份页面。
function show(content: Component) {
  const host = document.createElement('div');
  document.body.append(host);
  app = createApp(content);
  app.component('ASelect', Select);
  app.component('AButton', { template: '<button><slot /></button>' });
  app.mount(host);
}

// 组件库仍按旧的键码认 Esc。
async function escape(target: Element) {
  const event = new KeyboardEvent('keydown', {
    bubbles: true,
    cancelable: true,
    key: 'Escape',
  });
  Object.defineProperties(event, {
    keyCode: { value: 27 },
    which: { value: 27 },
  });
  target.dispatchEvent(event);
  await nextTick();
}

// 等到控件真正画出来再操作。
async function found(selector: string) {
  return vi.waitFor(() => {
    const element = document.querySelector<HTMLElement>(selector);
    if (!element) throw new Error(`没有找到 ${selector}`);
    return element;
  });
}

// 和正式启动一样装上组件适配。
beforeAll(initComponentAdapter);

afterEach(() => {
  app?.unmount();
  document.body.innerHTML = '';
});

describe('真实控件的 Esc', () => {
  it('弹窗里的日期框先收日历，弹窗留着，再按才关', async () => {
    let api: { open: () => void; store: Store } | undefined;
    show({
      setup() {
        const [Layer, layer] = useVbenModal();
        api = layer;
        return () => h(Layer, { title: '改期' }, () => h(DatePicker));
      },
    });
    if (!api) throw new Error('弹窗没有建好');
    api.open();
    const input = await found('.ant-picker input');
    input.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    await found('.ant-picker-dropdown');
    await escape(input);
    expect(api?.store.state.isOpen).toBe(true);
    await vi.waitFor(async () => {
      await escape(input);
      expect(api?.store.state.isOpen).toBe(false);
    });
  });

  it('本人核对窗里的下拉先收候选，窗口留着，再按才关', async () => {
    const close = vi.fn();
    show({
      render: () =>
        h(EntryAnswer, {
          actions: ['CONFIRM', 'DISPUTE'],
          answer: () => true,
          busy: false,
          data: { allowed: [], values: {} },
          'onUpdate:open': close,
          open: true,
        }),
    });
    const input = await found('[role="combobox"]');
    const box = await found('.ant-select-selector');
    box.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    await vi.waitFor(() =>
      expect(input.getAttribute('aria-expanded')).toBe('true'),
    );
    await escape(input);
    await vi.waitFor(() =>
      expect(input.getAttribute('aria-expanded')).toBe('false'),
    );
    expect(close).not.toHaveBeenCalled();
    await escape(input);
    expect(close).toHaveBeenCalledWith(false);
  });
});
