import { reactive } from 'vue';

// 新开账套：先填写再核对，核对页写全核准内容和不能撤回。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import Booking from '../booking.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

const approval = {
  approvalId: 'a',
  orgName: '合成组织',
  adminName: '合成管理员',
  from: '2027-01-01T00:00:00Z',
  until: '2027-12-31T00:00:00Z',
  purpose: 'BRAND',
  includeChildren: true,
};
// 核对前后只有待确认请求不同。
function open() {
  const session = reactive<Record<string, any>>({
    busy: false,
    cancel: vi.fn(() => (session.review = undefined)),
    confirm: vi.fn(),
    issue: '',
    openings: [approval],
    prepare: vi.fn((form: Record<string, string>) => {
      session.review = { ...form };
      return true;
    }),
    review: undefined,
  });
  const view = mount(Booking, {
    props: { session: session as never },
    global: {
      stubs: {
        ASelect: {
          emits: ['update:value'],
          template:
            '<button data-testid="choose" type="button" @click="$emit(\'update:value\', \'a\')" />',
        },
      },
    },
  });
  return { session, view };
}
// 填完并进入核对。
async function review() {
  const { session, view } = open();
  await view.get('[data-testid="book-open"]').trigger('click');
  await view.get('[data-testid="choose"]').trigger('click');
  await view.get('input[data-testid="book-code"]').setValue('A_01');
  await view.get('input[data-testid="book-name"]').setValue('东方');
  await view.get('[data-testid="book-prepare"]').trigger('click');
  return { session, view };
}

it('先说清是做什么，点开后才出现表单', async () => {
  const { view } = open();
  expect(view.text()).toContain('osAccess.books.openHint');
  expect(view.find('form').exists()).toBe(false);
  await view.get('[data-testid="book-open"]').trigger('click');
  expect(view.find('form').exists()).toBe(true);
});

it('核对页写全名称、编码、组织、管理员、期限，并说明不能撤回', async () => {
  const { session, view } = await review();
  const text = view.get('[data-testid="book-review"]').text();
  expect(text).toContain('东方');
  expect(text).toContain('A_01');
  const terms = view.get('[data-testid="book-terms"]').text();
  for (const part of ['合成组织', '合成管理员']) expect(terms).toContain(part);
  // 期限写当地时间，原始时刻留在标签里，不把 T 和 Z 写给人看。
  const times = view.findAll('[data-testid="book-terms"] time');
  expect(times.map((time) => time.attributes('datetime'))).toEqual([
    approval.from,
    approval.until,
  ]);
  expect(terms).not.toMatch(/\dT\d/u);
  expect(view.text()).toContain('osAccess.books.final');
  expect(view.findAll('.ant-btn-primary')).toHaveLength(1);
  await view.get('[data-testid="book-confirm"]').trigger('click');
  expect(session.confirm).toHaveBeenCalledTimes(1);
});

it('开账没有成功时原因写在核对页里', async () => {
  const { session, view } = await review();
  session.issue = 'openFailure';
  await view.vm.$nextTick();
  expect(view.get('[data-testid="book-error"]').text()).toContain(
    'openFailure',
  );
});

it('返回修改保留填过的内容', async () => {
  const { view } = await review();
  await view.get('[data-testid="book-back"]').trigger('click');
  const code = view.get('input[data-testid="book-code"]');
  expect((code.element as HTMLInputElement).value).toBe('A_01');
});
