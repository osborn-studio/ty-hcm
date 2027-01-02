// 对应员工几组单测共用的替身：请求层、词条和虚构资料。只替换网络和语言入口。
import { vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

/** 一次请求留下的内容。 */
export interface Call {
  body: Record<string, unknown>; // 正文
  method: string; // 请求方法
  path: string; // 完整地址，含问号后面的部分
}

const base = '/admin/v1/enterprise-users/';
// 名字对应真实地址，测试里只写名字。
const paths: Record<string, string> = {
  [`GET ${base}editor`]: 'editor',
  [`GET ${base}links`]: 'list',
  [`POST ${base}links/approve`]: 'approve',
  [`POST ${base}links/candidates`]: 'candidates',
  [`POST ${base}links/return`]: 'return',
  [`POST ${base}links/submit`]: 'submit',
  [`POST ${base}links/withdraw`]: 'withdraw',
};
type Answer = (call: Call) => unknown;

/** 请求层替身。每个接口给一个答复，也可以排队给几次。 */
export class Backend {
  private answers = new Map<string, Answer>(); // 一直有效的答复
  private queue = new Map<string, Answer[]>(); // 只用一次的答复
  calls: Call[] = []; // 收到的全部请求

  /** 代替 requestApi。没有设定的地址直接报错，免得漏看。 */
  send = async (input: {
    body: null | string;
    method: string;
    path: string;
  }) => {
    const call = { ...input, body: JSON.parse(input.body ?? '{}') };
    this.calls.push(call);
    const name = paths[`${call.method} ${call.path.split('?')[0]}`] ?? '';
    const answer = this.queue.get(name)?.shift() ?? this.answers.get(name);
    if (!answer) throw new Error(`没有设定 ${call.method} ${call.path}`);
    return answer(call);
  };

  /** 取出发给某个接口的正文，清单取问号后面的条件。 */
  bodies(name: string) {
    return this.calls
      .filter((v) => paths[`${v.method} ${v.path.split('?')[0]}`] === name)
      .map((v) =>
        name === 'list'
          ? Object.fromEntries(new URLSearchParams(v.path.split('?')[1]))
          : v.body,
      );
  }

  /** 让下一次请求停住，返回放行的方法。 */
  hold(name: string, value: unknown) {
    let open!: () => void;
    const gate = new Promise<void>((resolve) => {
      open = resolve;
    });
    this.once(name, async () => {
      await gate;
      return value;
    });
    return open;
  }

  /** 设定一直有效的答复。 */
  on(name: string, answer: Answer) {
    this.answers.set(name, answer);
  }

  /** 设定只用一次的答复。 */
  once(name: string, answer: Answer) {
    this.queue.set(name, [...(this.queue.get(name) ?? []), answer]);
  }

  /** 下一次请求被拒绝。 */
  reject(name: string, error: unknown) {
    this.once(name, () => Promise.reject(error));
  }
}

/** 按词条表取文字，支持用点分开的键和大括号里的内容。找不到时返回键名。 */
export function speak(words: unknown) {
  return (key: string, values: Record<string, unknown> = {}) => {
    let found = words;
    for (const part of key.split('.'))
      found = (found as Record<string, unknown> | undefined)?.[part];
    if (typeof found !== 'string') return key;
    return found.replaceAll(/\{(\w+)\}/g, (_, k) => String(values[k] ?? ''));
  };
}

/** 语言入口替身，固定用中文。 */
export const locales = () => ({
  $t: (key: string) => key,
  useI18n: (options?: { messages?: Record<string, unknown> }) => ({
    locale: { value: 'zh-CN' },
    t: speak(options?.messages?.['zh-CN']),
  }),
});

/** 保留真实选账代次，模拟重新选一次账套。 */
export function choose(book: string) {
  bookEpoch.begin();
  bookEpoch.finish(book);
}

/** 抽屉只留内容，关闭动作由测试发出。 */
export const drawer = {
  emits: ['close'],
  name: 'ADrawer',
  template: '<div><slot /></div>',
};

// 花名册里的四种人：能选、已对应、已有申请、看不到姓名。
export const people = [
  {
    name: '合成店员甲',
    position: '接待',
    ref: 'ref-secret-1',
    selectable: true,
    staffNo: 'HC001',
    store: '合成一店',
  },
  {
    blocked: 'LINKED',
    name: '合成店员乙',
    position: '接待',
    ref: 'ref-secret-2',
    staffNo: 'HC002',
    store: '合成一店',
  },
  {
    blocked: 'PENDING',
    name: '合成店员丙',
    position: '店长',
    ref: 'ref-secret-3',
    staffNo: 'HC003',
    store: '合成二店',
  },
  {
    blocked: 'NAME_HIDDEN',
    position: '店长',
    ref: 'ref-secret-4',
    staffNo: 'HC004',
    store: '合成二店',
  },
  {
    blocked: 'LINKED_DISABLED',
    name: '合成店员丁',
    ref: 'ref-secret-5',
    staffNo: 'HC005',
  },
];

// 用户详情接口给的账号。还没有对应员工，有两份角色分配。
export const editor = {
  account: {
    assignments: '2',
    id: 12,
    realname: '合成账号甲',
    status: 'NORMAL',
    username: 'sample-a',
    version: '7',
  },
  guardVersion: '9',
};

// 别人提交的首次对应，本人可以通过和退回。
export const first = {
  action: 'BIND',
  assignments: '2',
  canApprove: true,
  canReturn: true,
  delegations: '1',
  employee: {
    name: '合成店员甲',
    position: '接待',
    staffNo: 'HC001',
    store: '合成一店',
  },
  id: '90100001',
  realname: '合成店员甲',
  reason: '入职后开通',
  revision: 'rev-secret-1',
  source: 'ROSTER',
  state: 'OPEN',
  submittedAt: '2027-01-01T02:00:00Z',
  submitter: '提交管理员',
  submitterId: 8,
  userId: 12,
  username: 'sample-a',
};

// 换人，显示名和姓名不同。
export const second = {
  ...first,
  action: 'REBIND',
  assignments: '3',
  delegations: '0',
  id: '90100002',
  nameDiffers: true,
  previousName: '合成店员旧',
  realname: '合成账号乙',
  revision: 'rev-secret-2',
  userId: 13,
  username: 'sample-b',
};

/** 每例开始前登录并选好账套。 */
export function login() {
  vi.clearAllMocks();
  bookEpoch.login();
  choose('6');
}
