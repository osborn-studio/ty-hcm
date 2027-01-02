// 首页的清点：一共几项、交了几项、还差什么，都从当前单据算出，不另存一份。
import { expect, it, vi } from 'vitest';

import { entryItems, entryTally, entryTitle } from '../home';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));

// 新员工第一次打开，只有证件类型先存过。
const fresh = {
  values: { 'identity.kind': 'CN_ID' },
  allowed: [
    'name',
    'phone',
    'identity.kind',
    'identity.number',
    'bank.name',
    'bank.number',
    'identity.photo',
    'bank.photo',
    'registration',
  ],
  uploaded: ['ID_FRONT'],
};

it('本人资料算一项，每份必交照片各算一项，选交的不计入总数', () => {
  const items = entryItems(fresh);
  expect(items.map((item) => item.key)).toEqual([
    'profile',
    'ID_FRONT',
    'ID_BACK',
    'BANK_CARD',
    'REGISTRATION',
  ]);
  expect(entryTally(items)).toEqual({ done: 1, left: 3, total: 4 });
});

it('本人资料没填完时写出还差哪几样，填好的不再列', () => {
  const [profile] = entryItems(fresh);
  expect(profile?.done).toBe(false);
  expect(profile?.lacking).toEqual([
    'name',
    'phone',
    'identity.number',
    'bank.name',
    'bank.number',
  ]);
});

// 返聘员工的资料已有现值，不能当成没交。
it('不能改的现有资料算已交，没有可见资料时不出现这一项', () => {
  const kept = entryItems({ values: { name: '虚构甲' }, allowed: [] });
  expect(kept[0]).toMatchObject({
    key: 'profile',
    done: true,
    editable: false,
  });
  const none = entryItems({ values: {}, allowed: ['bank.photo'] });
  expect(none.map((item) => item.key)).toEqual(['BANK_CARD']);
});

it('标题写现在的情况，没有姓名或公司时不留空位', () => {
  const offer = { names: { company: '虚构公司' } };
  const view = { actions: ['SAVE', 'SUBMIT'], stage: 'FILL', offer };
  expect(entryTitle(view, '虚构甲')).toBe('osMine.welcome:虚构甲,虚构公司');
  expect(entryTitle(view)).toBe('osMine.welcomeNew:虚构公司');
  expect(entryTitle({ ...view, offer: undefined }, '虚构甲')).toBe(
    'myEntry.greeting:虚构甲',
  );
  expect(entryTitle({ ...view, offer: undefined })).toBe('myEntry.cardTitle');
});

// 已报到的受阻原因由后台文字说明，标题不抢先下结论。
it('交上去以后标题跟着阶段走，HR 代填的写明等本人核对', () => {
  expect(entryTitle({ actions: [], stage: 'VERIFY' }, '虚构甲')).toBe(
    'myEntry.verifyPrompt',
  );
  expect(entryTitle({ actions: [], stage: 'APPROVAL_BLOCKED' })).toBe(
    'myEntry.approvePrompt',
  );
  expect(entryTitle({ actions: [], stage: 'CANCELLED' })).toBe(
    'myEntry.cancelledPrompt',
  );
  expect(entryTitle({ actions: ['CONFIRM'], stage: 'VERIFY' })).toBe(
    'osMine.toCheck',
  );
  expect(entryTitle({ actions: [], stage: 'ARRIVAL' }, '虚构甲')).toBe(
    'myEntry.greeting:虚构甲',
  );
});

it('退回后标题写要补交几项，没有逐项原因时只写补交资料', () => {
  const view = { actions: ['SUPPLEMENT'], stage: 'SUPPLEMENT' };
  expect(
    entryTitle({ ...view, reasons: { phone: '请重填', 'bank.photo': '模糊' } }),
  ).toBe('myEntry.correctItems:2');
  expect(entryTitle(view)).toBe('myEntry.supply');
});
