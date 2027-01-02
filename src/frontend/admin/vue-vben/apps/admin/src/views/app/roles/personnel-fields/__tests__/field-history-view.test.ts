// 修改记录按一次保存一条排成时间线，空、失败、没权限说法不同。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import HistoryView from '../field-history.vue';

const api = vi.hoisted(() => ({ FieldHistory: vi.fn() }));
vi.mock('@vben/locales', () => ({
  $t: (key: string, data?: Record<string, unknown>) =>
    data ? `${key} ${Object.values(data).join('|')}` : key,
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel')),
  personnelPaging: (paging: object) => paging,
  usePersonnel: () => ({ fields: api }),
}));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelQuery: { template: '<form />' },
}));

const record = {
  commandId: 'one',
  changedAt: '2026-12-28T10:05:00+08:00',
  memberId: 7,
  memberName: '合成负责人',
  reason: '核对需要',
  mode: 'INDEPENDENT',
  differences: [
    { duty: 'operator', field: 'name', before: 'read', after: 'write' },
    { duty: 'operator', field: 'phone', before: 'none', after: 'read' },
  ],
};
async function open() {
  const view = mount(HistoryView, {
    props: {
      duties: [],
      fields: [],
      scope: { companyKey: 'company' },
      scopeName: '合成公司',
    },
    global: {
      stubs: {
        APagination: {
          emits: ['change'],
          props: ['current', 'total'],
          template:
            '<button data-testid="history-pages" @click="$emit(\'change\', 2)">{{ total }}</button>',
        },
      },
    },
  });
  await flushPromises();
  return view;
}
beforeEach(() => vi.resetAllMocks());

it('一次保存只占一条，里面写清时间、修改人、每一处变化和原因', async () => {
  api.FieldHistory.mockResolvedValue({ items: [record], total: '1' });
  const view = await open();
  expect(view.find('table').exists()).toBe(false);
  const items = view.findAll('ol > li');
  expect(items).toHaveLength(1);
  const text = items[0]?.text() ?? '';
  expect(text).toContain('2026-12-28 10:05');
  expect(text).toContain('osAccess.fields.changedBy 2|合成负责人');
  expect(text).toContain('合成公司');
  expect(text).toContain('核对需要');
  expect(items[0]?.findAll('ul > li')).toHaveLength(2);
});

it('没有修改人和逐项变化时说明白，不留空', async () => {
  api.FieldHistory.mockResolvedValue({
    items: [{ ...record, memberName: '', reason: '', differences: [] }],
    total: '1',
  });
  const view = await open();
  const text = view.get('ol > li').text();
  expect(text).toContain('os.none');
  expect(text).toContain('osAccess.fields.modeOnly');
});

it('空、读取失败和没权限是三种说法，失败可以重新读取', async () => {
  api.FieldHistory.mockResolvedValueOnce({ items: [], total: '0' });
  const empty = await open();
  expect(empty.text()).toContain('personnelFields.empty');
  api.FieldHistory.mockRejectedValueOnce({ code: 403 });
  const denied = await open();
  expect(denied.text()).toContain('os.state.denied');
  api.FieldHistory.mockRejectedValueOnce({ code: 503 });
  const failed = await open();
  expect(failed.get('[role="alert"]').text()).toContain('os.state.failed');
  // 失败时不写总数，免得看成没有记录。
  expect(failed.text()).not.toContain('personnelFields.total');
  api.FieldHistory.mockResolvedValueOnce({ items: [record], total: '1' });
  await failed.get('button').trigger('click');
  await flushPromises();
  expect(failed.findAll('ol > li')).toHaveLength(1);
});

it('超过一页才出现翻页，翻页按页码重新读取', async () => {
  api.FieldHistory.mockResolvedValue({ items: [record], total: '1' });
  const single = await open();
  expect(single.find('[data-testid="history-pages"]').exists()).toBe(false);
  api.FieldHistory.mockResolvedValue({ items: [record], total: '21' });
  const view = await open();
  await view.get('[data-testid="history-pages"]').trigger('click');
  await flushPromises();
  expect(api.FieldHistory.mock.lastCall?.[0]).toMatchObject({ page: 2 });
});
