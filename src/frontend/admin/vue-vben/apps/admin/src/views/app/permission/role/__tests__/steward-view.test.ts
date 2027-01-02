// 负责人的增减记录用时间线写，手机上不用横着滚。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import StewardHistory from '../steward-history.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

it('按时间写谁改的、加了谁、去掉谁和原因', () => {
  const view = mount(StewardHistory, {
    props: {
      rows: [
        {
          actorName: '王五',
          added: [{ memberId: 1, name: '李四', store: '一店' }],
          changedAt: '2026-12-01T09:30:00+08:00',
          reason: '交接',
          removed: [],
        },
      ] as never,
    },
  });
  expect(view.find('table').exists()).toBe(false);
  const line = view.get('ol li').text();
  for (const text of ['2026-12-01 09:30', '王五', '李四 · 一店', '交接'])
    expect(line).toContain(text);
  // 没有去掉谁时不列这一行。
  expect(line).not.toContain('personnelFields.stewards.removed');
});

it('缺操作人或原因时写没有记录', () => {
  const view = mount(StewardHistory, { props: { rows: [{}] as never } });
  expect(view.get('ol li').text()).toContain('os.none');
});
