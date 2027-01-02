// 飞书手机里填资料：切到后台自动存、拍照和相册分开选、苹果照片、数字键盘。
import { ref } from 'vue';

import { mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { useAutosave } from '../autosave';
import { readyPhoto, UnreadablePhoto } from '../photo-file';
import EntryProfile from '../shared/entry-profile.vue';
import EntryUpload from '../shared/entry-upload.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
// 上传协议另有测试，这里只看有没有开始传、传的是哪一份。
const calls = vi.hoisted(() => ({ create: vi.fn(), resume: vi.fn() }));
vi.mock('#/api', () => ({
  materialUpload: (...args: unknown[]) => {
    calls.create(...args);
    return { cancel: vi.fn(), resume: calls.resume };
  },
  onPersonnelClear: vi.fn(),
  personnelFailure: (error: { code?: number }) => error.code ?? 'network',
  personnelMessage: () => '其他',
  slowNetwork: () => false,
}));
const host = vi.hoisted(() => ({ inside: true }));
vi.mock('#/stores/feishu/phone', async () => {
  const { ref: box } = await import('vue');
  return { useFeishuPhone: () => box(host.inside) };
});

/** 切到后台或回来。 */
function hide(hidden: boolean) {
  Object.defineProperty(document, 'hidden', {
    configurable: true,
    value: hidden,
  });
  document.dispatchEvent(new Event('visibilitychange'));
}
const tick = () => new Promise((resolve) => setTimeout(resolve));

/** 虚构的苹果照片，只有文件头是真的。 */
function apple(name = 'IMG_0001.HEIC') {
  const head = [0, 0, 0, 24, ...new TextEncoder().encode('ftypheic')];
  return new File([new Uint8Array(head)], name, { type: 'image/heic' });
}

// 组件库的按钮和输入框换成原生的。
const components = {
  'a-button': { template: '<button><slot /></button>' },
  'a-input': { props: ['value'], template: '<input :value="value" />' },
  'a-select': { template: '<div></div>' },
};
// 一份还没交的银行卡照片。
function render(props: object = {}) {
  return mount(EntryUpload, {
    global: { components },
    props: {
      category: 'BANK_CARD',
      label: '拍照或选文件',
      send: vi.fn(),
      ...props,
    },
  });
}

/** 在指定的文件框里选一份。 */
async function choose(view: ReturnType<typeof render>, at: number, file: File) {
  const input = view.findAll('input[type=file]')[at];
  if (!input) throw new Error('没有这个文件框');
  Object.defineProperty(input.element, 'files', {
    configurable: true,
    value: { item: () => file },
  });
  await input.trigger('change');
  await tick();
}

/** 换掉浏览器解码照片的能力。 */
function decoder(decode: () => Promise<void>, width = 0, height = 0) {
  vi.stubGlobal(
    'Image',
    class {
      decode = decode;
      naturalHeight = height;
      naturalWidth = width;
      src = '';
    },
  );
}

beforeEach(() => {
  host.inside = true;
  vi.resetAllMocks();
});
afterEach(() => {
  Reflect.deleteProperty(document, 'hidden');
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it('有没存的内容时，切到后台存一次，回来再告诉结果', async () => {
  const dirty = ref(true);
  const save = vi.fn(async () => true);
  const told = vi.fn();
  const view = mount({
    setup: () => useAutosave(() => dirty.value, save, told),
    template: '<p></p>',
  });
  // 连着两次只存一次，人还没回来就不说。
  hide(true);
  hide(true);
  await tick();
  expect([save.mock.calls.length, told.mock.calls.length]).toEqual([1, 0]);
  hide(false);
  await tick();
  expect(told).toHaveBeenCalledWith(true);
  // 没有新内容就不再存。
  dirty.value = false;
  hide(true);
  hide(false);
  await tick();
  expect([save.mock.calls.length, told.mock.calls.length]).toEqual([1, 1]);
  // 离开页面后不再管。
  dirty.value = true;
  view.unmount();
  hide(true);
  expect(save).toHaveBeenCalledOnce();
});

it.each([
  ['后台没收下', async () => false],
  ['保存时出错', () => Promise.reject(new Error('断网'))],
])('%s时，回来后说明没存上', async (_, save) => {
  const told = vi.fn();
  const view = mount({
    setup: () => useAutosave(() => true, save, told),
    template: '<p></p>',
  });
  hide(true);
  hide(false);
  await tick();
  expect(told.mock.calls).toEqual([[false]]);
  view.unmount();
});

it('飞书手机里拍照和选文件是两个按钮，拍照直接开相机', () => {
  const view = render();
  const [camera, album] = view.findAll('input[type=file]');
  expect(camera?.attributes()).toMatchObject({
    accept: 'image/*',
    capture: 'environment',
  });
  // 相册这一个不能带相机标记，否则有的客户端只给拍照。
  expect(album?.attributes('capture')).toBeUndefined();
  for (const kind of ['image/jpeg', 'application/pdf', '.jpg', '.pdf'])
    expect(album?.attributes('accept')).toContain(kind);
  expect(view.findAll('button').map((item) => item.text())).toEqual([
    'osMine.takePhoto',
    'osMine.pickFile',
  ]);
});

it('普通浏览器里仍是一个按钮，由系统问拍照还是选文件', () => {
  host.inside = false;
  const view = render();
  expect(view.findAll('input[type=file]')).toHaveLength(1);
  expect(view.findAll('button').map((item) => item.text())).toEqual([
    '拍照或选文件',
  ]);
});

it('正在保存时拍好的照片不丢，存好后接着传', async () => {
  calls.resume.mockResolvedValue({ assetId: '01' });
  const view = render({ disabled: true });
  await choose(view, 0, new File(['虚构'], 'a.jpg', { type: 'image/jpeg' }));
  expect(calls.create).not.toHaveBeenCalled();
  expect(view.get('[role=status]').text()).toBe('osMine.holding');
  await view.setProps({ disabled: false });
  await vi.waitFor(() => expect(view.emitted('uploaded')).toHaveLength(1));
  expect(calls.create).toHaveBeenCalledOnce();
  expect(view.find('[role=status]').exists()).toBe(false);
});

it('苹果照片打不开时说清原因，让本人换一种办法', async () => {
  decoder(() => Promise.reject(new Error('解不开')));
  const view = render();
  await choose(view, 1, apple());
  await vi.waitFor(() =>
    expect(view.get('[role=alert]').text()).toBe('osMine.appleFile'),
  );
  expect(calls.create).not.toHaveBeenCalled();
});

it('没有传成时滚到这一份，说明和重试不会压在底部按钮下面', async () => {
  decoder(() => Promise.reject(new Error('解不开')));
  const shown = vi.spyOn(Element.prototype, 'scrollIntoView');
  const view = render();
  await choose(view, 1, apple());
  await vi.waitFor(() => expect(view.find('[role=alert]').exists()).toBe(true));
  expect(shown.mock.contexts).toEqual([view.element]);
});

it('苹果照片能打开时转成 JPG，太大的按比例缩小', async () => {
  decoder(() => Promise.resolve(), 8000, 6000);
  const canvas = {
    getContext: () => ({ drawImage: vi.fn() }),
    height: 0,
    toBlob: (done: (blob: Blob) => void) =>
      done(new Blob(['jpg'], { type: 'image/jpeg' })),
    width: 0,
  };
  vi.spyOn(document, 'createElement').mockReturnValue(
    canvas as unknown as HTMLElement,
  );
  const file = await readyPhoto(apple('照片.heic'));
  expect([file.name, file.type]).toEqual(['photo.jpg', 'image/jpeg']);
  // 手机画布有上限，再大就画不出来。
  expect([canvas.width, canvas.height]).toEqual([4096, 3072]);
});

it('手机给的文件没有扩展名时按内容补上，认不出的原样交给上传检查', async () => {
  const jpg = new File([new Uint8Array([255, 216, 255, 224])], 'image:1234');
  const pdf = new File(['%PDF-1.7'], 'document');
  const named = new File(['别的'], 'a.jpg');
  const other = new File(['别的'], 'a.docx');
  const ready = await Promise.all([jpg, pdf].map((file) => readyPhoto(file)));
  expect(ready.map((file) => file.name)).toEqual(['photo.jpg', 'photo.pdf']);
  expect(await readyPhoto(named)).toBe(named);
  expect(await readyPhoto(other)).toBe(other);
});

it('名字写成 JPG 的苹果照片也认得出来', async () => {
  decoder(() => Promise.reject(new Error('解不开')));
  await expect(readyPhoto(apple('照片.jpg'))).rejects.toBeInstanceOf(
    UnreadablePhoto,
  );
});

it('手机号、卡号和身份证用数字键盘，其他证件可以输字母', async () => {
  const allowed = ['phone', 'identity.kind', 'identity.number', 'bank.number'];
  const data = (kind: string) => ({
    allowed,
    values: { 'identity.kind': kind },
  });
  const view = mount(EntryProfile, {
    global: { components },
    props: { data: data('CN_ID') },
  });
  const mode = (key: string) =>
    view.get(`[data-entry="${key}"] input`).attributes('inputmode');
  expect(mode('phone')).toBe('tel');
  expect(mode('identity.number')).toBe('numeric');
  expect(mode('bank.number')).toBe('numeric');
  await view.setProps({ data: data('PASSPORT') });
  expect(mode('identity.number')).toBeUndefined();
});

it('数字键盘上没有 X，填满 17 位时给一个按钮补上', async () => {
  const data = (number: string) => ({
    allowed: ['identity.number'],
    values: { 'identity.kind': 'CN_ID', 'identity.number': number },
  });
  const view = mount(EntryProfile, {
    global: { components },
    props: { data: data('1101011990010112') },
  });
  expect(view.find('[data-testid=identity-x]').exists()).toBe(false);
  await view.setProps({ data: data('11010119900101123') });
  await view.get('[data-testid=identity-x]').trigger('click');
  expect(view.emitted('change')).toEqual([
    ['identity.number', '11010119900101123X'],
  ]);
});
