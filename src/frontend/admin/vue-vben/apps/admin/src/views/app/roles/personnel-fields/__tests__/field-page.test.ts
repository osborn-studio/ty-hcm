// 资料权限整页：没读到就不说改了几处，宽屏用表格、手机用清单，冲突时只列不同的项目。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Page from '../index.vue';

const mock = vi.hoisted(() => ({
  ReadFieldMatrix: vi.fn(),
  PreviewFieldMatrix: vi.fn(),
  SaveFieldMatrix: vi.fn(),
  FieldNotices: vi.fn(),
  success: vi.fn(),
  reload: vi.fn(),
  phone: { value: false },
  books: {
    enabled: { value: true },
    session: { issue: '', state: { bookId: '1' } },
  },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, data?: Record<string, unknown>) =>
    data ? `${key} ${Object.values(data).join('|')}` : key,
}));
vi.mock('@vueuse/core', async (source) => {
  const { ref } = await import('vue');
  return {
    ...(await source<object>()),
    useMediaQuery: () => ref(mock.phone.value),
  };
});
vi.mock('ant-design-vue', async (source) => ({
  ...(await source<object>()),
  notification: { success: mock.success },
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel')),
  ...(await import('../../../../../api/composables/personnel-command')),
  usePersonnel: () => ({ fields: mock }),
}));
vi.mock('#/views/app/books/use-books', () => ({
  useBooks: () => ({
    enabled: mock.books.enabled,
    session: { ...mock.books.session, load: mock.reload },
  }),
}));
vi.mock('../field-history.vue', () => ({
  default: { template: '<div data-testid="history" />' },
}));

const catalog = {
  companies: [
    { companyKey: 'c', name: '合成公司', stores: [{ orgId: 8, name: '一店' }] },
  ],
};
const source = {
  mode: 'INDEPENDENT',
  companyVersion: '1',
  data: [
    { duty: 'operator', cells: { name: 'read' } },
    { duty: 'approver', cells: { name: 'read' } },
  ],
  permissions: ['operator', 'approver'].map((duty) => ({
    duty,
    field: 'name',
    editable: true,
    allowed: ['none', 'read', 'write'],
    reason: '',
  })),
};
// 目录和矩阵走同一个接口，按参数区分。
function serve(matrix: () => Promise<unknown> = async () => source) {
  mock.ReadFieldMatrix.mockImplementation((query: { catalogOnly?: boolean }) =>
    query.catalogOnly ? Promise.resolve(catalog) : matrix(),
  );
}
async function open() {
  const view = mount(Page, {
    attachTo: document.body,
    global: {
      stubs: {
        ACheckbox: {
          props: ['disabled'],
          emits: ['change'],
          template:
            '<button :disabled="disabled" @click="$emit(\'change\')"><slot /></button>',
        },
        PreviewView: {
          props: ['problem'],
          emits: ['cancel'],
          template:
            '<aside data-testid="preview">{{ problem }}<button data-testid="back" @click="$emit(\'cancel\')" /></aside>',
        },
        OsConflict: {
          props: ['open', 'rows', 'by'],
          emits: ['later', 'mine', 'theirs'],
          template:
            '<aside v-if="open" data-testid="conflict">{{ JSON.stringify(rows) }}<button data-testid="theirs" @click="$emit(\'theirs\')" /><button data-testid="later" @click="$emit(\'later\')" /></aside>',
        },
      },
    },
  });
  await flushPromises();
  return view;
}
beforeEach(() => {
  vi.resetAllMocks();
  mock.phone.value = false;
  mock.books.session.issue = '';
  mock.books.session.state.bookId = '1';
  mock.FieldNotices.mockResolvedValue({ changedAt: [] });
  serve();
});

it('一页一个标题，读到设置后宽屏只有表格', async () => {
  const view = await open();
  expect(view.findAll('h1')).toHaveLength(1);
  expect(view.get('h1').text()).toContain('合成公司');
  expect(view.find('table').exists()).toBe(true);
  expect(view.findAll('[data-testid="read-operator-name"]')).toHaveLength(1);
  expect(view.text()).toContain('personnelFields.noChanges');
  view.unmount();
});

it('手机上只有清单，没有表格', async () => {
  mock.phone.value = true;
  const view = await open();
  expect(view.find('table').exists()).toBe(false);
  expect(view.findAll('[data-testid="read-operator-name"]')).toHaveLength(1);
  view.unmount();
});

it('正在读取和读取失败都不说改了几处，也不给保存按钮', async () => {
  serve(() => new Promise(() => {}));
  const loading = await open();
  expect(loading.find('[aria-busy="true"]').exists()).toBe(true);
  expect(loading.text()).not.toContain('personnelFields.unsaved');
  expect(loading.find('[data-testid="field-actions"]').exists()).toBe(false);
  loading.unmount();
  serve(() => Promise.reject(Object.assign(new Error('x'), { code: 503 })));
  const failed = await open();
  expect(failed.get('[role="alert"]').text()).toContain('os.state.failed');
  expect(failed.text()).not.toContain('personnelFields.unsaved');
  expect(failed.find('[data-testid="field-actions"]').exists()).toBe(false);
  failed.unmount();
});

