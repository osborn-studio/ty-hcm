// 在组件中验证预览与确认互斥，点击取消不会发出确认。
import { mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import RoleImpact from '../role-impact.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

const impact = {
  guardVersion: '2',
  members: '9007199254740993',
  rules: '3',
  tasks: '1',
};

// 使用真实按钮，验证重复点击保护和界面回传事件。
it('显示完整预览，取消不提交，等待期间不可重复提交', async () => {
  const view = mount(RoleImpact, {
    global: { components: { AButton: Button } },
    props: { action: 'DISABLE', name: '人事专员', impact, pending: false },
  });
  expect(view.text()).toContain('9007199254740993');
  await view.get('[data-action="cancel"]').trigger('click');
  expect(view.emitted('cancel')).toHaveLength(1);
  expect(view.emitted('confirm')).toBeUndefined();

  await view.get('[data-action="confirm"]').trigger('click');
  await view.setProps({ pending: true });
  await view.get('[data-action="confirm"]').trigger('click');
  expect(view.emitted('confirm')).toHaveLength(1);
  view.unmount();
});
