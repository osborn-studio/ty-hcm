// 账套名称一直看得见，只有多个账套时才能切换。
import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import BookSwitch from '../book-switch.vue';

const box = vi.hoisted(() => ({
  codes: ['hcm:books:enabled'],
  session: { busy: false, issue: '', items: [] as object[], load: vi.fn() },
  state: { bookId: '1' },
}));
vi.mock('../use-books', () => ({
  useBooks: () => ({
    enabled: true,
    session: { ...box.session, state: box.state },
  }),
}));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ accessCodes: box.codes }),
}));
vi.mock('@vben/locales', () => ({
  useI18n: () => ({ locale: { value: 'zh-CN' }, t: (key: string) => key }),
}));

const first = { id: '1', name: '甲账套' };
const second = { id: '2', name: '乙账套' };
const show = (items: object[]) => {
  box.session.items = items;
  return mount(BookSwitch, { global: { stubs: { Modal: true } } });
};
beforeEach(() => {
  box.codes = ['hcm:books:enabled'];
  box.session.issue = '';
});

it('只有一个账套时看得到名称，没有切换按钮', () => {
  const view = show([first]);
  expect(view.get('[data-testid=book-name]').text()).toBe('甲账套');
  expect(view.find('[data-testid=book-switcher]').exists()).toBe(false);
});

it('有两个账套时按钮写当前名称和切换', () => {
  const view = show([first, second]);
  expect(view.get('[data-testid=book-switcher]').text()).toContain('甲账套');
  expect(view.get('[data-testid=book-switcher]').text()).toContain('switch');
});

it('没读到时说明要刷新，不显示空白名称', async () => {
  box.session.issue = 'loadFailure';
  const view = show([]);
  await view.get('button').trigger('click');
  expect(box.session.load).toHaveBeenCalled();
});

it('待选账套时顶栏不显示，由选账页办理', () => {
  box.codes = ['hcm:books:enabled', 'hcm:books:required'];
  expect(show([first]).text()).toBe('');
});
