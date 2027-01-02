// 待核授权的入口、清单、核准和放弃共用同一组文案。
export const messages = {
  'zh-CN': {
    holds: '待核授权',
    note: '下面的授权还没有生效，要由另一位系统管理员核准。',
    empty: '现在没有待核的授权。',
    refresh: '重新读取',
    // 申请内容
    scoped: '角色范围',
    direct: '个人授权',
    user: '给谁',
    role: '角色',
    range: '事项和对象',
    roleOnly: '只分配角色，不含数据范围',
    noObjects: '没有选择对象',
    dates: '业务日期',
    to: '至',
    from: '生效时刻',
    immediately: '核准后立即生效',
    passed: '核准后立即生效，原定时刻已过',
    colon: '：',
    comma: '、',
    until: '截止时刻（不含）',
    reason: '申请原因',
    applied: '申请人',
    at: '申请时间',
    unnamed: '名称暂时无法显示',
    replaces:
      '这个人已有这个角色。核准后以本次申请的范围为准，原来的范围不再保留。',
    // 不能核准的原因
    lone: '只有一位系统管理员，暂时无人可以核准。',
    selfInitiator: '这份申请是你提交的，要由另一位系统管理员核准。',
    selfRecipient: '这份授权是给你的，要由另一位系统管理员核准。',
    actorUnknown: '暂时无法确认你的账号，不能核准。请刷新页面。',
    nameless: '有名称暂时无法显示，不能核准。请重新读取后再核对。',
    // 核准
    approve: '核准',
    fill: '填写核准依据',
    proof: '核准件编号',
    proofHint:
      '填写纸质或线上核准件的编号。以字母或数字开头，可以用字母、数字和 _ . : / -，最多 128 个字符。',
    basis: '离职时怎么处理',
    independent: '独立授权',
    independentNote: '离职时不会自动收回，需要有人手动撤销。',
    work: '对应的工作',
    workNote: '选中的工作全部结束后，这份授权自动失效。',
    noJobs:
      '没有可以选择的工作：这个人没有人事档案，或在授权生效时没有在职的工作。',
    jobs: '选择工作（可多选）',
    sameName: '公司名称相同，无法区分',
    next: '下一步：核对范围',
    check: '核对后核准',
    checkNote: '核准后不能修改。请逐项核对，和核准件一致再确认。',
    confirmApprove: '确认核准',
    approved: '已核准，授权按申请的时刻生效。',
    // 填写问题
    proofIssue: '请填写正确的核准件编号。',
    basisIssue: '请在「独立授权」和「对应的工作」中选择一种依据。',
    jobsIssue: '请至少选择一份工作。',
    // 放弃
    drop: '放弃申请',
    dropNote: '放弃后，这份申请不能再核准。仍然需要这项授权时，要重新申请。',
    confirmDrop: '确认放弃',
    dropped: '已放弃这份申请，没有授予任何权限。',
    back: '返回',
    retryButton: '按原申请重试',
    // 读取和提交结果
    failed: '暂时无法读取待核授权，请重新读取。',
    denied:
      '你不能办理这份申请。需要系统管理员权限，申请人、受让人和他们的其他账号不能核准。',
    switched: '账套已切换，请重新读取。',
    changed: '内容已变化，已重新读取。请按最新的清单核对。',
    invalid: '核准依据没有通过核对，请检查编号和所选的工作。',
    retry: '没有收到结果，请按原申请重试。重试不会重复生效。',
  },
  'en-US': {
    holds: 'Pending grants',
    note: 'These grants are not in effect. Another system administrator must approve them.',
    empty: 'There are no pending grants.',
    refresh: 'Reload',
    // 申请内容
    scoped: 'Role scope',
    direct: 'Direct grant',
    user: 'Recipient',
    role: 'Role',
    range: 'Items and objects',
    roleOnly: 'Role only, no data scope',
    noObjects: 'No object selected',
    dates: 'Business dates',
    to: 'to',
    from: 'Start time',
    immediately: 'Immediately after approval',
    passed: 'Immediately after approval, the requested time has passed',
    colon: ': ',
    comma: ', ',
    until: 'End time (exclusive)',
    reason: 'Reason',
    applied: 'Requested by',
    at: 'Requested at',
    unnamed: 'Name temporarily unavailable',
    replaces:
      'This person already has this role. Approval replaces the existing scope with the one requested here.',
    // 不能核准的原因
    lone: 'There is only one system administrator, so nobody can approve this yet.',
    selfInitiator:
      'You submitted this request. Another system administrator must approve it.',
    selfRecipient:
      'This grant is for you. Another system administrator must approve it.',
    actorUnknown: 'Your account cannot be verified. Refresh the page.',
    nameless:
      'Some names are unavailable, so this cannot be approved. Reload and review again.',
    // 核准
    approve: 'Approve',
    fill: 'Approval basis',
    proof: 'Approval document number',
    proofHint:
      'Enter the number of the paper or online approval. Start with a letter or digit, then use letters, digits and _ . : / - (128 characters at most).',
    basis: 'What happens when the person leaves',
    independent: 'Independent grant',
    independentNote:
      'It is not revoked when the person leaves. Someone must revoke it manually.',
    work: 'Linked jobs',
    workNote: 'It ends automatically once all selected jobs have ended.',
    noJobs:
      'No job can be selected: this person has no personnel record, or no active job when the grant starts.',
    jobs: 'Select jobs (one or more)',
    sameName: 'Same company name, cannot be told apart',
    next: 'Next: review scope',
    check: 'Review and approve',
    checkNote:
      'This cannot be changed after approval. Check every item against the approval document.',
    confirmApprove: 'Confirm approval',
    approved: 'Approved. The grant starts at the requested time.',
    // 填写问题
    proofIssue: 'Enter a valid approval document number.',
    basisIssue: 'Select either an independent grant or linked jobs.',
    jobsIssue: 'Select at least one job.',
    // 放弃
    drop: 'Discard request',
    dropNote:
      'A discarded request can no longer be approved. Submit a new request if the grant is still needed.',
    confirmDrop: 'Confirm discard',
    dropped: 'Request discarded. Nothing was granted.',
    back: 'Back',
    retryButton: 'Retry the same request',
    // 读取和提交结果
    failed: 'Unable to load pending grants. Please reload.',
    denied:
      'You cannot handle this request. It requires a system administrator other than the requester, the recipient and their other accounts.',
    switched: 'The book has changed. Please reload.',
    changed:
      'The request has changed and the list was reloaded. Review it again.',
    invalid: 'The approval basis was rejected. Check the number and the jobs.',
    retry:
      'No response received. Retry the same request; it will not be applied twice.',
  },
};
