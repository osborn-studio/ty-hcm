// 保存前先看改前改后，收回权限单独说明，失败原因不被弹窗盖住。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import PreviewView from '../field-preview.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string, data?: { count?: number }) =>
    data?.count === undefined ? key : `${key}:${data.count}`,
}));

const global = {
  stubs: {
    AModal: {
      props: ['title', 'okButtonProps'],
      template: '<section><h2>{{ title }}</h2><slot /></section>',
    },
  },
};
const preview = {
  mode: 'INDEPENDENT',
  differences: [
    { duty: 'operator', field: 'name', before: 'write', after: 'read' },
    { duty: 'approver', field: 'phone', before: 'none', after: 'read' },
  ],
  affected: [1, 2],
  unchanged: [3],
  eligible: 4,
};
function open(extra = {}) {
  return mount(PreviewView, {
    props: {
      open: true,
      preview: { ...preview, ...extra } as never,
      reason: '',
      scopeName: '合成公司',
    },
    global,
  });
}

it('逐项列出改前改后，并写明其余不变', () => {
  const rows = open().findAll('tbody tr');
  expect(rows).toHaveLength(2);
  expect(rows[0]?.text()).toContain('personnelFields.readWrite');
  expect(rows[0]?.text()).toContain('personnelFields.readOnly');
  expect(open().get('tfoot').text()).toBe('osAccess.fields.keep');
});

it('只统计真正收回的项目，没有收回就不提醒', () => {
  expect(open().text()).toContain('osAccess.fields.revoke:1');
  const grant = open({ differences: preview.differences.slice(1) });
  expect(grant.text()).not.toContain('osAccess.fields.revoke');
});

it('影响人数没有返回时写没有读到，不写成 0', () => {
  expect(open().text()).toContain('personnelFields.impactMembers:4');
  const view = open({ eligible: undefined, affected: undefined });
  expect(view.text()).toContain('osAccess.fields.unread');
  expect(view.text()).not.toContain(':0');
});

it('在办单据受影响和保存失败都在弹窗里写出来', async () => {
  const view = open({ blocked: 3 });
  expect(view.get('[role="alert"]').text()).toContain(
    'personnelFields.blockedTitle',
  );
  await view.setProps({ preview: preview as never, problem: '保存没有成功' });
  expect(view.get('[role="alert"]').text()).toContain('保存没有成功');
});

it('填写原因逐字交给上一层保管', async () => {
  const view = open();
  await view.get('[data-testid="field-reason"]').setValue('核对需要');
  expect(view.emitted('update:reason')?.at(-1)).toEqual(['核对需要']);
});
