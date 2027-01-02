// 一份授权先说清能做什么、能看谁、到什么时候，缺资料时写明没有记录。
import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import GrantFacts from '../grant-facts.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 按顺序取出每一项的名称和内容。
function rows(props: Record<string, string | undefined>) {
  return mount(GrantFacts, { props })
    .findAll('dl > div')
    .map((row) => [row.get('dt').text(), row.get('dd').text()]);
}

describe('授权三件事', () => {
  it('固定先写能做什么、能看谁、到什么时候', () => {
    expect(rows({ can: '查看排班', who: '一店', until: '2027-02-01' })).toEqual(
      [
        ['osAccess.grant.can', '查看排班'],
        ['osAccess.grant.who', '一店'],
        ['osAccess.grant.until', '2027-02-01'],
      ],
    );
  });

  it('有起点、来源和理由时接在后面，没传就不占一行', () => {
    const list = rows({
      can: '查看排班',
      from: '2027-01-01',
      reason: '代班',
      source: '个人直接授权',
      until: '2027-02-01',
      who: '一店',
    });
    expect(list.map(([name]) => name)).toEqual([
      'osAccess.grant.can',
      'osAccess.grant.who',
      'osAccess.grant.from',
      'osAccess.grant.until',
      'osAccess.grant.source',
      'osAccess.grant.reason',
    ]);
  });

  it('三件事缺资料时写没有记录，不留空也不写横线', () => {
    expect(rows({}).map(([, text]) => text)).toEqual([
      'os.none',
      'os.none',
      'os.none',
    ]);
  });
});
