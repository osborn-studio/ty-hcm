import type { Field, PayGroup, Post, Values } from './issue';
import type { Choice } from './presentation';

// 图 11 发起页的分区定义，候选和可填写范围从外部传入。
import type { VbenFormSchema } from '#/adapter/form';

import { personnelLabel } from '#/api';

import { canExempt, groupUnit, supervisors } from './issue';
import { label } from './presentation';

export interface Directory {
  companies?: Choice[]; // 获权公司
  stores?: Choice[]; // 获权门店
  managers?: Choice[]; // 上级姓名
  allowed?: string[]; // 允许填写的字段
  organization?: string; // 所属组织路径
}
interface Options extends Directory {
  values: Values; // 当前填写
  posts: Post[]; // 当前有效岗位
  groups: PayGroup[]; // 计薪信息
  locked: boolean; // 已发起
  saved: boolean; // 已保存
  post?: Post; // 当前岗位
}

// 单项注册名和基础规则统一生成。
function field(
  fieldName: Field,
  component: VbenFormSchema['component'],
  props: Record<string, unknown> = {},
  required = true,
): VbenFormSchema {
  const rule = component === 'Select' ? 'selectRequired' : 'required';
  return {
    fieldName,
    component,
    componentProps: { id: `entry-${fieldName}`, ...props },
    label: label(fieldName === 'position' ? 'post' : fieldName),
    rules: required ? rule : undefined,
  };
}

// 授权的名称缺失时不显示内部业务键。
function select(
  fieldName: Field,
  options: Choice[],
  disabled = false,
  empty?: string, // 下拉为空时写什么
) {
  return field(fieldName, 'Select', {
    options,
    disabled,
    notFoundContent: empty,
    allowClear: true,
    showSearch: true,
    optionFilterProp: 'label',
  });
}

// 发起和中途转代录使用同一套原因。
export function proxyFields(values: Values) {
  const reasons = ['NO_COMPUTER', 'NO_LOGIN', 'OTHER'].map((value) => ({
    value,
    label: label(value),
  }));
  return [
    select('proxyKind', reasons),
    field(
      'proxyDetail',
      'Input',
      { maxlength: 500 },
      values.proxyKind === 'OTHER',
    ),
  ];
}

// 哪些项可填写由页面数据指定。
function allowed(fields: VbenFormSchema[], options: Options) {
  return fields.filter((item) => options.allowed?.includes(item.fieldName));
}

// 核对本人账号和代录方式。
export function accountFields(options: Options) {
  const modes = [
    { label: label('selfMode'), value: 'SELF' },
    { label: label('proxy'), value: 'PROXY' },
  ];
  const fields = [
    field('mode', 'RadioGroup', { options: modes }),
    field('name', 'Input'),
    field('login', 'Input'),
  ];
  if (options.values.mode === 'PROXY')
    fields.push(...proxyFields(options.values));
  return allowed(fields, options);
}

// 所属门店与岗位不得从历史单据推断。
export function jobFields(options: Options) {
  const { values, companies, stores, posts, saved, locked } = options;
  const positions = posts.flatMap((item) =>
    item.position && item.positionName
      ? [{ label: item.positionName, value: item.position }]
      : [],
  );
  const shops = stores?.filter((item) => item.company === values.company) ?? [];
  // 岗位按入职日期查，没选日期时说清楚，不写暂无数据。
  const first = values.start ? undefined : label('postNeedsStart');
  return allowed(
    [
      select('company', companies ?? [], saved || locked),
      field('start', 'DatePicker', { valueFormat: 'YYYY-MM-DD' }),
      select('store', shops, saved || !values.company),
      select('position', positions, !values.store, first),
    ],
    options,
  );
}

// 保留上级建议顺序和手选范围。
export function managerFields(options: Options) {
  const permitted = supervisors(options.post);
  const choices =
    options.managers?.filter((item) => permitted.includes(item.value)) ?? [];
  return allowed([select('supervisor', choices, !options.post)], options);
}

// 只有资格明确时才增加免占选项。
function seats(options: Options) {
  const choices = [{ value: 'COUNT', label: label('yes') }];
  if (canExempt(options.values, options.post))
    choices.push({ value: 'EXEMPT', label: label('no') });
  const rows = [
    {
      ...field('seat', 'RadioGroup', { options: choices }),
      description: label('seatHint'),
    },
  ];
  return rows;
}

// 工资币种与单位和工资组一起变化。
export function unitText(group?: PayGroup) {
  const unit = groupUnit(group);
  if (!unit) return '';
  const currency =
    group?.currency === 'CNY' ? label('yuan') : (group?.currency ?? '');
  return label('amountUnit', { currency, period: label(unit) });
}

// 用工条件和工资的可见字段。
function workFields(options: Options) {
  const { values } = options;
  const kinds = ['FULL_TIME', 'PART_TIME', 'INTERN', 'LABOR'].map((value) => ({
    value,
    label: personnelLabel('relation', value),
  }));

  const full = values.employment === 'FULL_TIME';
  return [
    select('employment', kinds),
    field(
      'probationEnd',
      'DatePicker',
      { valueFormat: 'YYYY-MM-DD', disabled: !!values.noProbation },
      full && !values.noProbation,
    ),
    ...seats(options),
  ];
}

// 计薪字段跟随工资组候选，免试用只对全职开放。
export function payFields(options: Options) {
  const { values, groups } = options;
  const fields = workFields(options);
  const choices = groups.flatMap((g) =>
    g.group && g.name ? [{ value: g.group, label: g.name }] : [],
  );
  if (values.employment === 'FULL_TIME')
    fields.push(field('noProbation', 'Checkbox', {}, false));
  if (values.seat === 'EXEMPT')
    fields.push(field('exemptReason', 'Textarea', { maxlength: 500 }));
  // 输入框保留小数原文。
  const unit = unitText(groups.find((item) => item.group === values.payGroup));
  fields.push(
    select('payGroup', choices),
    // 还没选工资组时没有单位，不留空的后缀框。
    field('amount', 'Input', {
      inputmode: 'decimal',
      addonAfter: unit || undefined,
    }),
  );
  return allowed(fields, options);
}