it('没权限、没有公司、账套没读到各有各的说法', async () => {
  mock.ReadFieldMatrix.mockRejectedValue({ code: 403 });
  const denied = await open();
  expect(denied.text()).toContain('osAccess.fields.denied');
  denied.unmount();
  mock.ReadFieldMatrix.mockResolvedValue({ companies: [] });
  const empty = await open();
  expect(empty.text()).toContain('osAccess.fields.noCompany');
  empty.unmount();
  mock.books.session.state.bookId = '';
  mock.books.session.issue = 'loadFailure';
  const broken = await open();
  await broken.get('[role="alert"] button').trigger('click');
  expect(mock.reload).toHaveBeenCalledTimes(1);
  broken.unmount();
});

it('改动核对失败写在页面上，草稿还在', async () => {
  mock.PreviewFieldMatrix.mockRejectedValue({ code: 503 });
  const view = await open();
  await view.get('[data-testid="write-operator-name"]').trigger('click');
  expect(view.text()).toContain('personnelFields.unsaved 1');
  await view.get('[data-testid="field-preview"]').trigger('click');
  await flushPromises();
  expect(view.get('[role="alert"]').text()).toContain(
    'personnelFields.previewFailed',
  );
  expect(view.text()).toContain('personnelFields.unsaved 1');
  view.unmount();
});

it('返回修改后，键盘焦点回到核对按钮', async () => {
  mock.PreviewFieldMatrix.mockResolvedValue({ proof: 'p', eligible: 1 });
  const view = await open();
  await view.get('[data-testid="write-operator-name"]').trigger('click');
  await view.get('[data-testid="field-preview"]').trigger('click');
  await flushPromises();
  await view.get('[data-testid="back"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="preview"]').exists()).toBe(false);
  expect(document.activeElement).toBe(
    view.get('[data-testid="field-preview"]').element,
  );
  view.unmount();
});

// 从改一格走到保存被拒。
async function collide() {
  const error = Object.assign(new Error('x'), { code: 409 });
  mock.PreviewFieldMatrix.mockResolvedValue({ ...source, proof: 'p' });
  mock.SaveFieldMatrix.mockRejectedValue(error);
  const view = await open();
  await view.get('[data-testid="write-operator-name"]').trigger('click');
  await view.get('[data-testid="field-preview"]').trigger('click');
  await flushPromises();
  const preview = view.getComponent('[data-testid="preview"]') as never as {
    vm: { $emit: (name: string, value?: string) => void };
  };
  preview.vm.$emit('update:reason', '核对需要');
  return { preview, view };
}

it('两人同时修改时只列不同的项目，选对方的就重新读取', async () => {
  const { preview, view } = await collide();
  const latest = [
    { duty: 'operator', cells: { name: 'none' } },
    { duty: 'approver', cells: { name: 'read' } },
  ];
  serve(async () => ({ ...source, companyVersion: '2', data: latest }));
  preview.vm.$emit('save');
  await flushPromises();
  const rows = JSON.parse(
    view.get('[data-testid="conflict"]').element.firstChild?.textContent ?? '',
  );
  expect(rows).toEqual([
    {
      label: 'personnelFields.duties.operator · personnelFields.fields.name',
      mine: 'personnelFields.readWrite',
      theirs: 'personnelFields.none',
    },
  ]);
  // 每个格子仍然只有一份。
  expect(view.findAll('[data-testid="read-operator-name"]')).toHaveLength(1);
  await view.get('[data-testid="theirs"]').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid="conflict"]').exists()).toBe(false);
  expect(view.text()).toContain('personnelFields.noChanges');
  view.unmount();
});

it('对方的新设置没有读到时不拿旧内容冒充', async () => {
  const { preview, view } = await collide();
  serve(() => Promise.reject(Object.assign(new Error('x'), { code: 503 })));
  preview.vm.$emit('save');
  await flushPromises();
  expect(view.find('[data-testid="conflict"]').exists()).toBe(false);
  expect(view.text()).toContain('osAccess.fields.latestMissing');
  view.unmount();
});

it('保存被拒的原因写进弹窗，不被弹窗盖住', async () => {
  const { preview, view } = await collide();
  mock.SaveFieldMatrix.mockRejectedValue(
    Object.assign(new Error('x'), { code: 400 }),
  );
  preview.vm.$emit('save');
  await flushPromises();
  expect(view.get('[data-testid="preview"]').text()).toContain(
    'personnel.error400',
  );
  view.unmount();
});
