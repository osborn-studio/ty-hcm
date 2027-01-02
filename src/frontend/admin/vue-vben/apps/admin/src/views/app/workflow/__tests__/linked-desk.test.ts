// 从组织页的链接进来时，清单读到以后直接打开那张单，只打开一次。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { holdCase, takeCase } from '#/stores/linked-case';

import WorkflowDesk from '../workflow-desk.vue';

const api = vi.hoisted(() => ({
  WorkflowDesk: vi.fn(),
  WorkflowDetail: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseWorkflow: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
const desk = { bookId: '1', items: [], pending: '0', total: '0' }; // 读到的清单
const detail = {
  form: { organization: { name: '虚构门店', reason: '开立分部' } },
  item: {
    business: 'CREATE',
    caseId: '7',
    state: 'PENDING',
    title: '虚构变更',
  },
};

beforeEach(() => {
  vi.resetAllMocks();
  takeCase('org');
  api.WorkflowDesk.mockResolvedValue(desk);
  api.WorkflowDetail.mockResolvedValue(detail);
});

/** 打开一次流程待办并等读完。 */
async function open() {
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  return page;
}

it('带了单据号就打开那张单，返回和重读都不再打开', async () => {
  holdCase('7', 'org');
  const page = await open();
  expect(api.WorkflowDetail).toHaveBeenCalledTimes(1);
  expect(api.WorkflowDetail.mock.calls[0]?.[0]).toMatchObject({ caseId: '7' });
  expect(page.text()).toContain('开立分部');
  await page.get('[data-testid="work-close"]').trigger('click');
  window.dispatchEvent(new Event('focus'));
  await flushPromises();
  expect(api.WorkflowDetail).toHaveBeenCalledTimes(1);
  expect(page.text()).not.toContain('开立分部');
  page.unmount();
});

it('没有带号或号不是数字时只看清单', async () => {
  for (const id of [undefined, '', '7 or 1', '-1']) {
    holdCase(id, 'org');
    const page = await open();
    expect(api.WorkflowDetail).not.toHaveBeenCalled();
    page.unmount();
  }
});

it('人事单据的号不会拿来查组织变更', async () => {
  holdCase('9');
  const page = await open();
  expect(api.WorkflowDetail).not.toHaveBeenCalled();
  expect(takeCase()).toBe('9');
  page.unmount();
});

it('单据已经不能看时按原规则上报，不显示内容', async () => {
  api.WorkflowDetail.mockRejectedValue({ code: 403 });
  holdCase('7', 'org');
  const page = await open();
  expect(page.emitted('lost')).toEqual([['lost', '7']]);
  expect(page.text()).not.toContain('开立分部');
  page.unmount();
});

it('清单没有读到时不去查单据', async () => {
  api.WorkflowDesk.mockRejectedValue({ code: 500 });
  holdCase('7', 'org');
  const page = await open();
  expect(api.WorkflowDetail).not.toHaveBeenCalled();
  page.unmount();
});
