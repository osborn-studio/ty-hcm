// Holo 组织与岗位抽屉的双语字段，不向应用全局注册额外词条。
import { positionTypes } from '../position/options';
import { orgTypes, statusOptions } from './options';

// 中文名称也用于目录列表，保证表格、搜索和编辑显示一致。
const kind = Object.fromEntries(
  [...orgTypes, ...positionTypes, ...statusOptions].map(({ label, value }) => [
    value,
    label,
  ]),
);

// 本地作用域按工作台语言同步切换。
export const messages = {
  'en-US': {
    // 联系方式与基本字段
    address: 'Address',
    companyInfo: 'Registration and contact details',
    description: 'Description',
    email: 'Email',
    emailError: 'Enter a valid email address',
    empty: 'No available options',
    headcount: 'Headcount',
    isLegalEntity: 'Legal entity',
    kind: {
      // Holo 组织类型
      COMMITTEE: 'Committee',
      COMPANY: 'Company',
      CONTRACT: 'Contract',
      DEPARTMENT: 'Department',
      DIVISION: 'Division',
      INTERN: 'Intern',
      LEAD: 'Lead',
      MANAGER: 'Manager',
      // 岗位类型与状态
      OFF: 'Disabled',
      ON: 'Enabled',
      OTHER: 'Other',
      PROJECT: 'Project',
      REGION: 'Regional center',
      REGULAR: 'Regular',
      TEAM: 'Team',
    },
    // 组织基本信息
    leader: 'Head',
    leaderHint: 'Search by name or username',
    orgCode: 'Organization code',
    orgName: 'Organization name',
    orgType: 'Organization type',
    orgUnit: 'Organization',
    parent: 'Parent organization',
    parentHint: 'Leave blank for a top-level organization',
    parentRequired: 'Select a parent organization',
    root: 'Top-level organization',
    rootHint:
      'You can update the company name here. The parent, code, type and status are fixed.',
    phone: 'Phone',
    // 岗位与通用校验
    positionCode: 'Position code',
    positionName: 'Position name',
    positionType: 'Position type',
    registrationNumber: 'Registration number',
    required: 'Enter {field}',
    select: 'Select {field}',
    sortOrder: 'Sort order',
    status: 'Status',
    taxId: 'Tax ID',
  },
  'zh-CN': {
    // 联系方式、编制与法定信息
    address: '联系地址',
    companyInfo: '登记与联系信息',
    description: '说明',
    email: '联系邮箱',
    emailError: '请输入有效的邮箱地址',
    empty: '暂无可选项',
    headcount: '编制人数',
    isLegalEntity: '法人单位',
    kind,
    // 组织基本信息
    leader: '负责人',
    leaderHint: '搜索姓名或登录名',
    orgCode: '组织编码',
    orgName: '组织名称',
    orgType: '组织类型',
    orgUnit: '所属组织',
    parent: '上级组织',
    parentHint: '留空即为顶级组织',
    parentRequired: '请选择上级组织',
    root: '企业顶级组织',
    rootHint: '可在此修改企业名称。顶级组织的上级、编码、类型和状态已锁定。',
    phone: '联系电话',
    // 岗位与通用校验
    positionCode: '岗位编码',
    positionName: '岗位名称',
    positionType: '岗位类型',
    registrationNumber: '注册登记号',
    required: '请输入{field}',
    select: '请选择{field}',
    sortOrder: '排序',
    status: '状态',
    taxId: '纳税人识别号',
  },
};
