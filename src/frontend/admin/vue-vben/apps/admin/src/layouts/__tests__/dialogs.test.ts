// 弹窗和侧栏的键盘焦点：打开时记住从哪来，关掉后还回去。
import { nextTick } from 'vue';

import { afterEach, beforeEach, expect, it } from 'vitest';

import { watchDialogs } from '../shell/dialogs';

const names = { close: '关闭', size: '放大或还原' };
let stop: () => void;

beforeEach(() => {
  document.body.innerHTML =
    '<div class="shell"><div class="shell-body"><main><button id="from">看详情</button></main></div></div>';
  stop = watchDialogs(() => names);
});

afterEach(() => stop());

// 按框架的结构放一个弹层，关闭按钮只有图标。
function open(id = 'one') {
  const box = document.createElement('div');
  box.id = id;
  box.setAttribute('role', 'dialog');
  box.innerHTML = `<button><svg class="lucide lucide-x"></svg></button><input id="${id}-input">`;
  document.body.append(box);
  return box;
}

// 变动通知要等一轮才到，放焦点再晚一轮。
async function settle() {
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve));
  await new Promise((resolve) => setTimeout(resolve));
}

// 按编号聚焦，没有就报错。
function focus(id: string) {
  document.querySelector<HTMLElement>(`#${id}`)?.focus();
  expect(document.activeElement?.id).toBe(id);
}

it('关掉后焦点回到打开它的按钮', async () => {
  focus('from');
  const box = open();
  await settle();
  focus('one-input');
  box.remove();
  await settle();
  expect(document.activeElement?.id).toBe('from');
});

it('一层套一层时逐层还回去', async () => {
  focus('from');
  const first = open();
  await settle();
  focus('one-input');
  const second = open('two');
  await settle();
  focus('two-input');
  second.remove();
  await settle();
  expect(document.activeElement?.id).toBe('one-input');
  first.remove();
  await settle();
  expect(document.activeElement?.id).toBe('from');
});

it('原来的按钮已经不在时，焦点落到内容区', async () => {
  focus('from');
  const box = open();
  await settle();
  focus('one-input');
  document.querySelector('#from')?.remove();
  box.remove();
  await settle();
  expect(document.activeElement?.tagName).toBe('MAIN');
});

it('关掉时焦点已经去了别处，就不再移动', async () => {
  focus('from');
  const box = open();
  await settle();
  focus('one-input');
  const next = document.createElement('input');
  next.id = 'next';
  document.querySelector('main')?.append(next);
  focus('next');
  box.remove();
  await settle();
  expect(document.activeElement?.id).toBe('next');
});

it('只有图标的关闭按钮补上名字，已有名字的不改', async () => {
  const box = open();
  await settle();
  const button = box.querySelector('button');
  expect(button?.getAttribute('aria-label')).toBe('关闭');
  box.remove();
  const named = document.createElement('div');
  named.setAttribute('role', 'dialog');
  named.innerHTML =
    '<button aria-label="不看了"><svg class="lucide-x"></svg></button>';
  document.body.append(named);
  await settle();
  expect(named.querySelector('button')?.getAttribute('aria-label')).toBe(
    '不看了',
  );
});

// 框架的弹层本身可以接焦点，里面放两个能停的地方。
function panel(id: string, body: string) {
  const box = document.createElement('div');
  box.id = id;
  box.setAttribute('tabindex', '-1');
  box.setAttribute('role', 'dialog');
  box.innerHTML = body;
  document.body.append(box);
  return box;
}

// 按一下 Tab，再把焦点放到浏览器会去的地方。
function tab(id: string, shiftKey = false) {
  document.dispatchEvent(
    new KeyboardEvent('keydown', { key: 'Tab', shiftKey }),
  );
  document.querySelector<HTMLElement>(`#${id}`)?.focus();
}

it('打开后焦点进到弹层，关掉后回到原按钮', async () => {
  focus('from');
  const box = panel('p', '<input id="a">');
  await settle();
  expect(document.activeElement?.id).toBe('p');
  box.remove();
  await settle();
  expect(document.activeElement?.id).toBe('from');
});

it('弹层自己放好了焦点就不再移动', async () => {
  focus('from');
  panel('p', '<input id="a"><input id="b">');
  focus('b');
  await settle();
  expect(document.activeElement?.id).toBe('b');
});

it('按 Tab 走到头绕回弹层里，往回走到最后一处', async () => {
  panel('p', '<button id="a">甲</button><input id="b">');
  await settle();
  tab('from');
  expect(document.activeElement?.id).toBe('a');
  tab('from', true);
  expect(document.activeElement?.id).toBe('b');
});

it('两层都开着时留在上面一层，关掉后再留在下面一层', async () => {
  panel('p', '<input id="a">');
  await settle();
  const upper = panel('q', '<input id="c">');
  await settle();
  tab('from');
  expect(document.activeElement?.id).toBe('c');
  upper.remove();
  await settle();
  tab('from');
  expect(document.activeElement?.id).toBe('a');
});

it('用鼠标点后面的页面，或弹层已经关掉，都不拦', async () => {
  const box = panel('p', '<input id="a">');
  await settle();
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
  document.dispatchEvent(new Event('pointerdown'));
  focus('from');
  box.remove();
  await settle();
  tab('from');
  expect(document.activeElement?.id).toBe('from');
});
