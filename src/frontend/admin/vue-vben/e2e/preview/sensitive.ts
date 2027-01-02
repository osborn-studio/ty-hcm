// 敏感内容双重比对，字段名或合成样本值命中都算泄露，只报位置和类别。

// 一类敏感内容的识别办法。
export interface Mark {
  keys: string[]; // 响应里的字段名，含资料项键和消息字段
  label: string; // 报告里的类别名
  sample?: RegExp; // 合成样本特征，只匹配本套虚构数据
}

// 证件类别、号码和照片。
export const identity: Mark = {
  keys: [
    'identity.kind',
    'identity.number',
    'identity.photo',
    'identityKind',
    'identityNumber',
  ],
  label: '证件',
  sample: /\b99000020000229\d{3}[\dX]\b/,
};

// 银行卡各项。BANK_CARD 是卡照片的材料类别。
export const bank: Mark = {
  keys: ['bank.holder', 'bank.name', 'bank.number', 'bank.photo', 'cardTail'],
  label: '银行卡',
  sample: /\b(?:00001234\d{4}|BANK_CARD)\b|合成银行/,
};

// 工资金额和工资组。样本金额来自入职、在职、导入和调薪夹具。
export const pay: Mark = {
  keys: [
    'amount',
    'currency',
    'history.salary',
    'payGroup',
    'salary',
    'salaryUnit',
  ],
  label: '工资',
  sample: /(?<![\w.])(?:4275|6250|6300|6800)(?:\.0{1,2})?(?![\w.])|合成月薪组/,
};

// 照片定位。拿到定位就可能继续取原件。
export const photo: Mark = {
  keys: ['originals', 'photoTargets', 'photos'],
  label: '照片',
};

// 只给 HR 看的说明。
export const remark: Mark = {
  keys: ['exitReason', 'note', 'noteTarget'],
  label: '离职原因或 HR 备注',
};

// 一店的合成员工。二店和无权账号的响应里不能出现任何一个。
// 「合成在职员」也在一店，由 personnel/manual/samples_test.go 建档。
export const people: Mark = {
  keys: [],
  label: '一店员工姓名',
  sample: new RegExp(
    `合成(?:${[
      '上级|归档甲|异动员|离职员|待离职员|返聘员|在职员',
      '填报员|核验员|审批员|报到员|提前员|待批员|待岗员',
    ].join('|')})`,
  ),
};

// 二店的合成员工。一店的账号不能看到，二店负责人必须能看到。
export const second: Mark = {
  keys: [],
  label: '二店员工姓名',
  sample: /合成二店员/,
};

// 待入职员工和普通员工能看到自己的上级，所以只查另外几位同事。
export const others: Mark = {
  keys: [],
  label: '其他员工姓名',
  sample: /合成(?:异动员|离职员|待离职员|待批员|待岗员|二店员)/,
};

// 空值、零和空集合按没有内容处理，旧列表会保留这些默认值。
function filled(value: unknown) {
  if (value === null || typeof value !== 'object') return Boolean(value);
  return Object.keys(value).length > 0;
}

// 单个值只和样本特征比对，数字先转成文本。
function sampled(value: unknown, marks: Mark[], path: string) {
  if (typeof value !== 'string' && typeof value !== 'number') return [];
  return marks
    .filter((mark) => mark.sample?.test(String(value)))
    .map((mark) => `${path} 出现${mark.label}样本`);
}

// 逐层走查响应。strict 用于员工本人页，字段名出现就算失败。
export function leaks(
  body: unknown,
  marks: Mark[],
  strict = false,
  path = '$',
): string[] {
  const found = sampled(body, marks, path);
  if (body === null || typeof body !== 'object') return found;
  // 数组和对象走同一条路，数组下标即路径。
  for (const [key, value] of Object.entries(body)) {
    const named = marks.filter((mark) => mark.keys.includes(key));
    if (strict || filled(value))
      found.push(...named.map((mark) => `${path}.${key} 是${mark.label}字段`));
    found.push(...leaks(value, marks, strict, `${path}.${key}`));
  }
  return found;
}

// 收集全部字段名，供员工本人页按白名单核对。数组下标不算字段。
export function names(body: unknown): string[] {
  if (body === null || typeof body !== 'object') return [];
  const nested = Object.values(body).flatMap((value) => names(value));
  return Array.isArray(body) ? nested : [...Object.keys(body), ...nested];
}
