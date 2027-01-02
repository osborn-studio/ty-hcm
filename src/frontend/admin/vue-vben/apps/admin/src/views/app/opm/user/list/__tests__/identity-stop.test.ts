// 停用、解除和换绑会断开登录并终止授权，选中动作后先说清，再填原因。
import type { Intent } from '../editor';

import type { UserEditor } from '#/api/composables/enterprise-users';

import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import { initialIntent } from '../editor';
import IdentityFields from '../identity-fields.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('#/api/composables/hcm-accounts', () => ({
  listHcmAccountPeople: async () => ({ items: [], total: '0' }),
}));

/** 已关联人员、正常使用的账号。 */
function fields(identity: string) {
  const view = {
    account: { id: 5, personKey: 'EMP', status: 'NORMAL' },
    bindings: [{ personKey: 'EMP', boundAt: '2026-01-01T00:00:00Z' }],
  } as unknown as UserEditor;
  const modelValue = { ...initialIntent(), identity } as Intent;
  return mount(IdentityFields, { props: { modelValue, view } });
}

it.each(['DISABLE', 'UNBIND', 'REBIND'])('%s 先说清影响', (action) => {
  const view = fields(action);
  expect(view.get('[data-testid="identity-stop"]').text()).toContain(
    `osOrg.user.stop.${action}`,
  );
  view.unmount();
});

it('没选动作时不提醒，关联历史用时间线列出', () => {
  const view = fields('');
  expect(view.find('[data-testid="identity-stop"]').exists()).toBe(false);
  const history = view.get('[data-testid="user-bindings"]');
  expect(history.findAll('li')).toHaveLength(1);
  expect(history.text()).toContain('EMP');
  expect(history.text()).toContain('ongoing');
  view.unmount();
});
