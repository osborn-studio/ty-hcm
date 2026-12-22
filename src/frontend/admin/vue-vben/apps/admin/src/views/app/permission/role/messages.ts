// 抽屉使用当前应用语言，目录实体名称以服务端结果为准。
export const messages = {
  'zh-CN': {
    name: '角色名称',
    code: '角色编码',
    description: '角色说明',
    sortOrder: '排序',
    status: '状态',
    on: '启用',
    off: '停用',
    required: '请填写此项',
    permissions: '权限设置',
    descriptionHint: '填写角色的主要职责',
    // 关联选择和字段提示。
    hint: '勾选维护会同时选中查看。取消查看时，会一并撤销维护。',
    empty: '暂无可分配的权限',
    invalidCode: '编码不能包含空格或使用预留前缀',
    invalidName: '角色名称首尾不能有空格',
    affected: '已分配 {count} 人',
  },
  // 英文界面与中文使用同一组字段。
  'en-US': {
    name: 'Role name',
    code: 'Role code',
    description: 'Description',
    sortOrder: 'Sort order',
    status: 'Status',
    on: 'Enabled',
    off: 'Disabled',
    required: 'This field is required.',
    permissions: 'Permissions',
    descriptionHint: 'Describe this role',
    // 关联选择和字段提示。
    hint: 'Editing requires viewing. Removing view access also removes edit access.',
    empty: 'No permissions available.',
    invalidCode: 'Use a code without spaces or reserved prefixes.',
    invalidName: 'Enter a name without leading or trailing spaces.',
    affected: 'Assigned to {count} users',
  },
};
