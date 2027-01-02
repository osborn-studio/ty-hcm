// 岗位下拉为空时要说清原因，没选日期和没有岗位是两回事。
import { expect, it, vi } from 'vitest';

import { jobFields } from './issue-schema';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({ personnelLabel: (_: string, key: string) => key }));

// 只看岗位这一格下拉为空时写什么。
function empty(start?: string) {
  const fields = jobFields({
    allowed: ['company', 'start', 'store', 'position'],
    groups: [],
    locked: false,
    posts: [],
    saved: false,
    values: { company: 'a', start, store: 's' },
  });
  const item = fields.find((field) => field.fieldName === 'position');
  const props = item?.componentProps as Record<string, unknown>;
  return props.notFoundContent;
}

it('没选入职日期时提醒先选日期，选了就按组件原来的写法', () => {
  expect(empty()).toBe('personnelEntry.postNeedsStart');
  expect(empty('2027-01-02')).toBeUndefined();
});
