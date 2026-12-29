// 图42、44挂载真实办理页，核对保存、送审与失败保留输入。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import Editor from './editor.vue';

// 使用实际命令工具，仅替换外部访问。
const calls = vi.hoisted(() => ({
  save: vi.fn(),
  list: vi.fn(),
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../api/composables/personnel-command')),
  ...(await import('../../../api/composables/personnel')),
  usePersonnel: () => ({
    move: { CreatePersonnelMove: calls.save, ListPersonnelMoves: calls.list },
  }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot/></main>' },
}));
vi.mock('ant-design-vue', () => ({
  Alert: { props: ['message'], template: '<p>{{message}}</p>' },
  DatePicker: { template: '<i/>' },
  notification: { success: vi.fn() },
}));
vi.mock('../personnel/shared', () => ({
  PersonnelState: { template: '<section><slot/></section>' },
  PersonnelTag: { template: '<i/>' },
  PersonnelCompare: { template: '<i/>' },
}));
vi.mock('./checks.vue', () => ({ default: { template: '<i/>' } }));
vi.mock('./action.vue', () => ({ default: { template: '<p>review</p>' } }));

// 选择器发出后台已允许的转正动作。
vi.mock('./employee.vue', () => ({
  default: {
    mounted(this: { $emit: (key: string, ...values: unknown[]) => void }) {
      this.$emit(
        'select',
        {
          employmentNo: 'e',
          employmentVersion: '1',
          actions: ['regularize'],
          actionObjects: { regularize: 'a' },
        },
        '2026-12-20',
      );
      this.$emit('update:kind', 'PROBATION');
      this.$emit('update:date', '2027-01-01');
    },
    template: '<span/>',
  },
}));
vi.mock('./fields.vue', () => ({
  default: {
    props: ['modelValue'],
    template: '<textarea v-model="modelValue.reason"/>',
  },
}));

// 用实际输入事件写入原因。
function createEditor() {
  const app = createApp(Editor);
  for (const tag of [
    'a-card',
    'a-divider',
    'a-space',
    'a-popconfirm',
    'a-button',
  ])
    app.component(tag, {
      template:
        tag === 'a-button' ? '<button><slot/></button>' : '<div><slot/></div>',
    });
  return app;
}

// 挂载编辑页并触发真实输入。
async function mount() {
  const app = createEditor();
  const host = document.createElement('div');
  app.mount(host);
  await nextTick();
  const reason = host.querySelector('textarea');
  if (!reason) throw new Error('未显示原因输入框');
  reason.value = '合成转正说明';
  reason.dispatchEvent(new Event('input'));
  await nextTick();
  const click = (name: string) =>
    [...host.querySelectorAll('button')]
      .find((el) => el.textContent?.endsWith(name))
      ?.click();
  return { app, host, click };
}

// 保存后按钮必须来自新列表，不能用回执推测。
it('先存草稿可继续送审，不重复建单', async () => {
  const row = {
    caseId: '1',
    revisionNo: '1',
    revisionId: '11',
    version: '2',
    generation: '0',
    actions: ['SUBMIT'],
  };
  calls.save.mockResolvedValueOnce({ ...row, state: 'DRAFT', generation: 0 });
  calls.list.mockResolvedValue({ items: [row] });
  const { host, click, app } = await mount();
  click('.save');
  await vi.waitFor(() => expect(calls.list).toHaveBeenCalled());
  expect(host.textContent).toContain('personnelMove.SUBMIT');
  click('.SUBMIT');
  await vi.waitFor(() => expect(host.textContent).toContain('review'));
  expect(calls.save).toHaveBeenCalledOnce();
  app.unmount();
});

// 网络未知不能把原稿丢掉，点击查证不再创建。
it('结果未明时原因仍在，只读最新列表', async () => {
  calls.save.mockReset().mockRejectedValueOnce(new Error('network'));
  calls.list.mockClear();
  const { host, click, app } = await mount();
  click('.save');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMove.QUERY'),
  );
  expect(host.querySelector('textarea')?.value).toBe('合成转正说明');
  click('.QUERY');
  await vi.waitFor(() => expect(calls.list).toHaveBeenCalledOnce());
  expect(calls.save).toHaveBeenCalledOnce();
  app.unmount();
});
