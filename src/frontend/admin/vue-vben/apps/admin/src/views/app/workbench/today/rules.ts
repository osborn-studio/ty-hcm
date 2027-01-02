// 一行单据是不是轮到我、要我做什么。进度和动作都由后端核过权限，这里只对照。
import type { ListKey, Row } from './rows';

import zh from '#/locales/langs/zh-CN/personnelMove.json';

/** 今日里所有要做的事，每种都有标题和按钮文字。 */
export type Task =
  | 'apply' // 确认异动生效
  | 'approve' // 审批
  | 'arrive' // 确认到岗
  | 'cancel' // 确认取消异动
  | 'card' // 核对银行卡
  | 'date' // 处理受阻的改期
  | 'edit' // 填完单据
  | 'enter' // 替员工填写
  | 'exit' // 确认离职
  | 'failed' // 处理没办成的单据
  | 'handover' // 离职交接没办完
  | 'lock' // 核实到岗日期
  | 'name' // 核对同名员工
  | 'other' // 待办里没登记的其他事
  | 'plan' // 员工没来，改入职日期
  | 'proxy' // 核实代填的资料
  | 'receive' // 确认接收
  | 'recheck' // 补记离职核查结果
  | 'staffNo' // 核实原工号
  | 'stuck' // 处理卡住的单据
  | 'submit' // 提交审批
  | 'takeover' // 接手
  | 'verify' // 核验资料
  | 'wait'; // 等别人

/** 一条对照：有其中任一动作，并且当前情况符合，就是这件事。 */
interface Rule {
  needs: string[]; // 后端给的动作
  task: Task; // 要做的事
  when?: (row: Row, today?: string) => boolean; // 还要满足的情况
}

/** 代填资料改过以后等本人确认，这时 HR 还有修改动作，但轮不到 HR。 */
const CONFIRMING = '等本人重新确认';
/** 计划日已过、员工还没来，只剩改日期可办。 */
const ABSENT = '待到岗，员工还没来';

/** 到了入职日期才需要确认到岗，提前只能看。 */
function due(row: Row, today?: string) {
  if (row.actions?.includes('ARRIVED')) return true;
  return Boolean(today && row.effectiveOn && row.effectiveOn <= today);
}

/** 三类单据都有的事。 */
const shared: Rule[] = [
  { needs: ['TAKE_OVER'], task: 'takeover' },
  { needs: ['APPROVE'], task: 'approve' },
  {
    needs: ['REASSIGN', 'EXCEPTION_RETURN', 'VIEW_BLOCKED', 'RESTORE'],
    task: 'stuck',
    when: (row) => row.progress === zh.blocked,
  },
  {
    needs: ['CONTINUE', 'TERMINATE'],
    task: 'failed',
    when: (row) => row.progress === zh.failed,
  },
];

/** 提交和填写，放在各自专门的事后面。 */
const draft: Rule[] = [
  { needs: ['SUBMIT'], task: 'submit' },
  { needs: ['VERIFY'], task: 'verify' },
  {
    needs: ['EDIT_PROXY'],
    task: 'proxy',
    when: (row) => row.situation !== CONFIRMING,
  },
  { needs: ['EDIT', 'REVISE'], task: 'edit' },
];

/** 每类单据按先后对照，先对上的算。 */
const rules: Record<ListKey, Rule[]> = {
  entry: [
    ...shared,
    { needs: ['REVIEW_NAME'], task: 'name' },
    { needs: ['VERIFY_DATE'], task: 'lock' },
    { needs: ['CONTINUE_DATE', 'END_DATE'], task: 'date' },
    {
      needs: ['ARRIVED', 'ACTUAL_DATE', 'MISMATCH', 'NO_SHOW'],
      task: 'arrive',
      when: due,
    },
    {
      needs: ['CHANGE_PLAN'],
      task: 'plan',
      when: (row) => row.progress === ABSENT,
    },
    { needs: ['ENTER'], task: 'enter' },
    ...draft,
  ],
  // 异动的取消和生效都要另一个人确认。
  move: [
    ...shared,
    { needs: ['CONFIRM_CANCEL'], task: 'cancel' },
    { needs: ['APPLY'], task: 'apply' },
    ...draft,
  ],
  exit: [
    ...shared,
    { needs: ['CONFIRM_EXIT'], task: 'exit' },
    { needs: ['RECHECK_EXIT'], task: 'recheck' },
    ...draft,
  ],
};

/** 轮到我时返回要做的事和对应动作，轮不到返回空。 */
export function taskFor(key: ListKey, row: Row, today?: string) {
  // 结果还没查明，谁都不能再办。
  if (row.progress === zh.checking) return;
  for (const { needs, task, when } of rules[key]) {
    const action = needs.find((name) => row.actions?.includes(name));
    if (action && (when?.(row, today) ?? true)) return { action, task };
  }
}
