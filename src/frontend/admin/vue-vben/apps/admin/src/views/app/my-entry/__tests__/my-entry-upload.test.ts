// 每份照片自己上传、自己说明失败原因。一份失败不影响其他几份。
import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import EntryUpload from '../shared/entry-upload.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
// 每次选文件建一个新的传输，重试沿用同一个。
const calls = vi.hoisted(() => ({
  cancel: vi.fn(),
  create: vi.fn(),
  resume: vi.fn(),
}));
vi.mock('#/api', () => ({
  materialUpload: (...args: unknown[]) => {
    calls.create(...args);
    return { cancel: calls.cancel, resume: calls.resume };
  },
  onPersonnelClear: vi.fn(),
  personnelFailure: (error: { code?: number }) => error.code ?? 'network',
  personnelMessage: (error: { code?: number }) => `其他:${error.code}`,
  slowNetwork: (error: { code?: number }) => error.code === 408,
}));

beforeEach(() => vi.resetAllMocks());

// 用原生文件框选择虚构文件。
async function choose(view: ReturnType<typeof render>) {
  const input = view.get<HTMLInputElement>('input[type=file]');
  const file = new File(['虚构内容'], '不显示的文件名.jpg');
  Object.defineProperty(input.element, 'files', {
    configurable: true,
    value: { item: () => file, length: 1, 0: file },
  });
  await input.trigger('change');
  await vi.waitFor(() => expect(calls.resume).toHaveBeenCalled());
  await new Promise((resolve) => setTimeout(resolve));
}

// 按钮使用全局注册名，测试里给一个同名的原生按钮。
function render(props: object = {}) {
  return mount(EntryUpload, {
    attachTo: document.body,
    global: {
      components: {
        'a-button': {
          props: ['loading'],
          template:
            '<button :data-loading="loading || undefined"><slot /></button>',
        },
      },
    },
    props: {
      category: 'BANK_CARD',
      label: '拍照或选文件',
      send: vi.fn(),
      ...props,
    },
  });
}

it('断网后只重试这一份，原文件不用重选，文件名不出现', async () => {
  const view = render();
  calls.resume.mockRejectedValueOnce(new Error('断网'));
  await choose(view);
  expect(view.get('[role=alert]').text()).toBe('osMine.uploadBroken');
  expect(view.text()).toContain('osMine.chooseOther');
  expect(view.text()).not.toContain('不显示的文件名');
  calls.resume.mockResolvedValueOnce({ assetId: '01' });
  await view.get('button').trigger('click');
  await vi.waitFor(() => expect(view.emitted('uploaded')).toHaveLength(1));
  expect(calls.create).toHaveBeenCalledTimes(1);
  expect(view.find('[role=alert]').exists()).toBe(false);
  expect(view.get('button').text()).toBe('拍照或选文件');
  view.unmount();
});

it('网络太慢没传完时说清原因，原文件留着，换个网络接着传', async () => {
  const view = render();
  calls.resume.mockRejectedValueOnce({ code: 408, reason: 'REQUEST_TIMEOUT' });
  await choose(view);
  expect(view.get('[role=alert]').text()).toBe('osMine.uploadSlow');
  expect(view.get('button').text()).toBe('osMine.uploadAgain');
  // 不用重新选文件，也不从头建一次传输。
  calls.resume.mockResolvedValueOnce({ assetId: '01' });
  await view.get('button').trigger('click');
  await vi.waitFor(() => expect(view.emitted('uploaded')).toHaveLength(1));
  expect(calls.create).toHaveBeenCalledTimes(1);
  view.unmount();
});

it.each([
  [400, 'osMine.wrongFile'],
  [413, 'osMine.largeFile'],
])('文件本身不合适（%s）时只能换一份，不重试原文件', async (code, text) => {
  const view = render();
  calls.resume.mockRejectedValueOnce(
    Object.assign(new Error('拒绝'), { code }),
  );
  await choose(view);
  expect(view.get('[role=alert]').text()).toBe(text);
  expect(view.findAll('button')).toHaveLength(1);
  expect(view.get('button').text()).toBe('osMine.chooseOther');
  view.unmount();
});

// 另一份传好后单据换了新版本，失败的这份要能接着传。
it('单据换了新版本后重新传整份，文件仍不用重选', async () => {
  const view = render({ version: '01' });
  calls.resume.mockRejectedValueOnce(new Error('断网'));
  await choose(view);
  await view.setProps({ version: '02' });
  expect(view.get('[role=alert]').text()).toBe('osMine.uploadBroken');
  calls.resume.mockResolvedValueOnce({ assetId: '01' });
  await view.get('button').trigger('click');
  await vi.waitFor(() => expect(view.emitted('uploaded')).toHaveLength(1));
  expect(calls.create).toHaveBeenCalledTimes(2);
  expect(calls.create.mock.calls[1]?.[0]).toBe(calls.create.mock.calls[0]?.[0]);
  view.unmount();
});

it('查明已经传到时撤下失败提示', async () => {
  const view = render({ present: false });
  calls.resume.mockRejectedValueOnce(new Error('断网'));
  await choose(view);
  await view.setProps({ present: true });
  expect(view.find('[role=alert]').exists()).toBe(false);
  view.unmount();
});

it('停用时选了文件也不传，传的时候能取消', async () => {
  const stopped = render({ disabled: true });
  const input = stopped.get<HTMLInputElement>('input[type=file]');
  await input.trigger('change');
  expect(calls.create).not.toHaveBeenCalled();
  stopped.unmount();
  const view = render();
  calls.resume.mockReturnValueOnce(new Promise(() => {}));
  await choose(view);
  expect(view.emitted('busy')?.at(-1)).toEqual([true]);
  expect(view.get('button').text()).toBe('myEntry.uploading:0');
  await view.findAll('button')[1]?.trigger('click');
  expect(calls.cancel).toHaveBeenCalled();
  expect(view.emitted('busy')?.at(-1)).toEqual([false]);
  view.unmount();
});

// 安卓手机只认类型，苹果手机认扩展名，两种都写才会出现拍照。
it('文件框允许拍照，也允许选三种格式', () => {
  const view = render();
  const accept = view.get('input[type=file]').attributes('accept');
  for (const kind of ['.png', '.jpg', '.jpeg', '.pdf', 'image/jpeg'])
    expect(accept).toContain(kind);
  expect(view.get('input[type=file]').attributes('hidden')).toBeDefined();
  view.unmount();
});
