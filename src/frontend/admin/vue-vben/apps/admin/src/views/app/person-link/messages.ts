// 对应员工的提交、待核清单和核对共用一组文案。reason 用在清单里，submit 用在提交页。
export const messages = {
  'zh-CN': {
    links: '待核对应',
    note: '账号对上哪名员工，这个人登录后就看到谁的资料。要由另一位系统管理员核对后才生效。',
    refresh: '重新读取',
    view: '查看哪些申请',
    open: '待核',
    done: '已处理',
    empty: '现在没有待核的对应申请。',
    emptyDone: '还没有处理过的对应申请。',
    // 申请内容
    bind: '首次对应',
    rebind: '换人',
    account: '账号',
    employee: '对应的员工',
    hidden: '看不到这名员工：不在你的花名册范围内，或已不在职。',
    previous: '原来对应的员工',
    previousHidden: '看不到姓名',
    source: '员工来自',
    roster: '花名册',
    list: '还没有档案的人',
    staffNo: '工号 {no}',
    impact: '通过后',
    impactDone: '通过时',
    revoke: '收回 {grants} 份授权和 {delegations} 份委托，旧登录会结束',
    revoked: '已收回 {grants} 份授权和 {delegations} 份委托，旧登录已结束',
    submitter: '提交人',
    submittedAt: '提交时间',
    reasonLabel: '原因',
    reviewer: '处理人',
    reviewedAt: '处理时间',
    reviewReason: '退回原因',
    unnamed: '名称暂时无法显示',
    differs: '账号显示名和员工姓名不同，请核对是不是同一个人。',
    mine: '这是你提交的，要由另一位系统管理员核对。需要改动时，可以撤回后重新提交。',
    state: {
      OPEN: '待核',
      APPROVED: '已通过',
      RETURNED: '已退回',
      WITHDRAWN: '已撤回',
    },
    // 核对
    approve: '核对并通过',
    approveNote:
      '通过后马上生效：这个人登录后看到的是下面这名员工的资料，旧登录会结束，原来的授权和委托会收回。',
    accept: '我核对过，账号和员工是同一个人',
    acceptIssue: '姓名不同，请先勾选确认是同一个人，再通过。',
    confirmApprove: '确认通过',
    approved: '已通过，对应马上生效。',
    return: '退回',
    returnNote: '退回后，账号、登录和权限都不变。提交人可以改好后重新提交。',
    returnReason: '退回原因（必填）',
    reasonIssue: '请写 1 至 500 字的原因。',
    confirmReturn: '确认退回',
    returned: '已退回，账号没有改动。',
    withdraw: '撤回',
    withdrawNote:
      '撤回后，这份申请不再核对，账号没有改动。仍然需要时要重新提交。',
    confirmWithdraw: '确认撤回',
    withdrawn: '已撤回，账号没有改动。',
    back: '返回',
    retryButton: '按原申请重试',
    // 提交
    link: '对应员工',
    change: '换人',
    who: '给哪个账号',
    now: '现在对应',
    nobody: '还没有对应员工',
    somebody: '已经对应了一名员工',
    find: '找员工',
    from: '从哪里找',
    query: '姓名或工号',
    search: '查找',
    people: '找到的员工',
    noPeople: '没有找到符合的员工。换个姓名或工号再找，也可以清空后看全部。',
    unread: '没有读到员工，请再找一次。',
    noName: '姓名看不到',
    noPlace: '没有门店和岗位资料',
    chosen: '已选',
    blocked: {
      LINKED: '已经对应了别的账号',
      LINKED_DISABLED: '对应的账号已停用，要先处理那个账号',
      PENDING: '已经有一份待核申请',
      NAME_HIDDEN: '你看不到这个人的姓名，不能选',
    },
    linkReason: '为什么要对应（必填）',
    linkReasonHint: '核对的人会看到，例如：新员工入职，开通账号。',
    personIssue: '请先选择一名员工。',
    next: '下一步：核对',
    check: '核对后提交',
    checkNote:
      '提交后要另一位系统管理员核对，通过了才生效。在那之前，现在登录和权限都不变。',
    after: '核对通过后',
    afterEnd: '旧登录会结束。',
    afterKeep: '现在没有分工。单独授予的权限和委托如果有，也会一起收回。',
    afterRevoke: '现有的 {grants} 份分工、单独授予的权限和委托会一起收回。',
    afterCount: '准确的数量在提交后的「待核对应」里写明。',
    send: '提交，等另一位核对',
    sent: '已提交，等另一位系统管理员核对',
    sentNote:
      '核对通过以前，这个账号的登录和权限都不变。需要改动时，到「待核对应」里撤回，再重新提交。',
    settled: '这份申请{state}',
    settledNote: '同一份申请已经处理过，没有再提交一份。',
    look: '查看待核对应',
    close: '关闭',
    reread: '重新读取账号',
    useList: '从还没有档案的人里找',
    stopped: '这个账号已停用，不能对应员工。请先在用户详情里启用。',
    accountUnread: '没有读到这个账号，请重新读取。',
    // 读取和提交的一般结果
    failed: '暂时无法读取待核对应，请重新读取。',
    denied: '你现在不能办理对应。需要系统管理员资格和用户维护权限。',
    switched: '账套已切换，原来的内容已清掉。请重新打开。',
    changed: '内容已变化，没有办理。',
    invalid: '填写的内容不符合要求，请检查后再试。',
    retry: '没有收到结果，可能已经办成。请按原申请重试，不会变成两份。',
    reloaded: '已重新读取清单。',
    // 清单里每个失败原因
    reason: {
      SESSION_INVALID: '登录已失效。请重新登录后再办理。',
      PERSON_LINK_FORBIDDEN:
        '你现在不能办理这份申请。需要系统管理员资格和用户维护权限，撤回只能由提交时用的账号办理。',
      PERSON_LINK_ROSTER:
        '你没有花名册的查看范围，核对不了这名员工。可以退回，或者请有范围的系统管理员通过。',
      PERSON_LINK_SAME_PERSON:
        '提交人和这名员工本人不能核对，认不出身份的管理员也不能。请由另一位系统管理员办理。',
      PERSON_LINK_INVALID: '填写的内容不符合要求。原因要写 1 至 500 字。',
      PERSON_LINK_NOT_FOUND:
        '没有找到这份申请或这个账号。请看最新的清单，还在时再办理。',
      PERSON_LINK_PERSON:
        '这名员工已离职、不在你的范围内，或者姓名看不到，不能通过。请退回，让提交人重新选人。',
      PERSON_LINK_ACCOUNT:
        '这个账号已停用，或提交以后有变化，不能通过。请退回，核实账号后重新提交。',
      PERSON_LINK_PENDING:
        '这个账号或这名员工还有另一份待核申请。请先处理那一份。',
      PERSON_LINK_TAKEN:
        '这名员工已经对应了别的账号，不能通过。请退回，让提交人核实。',
      PERSON_LINK_SUBMITTER:
        '提交人的身份或管理员资格有变化，不能通过。请退回，由现在的系统管理员重新提交。',
      PERSON_LINK_CONFLICT:
        '你看到的内容已经变化，没有办理。请按最新的内容重新核对。',
      PERSON_LINK_NAME:
        '账号显示名和员工姓名不同。核对是同一个人后，先勾选再通过。',
      PERSON_LINK_CLOSED: '这份申请已经处理过了。结果在「已处理」里。',
      ACCOUNT_LAST_ADMIN:
        '通过后会没有系统管理员，所以不能通过。请先增设另一位系统管理员。',
      PERSON_LINK_UNAVAILABLE:
        '系统暂时办不了，资料没有改动。填写的内容还在，请稍后再试。',
    },
    // 提交页里每个失败原因
    submit: {
      SESSION_INVALID: '登录已失效，没有提交。请重新登录后再填一次。',
      PERSON_LINK_FORBIDDEN:
        '你现在不能提交对应。需要系统管理员资格和用户维护权限，请联系系统管理员。',
      PERSON_LINK_ROSTER:
        '你没有花名册的查看范围，不能从花名册里选人。可以从「还没有档案的人」里找，或者请有范围的系统管理员提交。',
      PERSON_LINK_SAME_PERSON:
        '你和这份申请里的人是同一个人，不能自己办。请由另一位系统管理员提交。',
      PERSON_LINK_INVALID:
        '填写的内容不符合要求，没有提交。请检查选的员工，原因写 1 至 500 字。',
      PERSON_LINK_NOT_FOUND:
        '没有找到这个账号，可能已经删除。请关闭后刷新用户列表。',
      PERSON_LINK_PERSON:
        '选的员工已离职、不在你的范围内，或者选择已经过期，没有提交。已重新查找，请再选一次，原因还在。',
      PERSON_LINK_ACCOUNT:
        '这个账号刚刚有变化或已停用，没有提交。选的员工和原因还在，请先重新读取账号。',
      PERSON_LINK_PENDING:
        '这个账号或这名员工已经有一份待核申请，没有再提交。请先看那一份，或者换一名员工。',
      PERSON_LINK_TAKEN:
        '这名员工刚刚对应了别的账号，没有提交。已重新查找，请换一名员工，原因还在。',
      PERSON_LINK_SUBMITTER:
        '你的身份或管理员资格刚刚有变化，没有提交。请重新登录后再试。',
      PERSON_LINK_CONFLICT:
        '内容和上一次提交的不一样，没有提交。请再核对一遍，然后重新提交。',
      PERSON_LINK_NAME:
        '账号显示名和员工姓名不同，没有提交。请核对是不是选错了人，再重新提交。',
      PERSON_LINK_CLOSED:
        '这份申请已经处理过了，没有再提交。结果在「待核对应」的「已处理」里。',
      ACCOUNT_LAST_ADMIN:
        '换人后会没有系统管理员，没有提交。请先增设另一位系统管理员，再来换人。',
      PERSON_LINK_UNAVAILABLE:
        '系统暂时办不了，资料没有改动，也没有提交。填写的内容还在，请稍后再提交。',
    },
  },
  'en-US': {
    links: 'Pending links',
    note: 'The linked employee decides whose records a person sees after signing in. Another system administrator must check each link before it takes effect.',
    refresh: 'Reload',
    view: 'Which requests to show',
    open: 'Pending',
    done: 'Handled',
    empty: 'There are no pending links.',
    emptyDone: 'No link request has been handled yet.',
    // 申请内容
    bind: 'First link',
    rebind: 'Change of person',
    account: 'Account',
    employee: 'Employee to link',
    hidden:
      'You cannot see this employee: outside your roster scope, or no longer employed.',
    previous: 'Previously linked employee',
    previousHidden: 'Name not visible to you',
    source: 'Employee found in',
    roster: 'Roster',
    list: 'People without a record',
    staffNo: 'Staff no. {no}',
    impact: 'After approval',
    impactDone: 'At approval',
    revoke:
      '{grants} grants and {delegations} delegations will be revoked, existing sign-ins will end',
    revoked:
      '{grants} grants and {delegations} delegations were revoked, existing sign-ins ended',
    submitter: 'Submitted by',
    submittedAt: 'Submitted at',
    reasonLabel: 'Reason',
    reviewer: 'Handled by',
    reviewedAt: 'Handled at',
    reviewReason: 'Reason for return',
    unnamed: 'Name temporarily unavailable',
    differs:
      'The account display name differs from the employee name. Check that they are the same person.',
    mine: 'You submitted this, so another system administrator must check it. To change it, withdraw it and submit again.',
    state: {
      OPEN: 'Pending',
      APPROVED: 'Approved',
      RETURNED: 'Returned',
      WITHDRAWN: 'Withdrawn',
    },
    // 核对
    approve: 'Check and approve',
    approveNote:
      'This takes effect at once: the person will see the records of the employee below, existing sign-ins will end, and existing grants and delegations will be revoked.',
    accept:
      'I have checked that the account and the employee are the same person',
    acceptIssue:
      'The names differ. Tick the box to confirm they are the same person first.',
    confirmApprove: 'Confirm approval',
    approved: 'Approved. The link is now in effect.',
    return: 'Return',
    returnNote:
      'The account, sign-ins and permissions stay unchanged. The submitter can correct it and submit again.',
    returnReason: 'Reason for return (required)',
    reasonIssue: 'Enter a reason of 1 to 500 characters.',
    confirmReturn: 'Confirm return',
    returned: 'Returned. The account was not changed.',
    withdraw: 'Withdraw',
    withdrawNote:
      'This request will no longer be checked and the account stays unchanged. Submit again if it is still needed.',
    confirmWithdraw: 'Confirm withdrawal',
    withdrawn: 'Withdrawn. The account was not changed.',
    back: 'Back',
    retryButton: 'Retry the same request',
    // 提交
    link: 'Link employee',
    change: 'Change person',
    who: 'For which account',
    now: 'Linked now',
    nobody: 'No employee linked yet',
    somebody: 'Already linked to an employee',
    find: 'Find the employee',
    from: 'Where to look',
    query: 'Name or staff number',
    search: 'Search',
    people: 'Employees found',
    noPeople:
      'No matching employee. Try another name or staff number, or clear the box to see everyone.',
    unread: 'Employees could not be loaded. Search again.',
    noName: 'Name not visible to you',
    noPlace: 'No store or position on record',
    chosen: 'Selected',
    blocked: {
      LINKED: 'Already linked to another account',
      LINKED_DISABLED:
        'Linked to a disabled account, which must be handled first',
      PENDING: 'Already has a pending request',
      NAME_HIDDEN: 'You cannot see the name, so this person cannot be selected',
    },
    linkReason: 'Why link them (required)',
    linkReasonHint:
      'The reviewer will see this, for example: new employee, opening an account.',
    personIssue: 'Select an employee first.',
    next: 'Next: check',
    check: 'Check and submit',
    checkNote:
      'Another system administrator must check this before it takes effect. Until then, sign-ins and permissions stay unchanged.',
    after: 'Once approved',
    afterEnd: 'Existing sign-ins will end.',
    afterKeep:
      'There are no role assignments now. Any separate permissions and delegations will be revoked too.',
    afterRevoke:
      'The {grants} current role assignments, separate permissions and delegations will be revoked together.',
    afterCount:
      'The exact numbers are shown under Pending links after you submit.',
    send: 'Submit for checking',
    sent: 'Submitted, waiting for another system administrator',
    sentNote:
      'Sign-ins and permissions stay unchanged until it is approved. To change it, withdraw it under Pending links and submit again.',
    settled: 'This request: {state}',
    settledNote:
      'The same request was already handled, so no second one was submitted.',
    look: 'View pending links',
    close: 'Close',
    reread: 'Reload the account',
    useList: 'Look among people without a record',
    stopped:
      'This account is disabled and cannot be linked. Enable it in the user details first.',
    accountUnread: 'The account could not be loaded. Please reload it.',
    // 读取和提交的一般结果
    failed: 'Unable to load pending links. Please reload.',
    denied:
      'You cannot handle links now. It requires system administrator and user maintenance permissions.',
    switched:
      'The book has changed and the content was cleared. Open it again.',
    changed: 'The content has changed and nothing was done.',
    invalid: 'Some of the input is not valid. Check it and try again.',
    retry:
      'No response received; it may already be done. Retry the same request, it will not be duplicated.',
    reloaded: 'The list was reloaded.',
    // 清单里每个失败原因
    reason: {
      SESSION_INVALID: 'Your sign-in has expired. Sign in again to continue.',
      PERSON_LINK_FORBIDDEN:
        'You cannot handle this request now. It requires system administrator and user maintenance permissions; only the submitting account can withdraw it.',
      PERSON_LINK_ROSTER:
        'You have no roster scope, so you cannot check this employee. Return it, or ask a system administrator with the scope to approve it.',
      PERSON_LINK_SAME_PERSON:
        'The submitter, the employee and administrators who cannot be identified may not check this. Ask another system administrator.',
      PERSON_LINK_INVALID:
        'Some of the input is not valid. The reason must have 1 to 500 characters.',
      PERSON_LINK_NOT_FOUND:
        'The request or the account was not found. Check the latest list before continuing.',
      PERSON_LINK_PERSON:
        'The employee has left, is outside your scope, or the name is not visible. Return it so that the submitter can choose again.',
      PERSON_LINK_ACCOUNT:
        'The account is disabled or changed after submission. Return it, check the account, and submit again.',
      PERSON_LINK_PENDING:
        'This account or employee has another pending request. Handle that one first.',
      PERSON_LINK_TAKEN:
        'The employee is already linked to another account. Return it so that the submitter can check.',
      PERSON_LINK_SUBMITTER:
        'The identity or administrator status of the submitter has changed. Return it; a current system administrator must submit again.',
      PERSON_LINK_CONFLICT:
        'What you saw has changed and nothing was done. Check the latest content again.',
      PERSON_LINK_NAME:
        'The display name differs from the employee name. Check they are the same person and tick the box before approving.',
      PERSON_LINK_CLOSED:
        'This request was already handled. The result is under Handled.',
      ACCOUNT_LAST_ADMIN:
        'This would leave no system administrator, so it cannot be approved. Add another system administrator first.',
      PERSON_LINK_UNAVAILABLE:
        'The system cannot do this right now and nothing was changed. Your input is kept; try again later.',
    },
    // 提交页里每个失败原因
    submit: {
      SESSION_INVALID:
        'Your sign-in has expired and nothing was submitted. Sign in and fill it in again.',
      PERSON_LINK_FORBIDDEN:
        'You cannot submit links now. It requires system administrator and user maintenance permissions; contact a system administrator.',
      PERSON_LINK_ROSTER:
        'You have no roster scope, so you cannot select from the roster. Look among people without a record, or ask a system administrator with the scope.',
      PERSON_LINK_SAME_PERSON:
        'You are the same person as in this request and cannot handle it yourself. Ask another system administrator to submit it.',
      PERSON_LINK_INVALID:
        'Some of the input is not valid and nothing was submitted. Check the employee, and enter a reason of 1 to 500 characters.',
      PERSON_LINK_NOT_FOUND:
        'The account was not found and may have been deleted. Close this and refresh the user list.',
      PERSON_LINK_PERSON:
        'The employee has left, is outside your scope, or the selection expired. Nothing was submitted. Select again; your reason is kept.',
      PERSON_LINK_ACCOUNT:
        'The account has just changed or been disabled, so nothing was submitted. Your employee and reason are kept; reload the account first.',
      PERSON_LINK_PENDING:
        'This account or employee already has a pending request, so nothing was submitted. View that one first, or select another employee.',
      PERSON_LINK_TAKEN:
        'The employee was just linked to another account, so nothing was submitted. Select another employee; your reason is kept.',
      PERSON_LINK_SUBMITTER:
        'Your identity or administrator status has just changed, so nothing was submitted. Sign in again and retry.',
      PERSON_LINK_CONFLICT:
        'The content differs from the last submission, so nothing was submitted. Check it again and resubmit.',
      PERSON_LINK_NAME:
        'The display name differs from the employee name, so nothing was submitted. Check the selection and submit again.',
      PERSON_LINK_CLOSED:
        'This request was already handled, so nothing was submitted. The result is under Handled in Pending links.',
      ACCOUNT_LAST_ADMIN:
        'This change would leave no system administrator, so nothing was submitted. Add another system administrator first.',
      PERSON_LINK_UNAVAILABLE:
        'The system cannot do this right now. Nothing was changed or submitted. Your input is kept; submit again later.',
    },
  },
};
