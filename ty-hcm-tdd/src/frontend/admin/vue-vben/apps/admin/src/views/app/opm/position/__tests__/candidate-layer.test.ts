// 岗位组织候选使用真实 TreeSelect 验证鼠标、键盘、选值和 Esc 分层。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';

import PositionDrawer from '../position-drawer.vue';

vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));

// 每次使用独立挂载点，弹层仍按组件库默认方式进入 body。
function drawer() {
  const host = document.createElement('div');
  document.body.append(host);
  const view = mount(PositionDrawer, {
    attachTo: host,
    props: {
      modelValue: { name: '保留岗位', code: 'KEEP' },
      options: {
        org: [{ id: 1, name: '合成组织', status: 'ON' }],
        permission: [],
        position: [],
        role: [],
        user: [],
      },
    },
  });
  return { host, view };
}

afterEach(() => {
  document.body.innerHTML = '';
});

describe('01-04 岗位真实候选', () => {
  it.each(['mouse', 'keyboard'] as const)(
    '%s 展开、选择、取消和 Esc 不丢稿',
    async (mode) => {
      const { host, view } = drawer();
      const input = view.get('[data-testid="field-orgUnitId"] input');
      await (mode === 'mouse'
        ? input.trigger('mousedown')
        : input.trigger('keydown', { key: 'ArrowDown', keyCode: 40 }));
      await flushPromises();
      expect(input.attributes('aria-expanded')).toBe('true');
      await vi.waitFor(() =>
        expect(
          document.querySelector('.ant-select-tree-node-content-wrapper'),
        ).toBeTruthy(),
      );
      const option = document.querySelector(
        '.ant-select-tree-node-content-wrapper',
      );
      expect(option?.textContent).toContain('合成组织');
      option?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      await flushPromises();
      expect(view.props('modelValue')?.orgUnitId).toBe(1);
      await input.trigger('mousedown');
      await input.trigger('keydown', { key: 'Escape', keyCode: 27 });
      await flushPromises();
      expect(input.attributes('aria-expanded')).toBe('false');
      expect(view.props('modelValue')).toMatchObject({
        name: '保留岗位',
        code: 'KEEP',
        orgUnitId: 1,
      });
      view.unmount();
      host.remove();
    },
  );
});
