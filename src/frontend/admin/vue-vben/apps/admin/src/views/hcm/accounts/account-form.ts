// 用户管理页面的账号表单约束。服务端在预览和确认时复核操作资格、绑定关系与业务引用。
export type AccountAction =
  | 'BIND'
  | 'CREATE'
  | 'DISABLE'
  | 'ENABLE'
  | 'REBIND'
  | 'UNBIND';

export interface AccountFields {
  /** 登录用户名，按 UTF-8 字节限长。 */
  username: string;
  /** 显示姓名，按 Unicode 字符限长。 */
  realname: string;
  /** 登录口令，原样保留，不去除首尾空白。 */
  password: string;
  /** 人员的稳定标识，由受控目录提供。 */
  personKey: string;
  /** 操作原因。 */
  reason: string;
}

/** 每个动作允许携带的字段。原因在全部动作中保留，口令只在新建时保留。 */
const ACTION_FIELDS: Record<AccountAction, readonly (keyof AccountFields)[]> = {
  BIND: ['personKey', 'reason'],
  CREATE: ['password', 'realname', 'reason', 'username'],
  DISABLE: ['reason'],
  ENABLE: ['reason'],
  REBIND: ['personKey', 'reason'],
  UNBIND: ['reason'],
};

/** 判断是否为已定义动作，原型链上的同名属性不算数。 */
function isAction(action: AccountAction): boolean {
  return Object.hasOwn(ACTION_FIELDS, action);
}

/** 动作不含该字段时清空；口令原样保留，其余文字去除首尾空白。 */
function pick(
  key: keyof AccountFields,
  keys: readonly (keyof AccountFields)[],
  fields: Partial<AccountFields>,
): string {
  // 未列入当前动作的字段直接清空。
  if (!keys.includes(key)) return '';
  const value = fields[key] ?? '';
  // 口令不去除空白，避免与用户实际输入的口令不一致。
  return key === 'password' ? value : value.trim();
}

/** 预览、确认使用同一份字段快照。 */
export function cleanFields(
  action: AccountAction,
  fields: Partial<AccountFields>,
): AccountFields {
  // 非法动作没有对应字段，全部清空。
  const keys = isAction(action) ? ACTION_FIELDS[action] : [];
  return {
    password: pick('password', keys, fields),
    personKey: pick('personKey', keys, fields),
    realname: pick('realname', keys, fields),
    reason: pick('reason', keys, fields),
    username: pick('username', keys, fields),
  };
}

/** 按 Unicode 字符计数，代理对计为一个字符；入参为已清洗的值，非空且不超过上限才有效。 */
function withinChars(value: string, max: number): boolean {
  const length = [...value].length;
  return length > 0 && length <= max;
}

/** 统计 UTF-8 字节数并判断区间，用户名和口令的上限按字节而非字符计。 */
function withinBytes(value: string, min: number, max: number): boolean {
  const length = new TextEncoder().encode(value).length;
  return length >= min && length <= max;
}

/** 原因必填，去首尾空白后按 Unicode 字符计 1-500。 */
function checkReason(values: AccountFields): keyof AccountFields | undefined {
  return withinChars(values.reason, 500) ? undefined : 'reason';
}

/** 新建账号依次核对用户名、姓名和口令，返回首个无效字段。 */
function checkCreate(values: AccountFields): keyof AccountFields | undefined {
  // 用户名按 UTF-8 字节限长 1-128。
  if (!withinBytes(values.username, 1, 128)) return 'username';
  // 姓名按 Unicode 字符限长 1-64。
  if (!withinChars(values.realname, 64)) return 'realname';
  // 口令不能是纯空白，字节数按原样统计，限 12-72。
  if (!values.password.trim() || !withinBytes(values.password, 12, 72)) {
    return 'password';
  }
  return undefined;
}

/** 关联和换绑必须选择稳定人员键；换绑还不能指向原人员。返回首个无效字段。 */
function checkBinding(
  action: 'BIND' | 'REBIND',
  values: AccountFields,
  currentPerson?: string,
): keyof AccountFields | undefined {
  // 人员键按 Unicode 字符限长 1-64。
  if (!withinChars(values.personKey, 64)) return 'personKey';
  // 换绑时拿不到当前绑定人员，就无法证明不是原人，按拒绝处理。
  if (
    action === 'REBIND' &&
    (!currentPerson || currentPerson === values.personKey)
  ) {
    return 'personKey';
  }
  return undefined;
}

/**
 * 返回首个需要用户修正的字段，全部合法时返回 undefined。
 * currentPerson 是账号当前绑定人员的稳定键，仅换绑用于排除原人员。
 */
export function checkForm(
  action: AccountAction,
  fields: AccountFields,
  currentPerson?: string,
): keyof AccountFields | undefined {
  // 非法动作没有可提交的字段组合；原因栏在所有动作表单中都存在，统一定位到原因。
  if (!isAction(action)) return 'reason';
  // 与提交使用同一份清洗规则，纯空白的原因按未填处理。
  const values = cleanFields(action, fields);
  // 新建账号先核对登录信息，用户名的首尾空白直接拒绝而不静默去除。
  if (action === 'CREATE') {
    if (fields.username.trim() !== fields.username) return 'username';
    return checkCreate(values) ?? checkReason(values);
  }
  // 关联和换绑先核对人员键。
  if (action === 'BIND' || action === 'REBIND') {
    return checkBinding(action, values, currentPerson) ?? checkReason(values);
  }
  // 停用、启用、解绑只核对原因，全部动作都必须填写原因。
  return checkReason(values);
}

/** 按账号状态和绑定关系给出可办动作，未授权或未知状态一律不给入口。 */
export function availableActions(
  status: string | undefined,
  bound: boolean,
  canManage: boolean,
): AccountAction[] {
  // 无管理权限时先拒绝，不因状态正常而放行。
  if (!canManage) return [];
  switch (status) {
    // 停用账号只能重新启用，绑定关系不改变可办动作。
    case 'DISABLED': {
      return ['ENABLE'];
    }
    // 正常账号按是否已绑定人员决定能否关联、换绑和解绑。
    case 'NORMAL': {
      return bound ? ['REBIND', 'UNBIND', 'DISABLE'] : ['BIND', 'DISABLE'];
    }
    // 未知或缺失状态按只读处理。
    default: {
      return [];
    }
  }
}

/** 选账版里首次对应和换人要在用户详情提交，由另一位系统管理员核对，旧入口不再提供。 */
export function directActions(actions: AccountAction[], codes: string[]) {
  if (!codes.includes('hcm:books:enabled')) return actions;
  return actions.filter((action) => !['BIND', 'REBIND'].includes(action));
}
