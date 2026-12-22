// 成员双向维护只影响当前目录关系，工作台业务授权另行核验。
export const memberMessages = {
  'zh-CN': {
    newGrant: '添加成员',
    adjustGrant: '调整范围',
    directoryHint: '仅维护目录关联',
    businessFirst:
      '选择人员后，核对业务范围和截止时间，确认一次即可。已有目录关联会保留。',
    inspectGrant: '核对实际权限与个人拒绝',
    inspectNote:
      '在期分配仍受个人拒绝、字段与流程限制。请在权限详情中按事项核对。',
    returnToGrants: '返回范围办理',
    linkOnly: '仅登记目录关系，不授予业务范围。',
    memberHint: '已关联目录',
    noLink: '未关联',
    directoryCheck: '展开目录维护',
    directoryExit: '返回业务授权',
    title: '角色成员',
    search: '搜索姓名或登录名',
    summary: '目录已关联 {count} 人',
    empty: '没有匹配的用户',
    close: '关闭',
    save: '保存变更',
    refresh: '刷新',
    back: '返回成员列表',
    business: '账套分配',
    admin: '管理员办理',
    preview: '预览影响',
    managed:
      '请通过 {name} 右侧的“调整范围”调整此角色，通用勾选不能变更该关系。',
    restricted: '{name} 的此项关系由账套分配维护，请联系有权管理该账套的人员。',
    businessHint:
      '勾选可维护通用角色。请通过“账套分配”调整业务范围和授权期限。',
    adminHint:
      '勾选状态仅供核对。请在目标用户右侧办理增设或撤销，交接时选择接任人。',
    bookHint: '请在目标用户右侧办理账套分配或撤回。',
    view: '当前只能查看成员。',
    protected: '系统保护',
    self: '本人',
    disabled: '账号停用',
    // 单次确认只针对一位账号持有人。
    assign: '将 {name} 加入此角色',
    revoke: '将 {name} 移出此角色',
    hint: '勾选加入角色，取消勾选移出。每次保存一位成员的变更。',
    saved: '成员关系已更新',
    failure: '暂时无法读取用户和角色，请刷新后核对。',
    conflict: '成员关系或版本已变化。请刷新后核对最新分配。',
    denied: '当前账号已无权管理此成员。',
    retry: '未能确认保存结果，请重试或刷新核对。',
    resend: '重试保存',
  },
  // 英文界面的列表与操作提示。
  'en-US': {
    newGrant: 'Add member',
    adjustGrant: 'Manage scope',
    directoryHint: 'Directory links only',
    businessFirst:
      'Choose a user, scope and end time. Confirm once. Existing directory links are preserved.',
    inspectGrant: 'Check access and personal denials',
    inspectNote:
      'Personal denials, field and workflow restrictions may apply. Check specific actions in access details.',
    returnToGrants: 'Back to scope',
    linkOnly: 'Directory membership alone does not grant business scope.',
    memberHint: 'Linked',
    noLink: 'Unlinked',
    directoryCheck: 'Manage directory links',
    directoryExit: 'Back to business access',
    title: 'Role members',
    search: 'Search name or username',
    summary: '{count} directory members',
    empty: 'No matching users',
    close: 'Close',
    save: 'Save change',
    refresh: 'Refresh',
    back: 'Back to members',
    business: 'Book assignments',
    admin: 'Manage administrator',
    preview: 'Preview impact',
    managed:
      'To change this role for {name}, use Manage scope instead of the general membership checkbox.',
    restricted:
      'This membership for {name} is controlled by book assignments. Contact an authorized administrator.',
    businessHint:
      'Checkboxes change general membership. Use Book assignments for scope and validity.',
    adminHint:
      'Checkboxes show current membership. Choose a user to add or remove an administrator. For handover, select the successor.',
    bookHint: 'Use Book assignments to grant or revoke access for a user.',
    view: 'Membership is read only.',
    protected: 'Protected',
    self: 'You',
    disabled: 'Inactive user',
    // 英文模式保留相同确认范围和失败策略。
    assign: 'Add {name} to this role',
    revoke: 'Remove {name} from this role',
    hint: 'Check to assign or uncheck to revoke. Save changes for one user at a time.',
    saved: 'Membership updated',
    failure: 'Could not load users and roles. Refresh to try again.',
    conflict:
      'Membership or version has changed. Refresh to review the latest assignments.',
    denied: 'You no longer have access to these members.',
    retry: 'Could not confirm the result. Retry or refresh to verify.',
    resend: 'Retry save',
  },
};
