// 抽屉交互只按当前活动层退出，并保留合法草稿与键盘焦点。
import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import DrawerDiscard from '../drawer-discard.vue';
import {
  closeCandidate,
  closeDecision,
  draftChanged,
  focusFirst,
  restoreFocus,
  trapFocus,
} from '../drawer-layer';

// 确认框的文字改从语言文件取，这里只核对焦点和按键。
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));

// 测试 DOM 必须存在，缺失时直接报告选择器错误。
function element(selector: string) {
  const value = document.querySelector<HTMLElement>(selector);
  if (!value) throw new Error(`缺少测试元素 ${selector}`);
  return value;
}

describe('01-04 抽屉活动层', () => {
  it('以打开后的完整初值为基准识别草稿，保留显式零值和 false', () => {
    expect(draftChanged({ count: 0 }, { count: 0 })).toBe(false);
    expect(draftChanged({ count: 0 }, { count: 1 })).toBe(true);
    expect(draftChanged({ clear: false }, { clear: true })).toBe(true);
    expect(
      draftChanged({ rule: { ids: [1] } }, { rule: { ids: [1, 2] } }),
    ).toBe(true);
  });

  it.each([
    [{ busy: true, candidate: true, confirming: true, dirty: true }, 'blocked'],
    [
      { busy: false, candidate: true, confirming: false, dirty: true },
      'candidate',
    ],
    [
      { busy: false, candidate: false, confirming: true, dirty: true },
      'continue',
    ],
    [
      { busy: false, candidate: false, confirming: false, dirty: true },
      'confirm',
    ],
    [
      { busy: false, candidate: false, confirming: false, dirty: false },
      'close',
    ],
  ] as const)('关闭状态 %j 对应 %s', (state, expected) => {
    expect(closeDecision(state)).toBe(expected);
  });

  it('tab 与 Shift+Tab 仅在当前层可用控件中循环', () => {
    document.body.innerHTML = `
      <button id="background">背景</button>
      <section id="layer">
        <input id="first" />
        <button id="disabled" disabled>禁用</button>
        <button id="last">最后</button>
      </section>`;
    const layer = element('#layer');
    const first = element('#first');
    const last = element('#last');
    const event = {
      shiftKey: false,
      preventDefault: vi.fn(),
    } as unknown as KeyboardEvent;
    last.focus();
    trapFocus(event, layer);
    expect(document.activeElement).toBe(first);
    expect(event.preventDefault).toHaveBeenCalledOnce();
    first.focus();
    trapFocus(
      { shiftKey: true, preventDefault: vi.fn() } as unknown as KeyboardEvent,
      layer,
    );
    expect(document.activeElement).toBe(last);
  });

  it('打开后聚焦首个可操作控件，候选 Esc 只收候选并回选择器', () => {
    document.body.innerHTML =
      '<div id="layer"><input id="name" /><button>保存</button></div>';
    const layer = element('#layer');
    const name = element('#name');
    focusFirst(layer);
    expect(document.activeElement).toBe(name);
    const close = vi.fn();
    const event = new KeyboardEvent('keydown', {
      key: 'Escape',
      bubbles: true,
    });
    const stopped = vi.spyOn(event, 'stopPropagation');
    expect(closeCandidate(event, true, close, name)).toBe(true);
    expect(close).toHaveBeenCalledWith(false);
    expect(stopped).toHaveBeenCalledOnce();
    expect(document.activeElement).toBe(name);
    expect(closeCandidate(event, false, close, name)).toBe(false);
  });

  it('退出优先回触发按钮，按钮消失时回当前获权区标题', () => {
    document.body.innerHTML = '<h2 id="heading" tabindex="-1">组织管理</h2>';
    const trigger = document.createElement('button');
    const heading = element('#heading');
    document.body.append(trigger);
    restoreFocus(trigger, heading);
    expect(document.activeElement).toBe(trigger);
    trigger.remove();
    restoreFocus(trigger, heading);
    expect(document.activeElement).toBe(heading);
  });
});

// 确认层默认继续，Esc 等价继续且不会触发放弃。
it('有稿确认默认聚焦继续编辑，Esc 恢复原编辑上下文', async () => {
  const view = mount(DrawerDiscard, {
    attachTo: document.body,
    props: { open: true },
  });
  await flushPromises();
  expect(document.activeElement).toBe(
    view.get('[data-testid="drawer-continue"]').element,
  );
  await view.get('[data-testid="drawer-discard"]').trigger('keydown', {
    key: 'Escape',
  });
  expect(view.emitted('continue')).toHaveLength(1);
  expect(view.emitted('discard')).toBeUndefined();
  await view.get('[data-testid="drawer-discard-confirm"]').trigger('click');
  expect(view.emitted('discard')).toHaveLength(1);
  view.unmount();
});

// 暂时隐藏的区域和禁用字段不能抢走首焦点。
it('忽略隐藏祖先和不可交互元素', () => {
  document.body.innerHTML =
    '<section id="root"><div style="display:none"><input></div><input tabindex="-1"><button id="ready">可办理</button></section>';
  focusFirst(element('#root'));
  expect(document.activeElement).toBe(element('#ready'));
});
