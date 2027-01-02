// 弹窗和侧栏的键盘焦点：打开时记住从哪来，关掉后还回去。
import { nextTick } from 'vue';

import { afterEach, beforeEach, expect, it } from 'vitest';

import { watchDialogs } from '../shell/dialogs';

const names = { close: '关闭', size: '放大或还原' };
let stop: () => void;

beforeEach(() => {
  document.body.innerHTML =
    '<div class="shell-body"><main><button id="from">看详情</button></main></div>';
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

// 变动通知要等一轮才到。
async function settle() {
  await nextTick();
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
