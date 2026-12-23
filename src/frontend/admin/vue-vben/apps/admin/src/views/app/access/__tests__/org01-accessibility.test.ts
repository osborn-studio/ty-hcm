// 01-07 覆盖名称键盘读取、正确行操作和授权输入的码点与焦点边界。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import DirectoryGrid from '../../directory/directory-grid.vue';
import DirectEditor from '../direct-editor.vue';

const grid = vi.hoisted(() => ({
  field: 'name',
  rendered: undefined as
    | { value: { id: number; name: string; status: string }[] }
    | undefined,
  rows: [] as { id: number; name: string; status: string }[],
}));
const api = vi.hoisted(() => ({
  ApplyDirect: vi.fn(),
  PreviewDirect: vi.fn(),
}));

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ locale: 'zh-CN', t: (key: string) => key }),
}));
vi.mock('../../directory/business-actions.vue', () => ({
  default: { template: '<span />' },
}));
vi.mock('#/adapter/vxe-table', async () => {
  const { defineComponent, h } = await import('vue');
  return {
    useVbenVxeGrid: () => [
      defineComponent({
        setup(_, { slots }) {
          return () =>
            h(
              'table',
              (grid.rendered?.value ?? grid.rows).map((row) =>
                h('tr', { key: row.id, 'data-row': row.id }, [
                  h(
                    'td',
                    slots.entry?.({ column: { field: grid.field }, row }),
                  ),
                  h('td', slots.actions?.({ row })),
                ]),
              ),
            );
        },
      }),
      {
        grid: {
          reloadData: vi.fn(async (rows: typeof grid.rows) => {
            if (grid.rendered) grid.rendered.value = rows;
          }),
        },
      },
    ],
  };
});
vi.mock('#/api/client', () => ({
  hcmApiClient: { enterpriseAccess: api },
}));

const panel = {
  userId: 31,
  bookId: '4',
  guardVersion: '9007199254740993',
  revision: 'r7',
  timeZone: 'Asia/Shanghai',
  catalog: {
    bookId: '4',
    items: [
      { id: 'attend', name: '考勤查看', objects: [{ id: '1', name: '甲店' }] },
    ],
  },
} as AccessPanel;

it('长名称可聚焦读取全称，行操作只提交所在行且换页移除旧焦点', async () => {
  const longName = `超长岗位😀${'负责华东区域多门店排班与考勤核对'.repeat(8)}`;
  grid.rows = [
    { id: 11, name: longName, status: 'ON' },
    { id: 22, name: '第二行岗位', status: 'ON' },
  ];
  grid.rendered = ref(grid.rows);
  const host = document.createElement('div');
  document.body.append(host);
  const view = mount(DirectoryGrid, {
    attachTo: host,
    props: {
      bookRole: false,
      business: false,
      definitions: false,
      has: () => true,
      members: false,
      options: { org: [], permission: [], position: [], role: [], user: [] },
      resource: 'position',
      rows: grid.rows,
      writable: true,
    },
  });
  const name = view.get('[data-row="11"] [data-testid="directory-name"]');
  expect(name.text()).toBe(longName);
  expect(name.attributes('tabindex')).toBe('0');
  expect(name.attributes('title')).toBe(longName);
  expect(name.attributes('aria-label')).toBe(longName);
  (name.element as HTMLElement).focus();
  await view.get('[data-row="22"] [data-testid="edit"]').trigger('click');
  expect(view.emitted('edit')?.[0]?.[0]).toMatchObject({ id: 22 });
  grid.rows = grid.rows.slice(-1);
  await view.setProps({ rows: grid.rows });
  await flushPromises();
  expect(view.find('[data-row="11"]').exists()).toBe(false);
  expect(document.activeElement).not.toBe(name.element);
  view.unmount();
  host.remove();
});

it('直授清空报错保留焦点，非 BMP 500 字原预览而 501 字零写', async () => {
  api.PreviewDirect.mockResolvedValue({
    action: 'GRANT',
    affected: '0',
    effect: 'ALLOW',
    until: '2099-01-03T11:00:00Z',
    guardVersion: panel.guardVersion,
    itemName: '考勤查看',
    objectName: '甲店',
    tasks: '0',
  });
  const host = document.createElement('div');
  document.body.append(host);
  const view = mount(DirectEditor, {
    attachTo: host,
    props: { panel, writable: true },
  });
  view
    .get('[data-testid="direct-item"]')
    .getComponent(Select)
    .vm.$emit('update:value', 'attend');
  await view.vm.$nextTick();
  view
    .get('[data-testid="direct-object"]')
    .getComponent(Select)
    .vm.$emit('update:value', '1');
  await view.get('[data-testid="direct-until"]').setValue('2099-01-03T19:00');
  await view.get('[data-testid="direct-date-from"]').setValue('2099-01-01');
  await view.get('[data-testid="direct-date-to"]').setValue('2099-01-03');
  const reason = view.get('[data-testid="direct-reason"]');
  expect(reason.attributes('maxlength')).toBeUndefined();
  // 真实键盘操作从预览按钮触发，错误后回到原多行输入。
  expect(reason.element.tagName).toBe('TEXTAREA');
  await reason.setValue('第一行\n第二行');
  expect((reason.element as HTMLTextAreaElement).value).toBe('第一行\n第二行');
  (reason.element as HTMLElement).focus();
  await reason.setValue('');
  (view.get('[data-testid="direct-preview"]').element as HTMLElement).focus();
  await view.get('[data-testid="direct-preview"]').trigger('click');
  expect(document.activeElement).toBe(reason.element);
  expect(view.get('[data-testid="direct-issue"]').isVisible()).toBe(true);
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  await reason.setValue('😀'.repeat(500));
  await view.get('[data-testid="direct-preview"]').trigger('click');
  await flushPromises();
  expect(api.PreviewDirect).toHaveBeenCalledOnce();
  expect(api.PreviewDirect.mock.calls[0]?.[0].reason).toBe('😀'.repeat(500));
  await view.get('[data-testid="direct-back"]').trigger('click');
  const retryReason = view.get('[data-testid="direct-reason"]');
  (retryReason.element as HTMLElement).focus();
  await retryReason.setValue('😀'.repeat(501));
  await view.get('[data-testid="direct-preview"]').trigger('click');
  expect(document.activeElement).toBe(retryReason.element);
  expect(api.PreviewDirect).toHaveBeenCalledOnce();
  expect(api.ApplyDirect).not.toHaveBeenCalled();
  view.unmount();
  host.remove();
});
