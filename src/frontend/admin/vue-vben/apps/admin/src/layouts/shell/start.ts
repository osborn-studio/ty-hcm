// 新建：本人能发起什么由后端回答，这里只对上页面和地址。

/** 一件可以发起的事。 */
export interface StartItem {
  /** 固定代号，名称按它取词条。 */
  key: string;
  /** 打开的页面和要办的事，不带任何人的资料。 */
  to: { path: string; query?: Record<string, string> };
}

// 每件事对应的页面、地址参数和后端动作。有其中一个动作就能发起。
const starts = [
  {
    key: 'entry',
    path: '/app/personnel/entry',
    kind: 'new',
    actions: ['entry'],
  },
  {
    key: 'move',
    path: '/app/personnel/move',
    kind: 'new',
    actions: [
      'regularize',
      'transfer',
      'promote',
      'pay_change',
      'secondment',
      'relation_change',
    ],
  },
  { key: 'exit', path: '/app/personnel/exit', kind: 'exit', actions: ['exit'] },
  {
    key: 'enroll',
    path: '/app/personnel',
    kind: 'enroll',
    actions: ['enroll_submit'],
  },
];

/** 可能发起事项的页面，一页都没有时不显示新建。 */
export const startPages = starts.map((item) => item.path);

/** 只留后端允许发起、又下发了页面的事项。 */
export function startItems(actions: string[], allowed: string[]): StartItem[] {
  return starts
    .filter(
      (item) =>
        allowed.includes(item.path) &&
        item.actions.some((action) => actions.includes(action)),
    )
    .map(({ key, kind, path }) => ({ key, to: { path, query: { kind } } }));
}
