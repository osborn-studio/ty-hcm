// 规则维护与原单列表使用相同业务标签，组织页业务也可配置审批路径。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import WorkRules from '../work-rules.vue';
import { workChoice, workRules } from './fixtures';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

// 适用组织下拉完整显示五种既有组织事项。
it('规则维护下拉显示原业务及三种新业务名称', () => {
  const page = mount(WorkRules, {
    props: {
      rules: workRules({
        guard: '8',
        scopes: ['CREATE', 'MOVE', 'UPDATE', 'DISABLE', 'MERGE'].map(
          (business) =>
            workChoice({
              business,
              id: `scope-${business}`,
              name: '滨江店',
            }),
        ),
      }),
    },
  });
  const options = page
    .get('[data-testid="rule-scope"]')
    .findAll('option')
    .map((option) => option.text());
  for (const business of ['CREATE', 'MOVE', 'UPDATE', 'DISABLE', 'MERGE']) {
    expect(options.some((text) => text.includes(business))).toBe(true);
  }
  page.unmount();
});
