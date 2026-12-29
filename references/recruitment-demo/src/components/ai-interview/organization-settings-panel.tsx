/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useMemo, useState } from 'react';
import {
  Building2, Check, ChevronRight, Eye, MoveRight, Plus, Save, ShieldCheck,
  Trash2, UserRoundPlus, Users, X
} from 'lucide-react';
import {
  OrganizationDepartment, OrganizationMember, OrganizationMemberPermissions, OrganizationSettings
} from './interview-types';
import {
  BUSINESS_INTERVIEW_PERMISSIONS, DEFAULT_MEMBER_PERMISSIONS, HR_FULL_PERMISSIONS,
  ORGANIZATION_STORAGE_KEY, readOrganization
} from './organization-data';

const PERMISSION_ITEMS: Array<{ key: keyof OrganizationMemberPermissions; label: string; effect: string }> = [
  { key: 'manageOrganization', label: '组织架构管理', effect: '可见“设置 → 组织结构”，可增删部门、移动成员、分配权限' },
  { key: 'manageJobs', label: '岗位管理', effect: '可见岗位管理，可编辑 JD、招聘流程和岗位规则' },
  { key: 'manageTalent', label: '企业人才库', effect: '可见企业人才库，可筛选、绑定岗位和批量推进' },
  { key: 'manageInterview', label: '面试记录', effect: '可见面试记录，可进入有权限的面试及提交评价' },
  { key: 'manageSchedule', label: '面试日历', effect: '可见日历，可设置可预约时间、改期和更换面试官' },
  { key: 'businessReview', label: '业务简历筛选', effect: '可处理“业务部门简历筛选”节点并提交业务反馈' },
  { key: 'sendOffer', label: 'Offer 操作', effect: '可执行 Offer 发送、撤回和候选人结果通知' }
];

function permissionPreset(member: OrganizationMember, value: OrganizationSettings) {
  const department = value.departments.find((item) => item.id === member.departmentId);
  const isHr = /hr|招聘|人力/i.test(`${member.title} ${department?.name || ''}`);
  return isHr ? HR_FULL_PERMISSIONS : BUSINESS_INTERVIEW_PERMISSIONS;
}

export default function OrganizationSettingsPanel() {
  const initial = readOrganization();
  const [value, setValue] = useState<OrganizationSettings>(initial);
  const [saved, setSaved] = useState(false);
  const [selectedDeptId, setSelectedDeptId] = useState(() => initial.departments.find((item) => item.level === 1)?.id || '');
  const [permissionMemberId, setPermissionMemberId] = useState<string>('');
  const [statusText, setStatusText] = useState('');

  const selectedDepartment = value.departments.find((item) => item.id === selectedDeptId) || value.departments[0];
  const childDepartments = useMemo(
    () => value.departments.filter((item) => item.parentId === selectedDepartment?.id),
    [value.departments, selectedDepartment?.id]
  );
  const visibleDepartmentIds = useMemo(() => {
    if (!selectedDepartment) return new Set<string>();
    if (selectedDepartment.level === 2) return new Set([selectedDepartment.id]);
    return new Set([selectedDepartment.id, ...value.departments.filter((item) => item.parentId === selectedDepartment.id).map((item) => item.id)]);
  }, [selectedDepartment, value.departments]);
  const visibleMembers = useMemo(
    () => value.members.filter((member) => visibleDepartmentIds.has(member.departmentId)),
    [value.members, visibleDepartmentIds]
  );
  const permissionMember = value.members.find((item) => item.id === permissionMemberId);

  const save = () => {
    localStorage.setItem(ORGANIZATION_STORAGE_KEY, JSON.stringify(value));
    setSaved(true);
    setStatusText('组织结构与权限已保存');
    window.dispatchEvent(new CustomEvent('s-ai-organization:changed'));
    window.setTimeout(() => setSaved(false), 1800);
  };

  const updateDepartment = (id: string, patch: Partial<OrganizationDepartment>) => {
    setValue((previous) => ({
      ...previous,
      departments: previous.departments.map((item) => item.id === id ? { ...item, ...patch } : item)
    }));
  };

  const updateMember = (id: string, patch: Partial<OrganizationMember>) => {
    setValue((previous) => ({
      ...previous,
      members: previous.members.map((item) => item.id === id ? { ...item, ...patch } : item)
    }));
  };

  const addTopDepartment = () => {
    const next: OrganizationDepartment = { id: `dept-${Date.now()}`, name: '新部门', level: 1 };
    setValue((previous) => ({ ...previous, departments: [...previous.departments, next] }));
    setSelectedDeptId(next.id);
    setStatusText('已新增一级部门，可直接修改名称');
  };

  const addChildDepartment = () => {
    if (!selectedDepartment) return;
    const parentId = selectedDepartment.level === 1 ? selectedDepartment.id : selectedDepartment.parentId;
    if (!parentId) return;
    const next: OrganizationDepartment = { id: `dept-${Date.now()}`, name: '新子部门', level: 2, parentId };
    setValue((previous) => ({ ...previous, departments: [...previous.departments, next] }));
    setSelectedDeptId(next.id);
    setStatusText('已新增子部门，可直接修改名称或移动到其他一级部门');
  };

  const addMember = () => {
    const target = selectedDepartment?.level === 2 ? selectedDepartment : childDepartments[0] || selectedDepartment;
    if (!target) return;
    const isHr = /人力|招聘|hr/i.test(`${target.name} ${value.departments.find((item) => item.id === target.parentId)?.name || ''}`);
    const next: OrganizationMember = {
      id: `member-${Date.now()}`,
      name: '新成员',
      email: `member${String(Date.now()).slice(-4)}@example.invalid`,
      phone: '',
      title: isHr ? 'HR' : '成员',
      departmentId: target.id,
      employmentStatus: 'active',
      canInterview: false,
      permissions: { ...DEFAULT_MEMBER_PERMISSIONS }
    };
    setValue((previous) => ({ ...previous, members: [...previous.members, next] }));
    setPermissionMemberId(next.id);
    setStatusText('新成员已加入当前部门；请编辑姓名并由 HR 分配所需权限');
  };

  const deleteMember = (member: OrganizationMember) => {
    if (!window.confirm(`确认删除成员“${member.name}”吗？删除后该成员将不再进入面试官池。`)) return;
    setValue((previous) => ({ ...previous, members: previous.members.filter((item) => item.id !== member.id) }));
    if (permissionMemberId === member.id) setPermissionMemberId('');
    setStatusText(`已删除成员：${member.name}`);
  };

  const deleteSelectedDepartment = () => {
    if (!selectedDepartment || value.departments.length <= 1) return;
    const subtreeIds = new Set([selectedDepartment.id, ...value.departments.filter((item) => item.parentId === selectedDepartment.id).map((item) => item.id)]);
    const affectedMembers = value.members.filter((member) => subtreeIds.has(member.departmentId));
    const fallback = selectedDepartment.parentId
      ? value.departments.find((item) => item.id === selectedDepartment.parentId)
      : value.departments.find((item) => item.level === 1 && item.id !== selectedDepartment.id);
    if (!fallback) {
      alert('至少需要保留一个可承接成员的部门。');
      return;
    }
    if (!window.confirm(`确认删除“${selectedDepartment.name}”吗？\n${affectedMembers.length ? `该部门下 ${affectedMembers.length} 位成员将自动移动到“${fallback.name}”。` : '当前没有成员需要迁移。'}`)) return;
    setValue((previous) => ({
      ...previous,
      departments: previous.departments.filter((item) => !subtreeIds.has(item.id)),
      members: previous.members.map((member) => subtreeIds.has(member.departmentId) ? { ...member, departmentId: fallback.id } : member)
    }));
    setSelectedDeptId(fallback.id);
    setStatusText(`已删除部门并迁移成员到：${fallback.name}`);
  };

  const departmentMemberCount = (department: OrganizationDepartment) => {
    const ids = department.level === 1
      ? new Set([department.id, ...value.departments.filter((item) => item.parentId === department.id).map((item) => item.id)])
      : new Set([department.id]);
    return value.members.filter((member) => ids.has(member.departmentId)).length;
  };

  const permissionSummary = (member: OrganizationMember) => {
    const permissions = member.permissions || permissionPreset(member, value);
    return PERMISSION_ITEMS.filter((item) => permissions[item.key]).map((item) => item.label);
  };

  return <div className="space-y-5">
    <div className="flex flex-wrap items-center justify-between gap-4 border-b border-gray-100 pb-4">
      <div>
        <h3 className="text-base font-bold text-gray-950">组织结构与人员权限</h3>
        <p className="mt-1 text-xs text-gray-500">HR 统一维护部门、成员、面试资格与系统权限。业务人员不提供自助注册，由 HR 录入姓名、手机号和所属部门创建账号，首次用验证码登录后设置密码。</p>
      </div>
      <div className="flex items-center gap-2">
        {statusText && <span className="hidden rounded-lg bg-emerald-50 px-3 py-2 text-xs font-bold text-emerald-700 lg:inline">{statusText}</span>}
        <button onClick={save} className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-5 py-2.5 text-xs font-bold text-white hover:bg-blue-700">
          <Save className="h-4 w-4" />{saved ? '已保存' : '保存设置'}
        </button>
      </div>
    </div>

    <div className="grid grid-cols-1 gap-4 xl:grid-cols-[300px_minmax(0,1fr)]">
      <aside className="rounded-2xl border border-slate-200 bg-white p-3 shadow-sm">
        <div className="flex items-center justify-between px-2 py-2">
          <div className="flex items-center gap-2"><Building2 className="h-4 w-4 text-blue-600"/><span className="text-sm font-bold text-slate-900">部门结构</span></div>
          <button onClick={addTopDepartment} className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-bold text-slate-600 hover:border-blue-200 hover:text-blue-600">+ 部门</button>
        </div>
        <div className="mt-2 space-y-2">
          {value.departments.filter((item) => item.level === 1).map((parent) => <div key={parent.id}>
            <button onClick={() => setSelectedDeptId(parent.id)} className={`flex w-full items-center justify-between rounded-xl px-3 py-2.5 text-left transition ${selectedDeptId === parent.id ? 'bg-blue-50 text-blue-700 ring-1 ring-blue-100' : 'text-slate-700 hover:bg-slate-50'}`}>
              <span className="text-sm font-bold">{parent.name}</span><span className="text-xs text-slate-400">{departmentMemberCount(parent)} 人</span>
            </button>
            <div className="ml-3 mt-1 space-y-1 border-l border-slate-200 pl-2">
              {value.departments.filter((item) => item.parentId === parent.id).map((child) => <button key={child.id} onClick={() => setSelectedDeptId(child.id)} className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-left transition ${selectedDeptId === child.id ? 'bg-blue-50 text-blue-700' : 'text-slate-600 hover:bg-slate-50'}`}>
                <span className="flex items-center gap-1.5 text-xs font-semibold"><ChevronRight className="h-3 w-3"/>{child.name}</span><span className="text-xs text-slate-400">{departmentMemberCount(child)}</span>
              </button>)}
            </div>
          </div>)}
        </div>
      </aside>

      <main className="space-y-4">
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="min-w-[260px] flex-1">
              <p className="text-xs font-semibold text-blue-600">当前编辑部门</p>
              <input
                value={selectedDepartment?.name || ''}
                onChange={(event) => selectedDepartment && updateDepartment(selectedDepartment.id, { name: event.target.value })}
                className="mt-1 w-full max-w-md rounded-lg border border-transparent bg-transparent px-2 py-1 text-xl font-black text-slate-950 outline-none hover:border-slate-200 focus:border-blue-300 focus:bg-blue-50/30"
                aria-label="部门名称"
              />
              <p className="mt-1 text-xs text-slate-500">成员 {visibleMembers.length} 人 · 可参与面试 {visibleMembers.filter((member) => member.employmentStatus === 'active' && member.canInterview !== false).length} 人</p>
              {selectedDepartment?.level === 2 && <label className="mt-3 inline-flex items-center gap-2 text-xs font-bold text-slate-600">
                <MoveRight className="h-4 w-4 text-slate-400"/>移动到一级部门
                <select
                  value={selectedDepartment.parentId || ''}
                  onChange={(event) => updateDepartment(selectedDepartment.id, { parentId: event.target.value })}
                  className="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs outline-none"
                >
                  {value.departments.filter((item) => item.level === 1).map((department) => <option key={department.id} value={department.id}>{department.name}</option>)}
                </select>
              </label>}
            </div>
            <div className="flex flex-wrap gap-2">
              <button onClick={addChildDepartment} className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-700"><Plus className="h-3.5 w-3.5"/>添加子部门</button>
              <button onClick={addMember} className="inline-flex items-center gap-1.5 rounded-xl bg-blue-600 px-3 py-2 text-xs font-bold text-white"><UserRoundPlus className="h-3.5 w-3.5"/>添加成员</button>
              <button onClick={deleteSelectedDepartment} disabled={value.departments.length <= 1} className="inline-flex items-center gap-1.5 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs font-bold text-rose-700 disabled:opacity-40"><Trash2 className="h-3.5 w-3.5"/>删除部门</button>
            </div>
          </div>
        </section>

        <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
          <div className="mb-3 flex items-center justify-between gap-3">
            <div className="flex items-center gap-2"><Users className="h-4 w-4 text-blue-600"/><span className="text-sm font-bold text-slate-900">部门成员</span></div>
            <span className="text-xs text-slate-400">姓名、手机号、部门、状态、面试官资格和权限均可再次修改</span>
          </div>
          <div className="mb-3 rounded-xl border border-blue-100 bg-blue-50/60 px-3 py-2 text-xs leading-5 text-blue-700">业务账号由 HR 统一开通：点击“添加成员” → 填写姓名、手机号并选择所属部门 → 点击“编辑权限”应用业务面试官权限。业务人员无需注册，使用 HR 录入的姓名和手机号即可登录；简历仍需 HR 单独指定推送后才可查阅。</div>
          <div className="overflow-x-auto rounded-xl border border-slate-200">
            <div className="min-w-[1080px]">
              <div className="grid grid-cols-[1.2fr_150px_1.05fr_100px_140px_180px_70px] bg-slate-50 px-4 py-3 text-xs font-bold text-slate-500">
                <span>姓名 / 邮箱</span><span>绑定手机号</span><span>所属部门</span><span>状态</span><span>面试官资格</span><span>系统权限</span><span>操作</span>
              </div>
              <div className="divide-y divide-slate-100">
                {visibleMembers.map((member) => {
                  const summary = permissionSummary(member);
                  return <div key={member.id} className="grid grid-cols-[1.2fr_150px_1.05fr_100px_140px_180px_70px] items-center gap-3 px-4 py-3 text-xs">
                    <div className="space-y-1.5">
                      <input value={member.name} onChange={(event) => updateMember(member.id, { name: event.target.value })} className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-bold text-slate-900 outline-none focus:border-blue-300" placeholder="输入成员姓名" />
                      <input value={member.email} onChange={(event) => updateMember(member.id, { email: event.target.value })} className="w-full rounded-lg border border-slate-100 px-2.5 py-1.5 text-xs text-slate-500 outline-none focus:border-blue-200" placeholder="企业邮箱" />
                    </div>
                    <input value={member.phone || ''} onChange={(event) => updateMember(member.id, { phone: event.target.value.replace(/\D/g, '').slice(0, 11) })} className="rounded-lg border border-slate-200 px-2.5 py-2 text-xs outline-none focus:border-blue-300" placeholder="业务账号手机号" />
                    <select value={member.departmentId} onChange={(event) => updateMember(member.id, { departmentId: event.target.value })} className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-xs outline-none">
                      {value.departments.map((department) => <option key={department.id} value={department.id}>{department.level === 2 ? `└ ${department.name}` : department.name}</option>)}
                    </select>
                    <select value={member.employmentStatus} onChange={(event) => updateMember(member.id, { employmentStatus: event.target.value as OrganizationMember['employmentStatus'] })} className="rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-xs outline-none">
                      <option value="active">在职</option><option value="onboarding">待入职</option><option value="offboarding">待离职</option>
                    </select>
                    <label className={`inline-flex cursor-pointer items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs font-bold ${member.canInterview !== false ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-slate-200 bg-slate-50 text-slate-400'}`}>
                      <span>{member.canInterview !== false ? '可参与面试' : '不可面试'}</span><input type="checkbox" checked={member.canInterview !== false} onChange={(event) => updateMember(member.id, { canInterview: event.target.checked })} className="h-4 w-4 accent-emerald-600"/>
                    </label>
                    <button onClick={() => setPermissionMemberId(member.id)} className="group rounded-xl border border-indigo-200 bg-indigo-50/60 px-3 py-2 text-left hover:bg-indigo-50">
                      <span className="flex items-center gap-1.5 font-bold text-indigo-700"><ShieldCheck className="h-3.5 w-3.5"/>编辑权限</span>
                      <span className="mt-1 block truncate text-xs text-slate-500">{summary.length ? `${summary.slice(0, 2).join('、')}${summary.length > 2 ? ` 等${summary.length}项` : ''}` : '当前无业务权限'}</span>
                    </button>
                    <button onClick={() => deleteMember(member)} className="inline-flex items-center justify-center rounded-lg border border-rose-200 bg-rose-50 p-2 text-rose-600 hover:bg-rose-100" title="删除成员"><Trash2 className="h-4 w-4"/></button>
                  </div>;
                })}
                {visibleMembers.length === 0 && <div className="px-4 py-10 text-center text-sm text-slate-400">当前部门暂无成员。点击“添加成员”后，新成员会直接进入当前部门并可立即编辑姓名。</div>}
              </div>
            </div>
          </div>
        </section>
      </main>
    </div>

    {permissionMember && <div className="fixed inset-0 z-[310] flex items-center justify-center bg-slate-950/45 p-4">
      <button className="absolute inset-0" onClick={() => setPermissionMemberId('')} aria-label="关闭" />
      <section className="relative w-full max-w-3xl rounded-3xl bg-white p-5 shadow-2xl">
        <div className="flex items-start justify-between gap-3">
          <div>
            <p className="text-xs font-bold text-indigo-600">HR 权限配置</p>
            <h3 className="mt-1 text-lg font-black text-slate-950">{permissionMember.name}</h3>
            <p className="mt-1 text-xs text-slate-500">勾选权限后，下方会直接展示该成员登录后的可见效果。权限可随时重新编辑。</p>
          </div>
          <button onClick={() => setPermissionMemberId('')} className="rounded-xl border border-slate-200 p-2 text-slate-500"><X className="h-4 w-4"/></button>
        </div>

        <div className="mt-4 grid gap-2 md:grid-cols-2">
          {PERMISSION_ITEMS.map((item) => {
            const permissions = permissionMember.permissions || permissionPreset(permissionMember, value);
            const checked = Boolean(permissions[item.key]);
            return <label key={item.key} className={`cursor-pointer rounded-2xl border p-3 transition ${checked ? 'border-indigo-200 bg-indigo-50' : 'border-slate-200 bg-white'}`}>
              <div className="flex items-center justify-between gap-3">
                <div><p className="text-sm font-bold text-slate-900">{item.label}</p><p className="mt-1 text-xs leading-5 text-slate-500">{item.effect}</p></div>
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={(event) => {
                    const base = { ...(permissionMember.permissions || permissionPreset(permissionMember, value)) };
                    base[item.key] = event.target.checked;
                    updateMember(permissionMember.id, { permissions: base });
                  }}
                  className="h-4 w-4 accent-indigo-600"
                />
              </div>
            </label>;
          })}
        </div>

        <div className="mt-4 rounded-2xl border border-slate-200 bg-slate-50 p-4">
          <div className="flex items-center gap-2"><Eye className="h-4 w-4 text-blue-600"/><p className="text-sm font-black text-slate-900">权限效果预览</p></div>
          <div className="mt-3 grid gap-3 lg:grid-cols-[180px_minmax(0,1fr)]">
            <div className="rounded-xl border border-slate-200 bg-white p-3">
              <p className="text-xs font-black text-slate-500">登录后导航预览</p>
              <div className="mt-2 space-y-1.5 text-xs font-bold">
                <div className="rounded-lg bg-slate-50 px-2.5 py-2 text-slate-500">首页</div>
                {(permissionMember.permissions || permissionPreset(permissionMember, value)).manageJobs && <div className="rounded-lg bg-blue-50 px-2.5 py-2 text-blue-700">岗位管理</div>}
                {(permissionMember.permissions || permissionPreset(permissionMember, value)).manageTalent && <div className="rounded-lg bg-blue-50 px-2.5 py-2 text-blue-700">企业人才库</div>}
                {((permissionMember.permissions || permissionPreset(permissionMember, value)).manageInterview || (permissionMember.permissions || permissionPreset(permissionMember, value)).businessReview) && <div className="rounded-lg bg-violet-50 px-2.5 py-2 text-violet-700">AI面试</div>}
                {(permissionMember.permissions || permissionPreset(permissionMember, value)).manageOrganization && <div className="rounded-lg bg-emerald-50 px-2.5 py-2 text-emerald-700">设置</div>}
              </div>
            </div>
            <div>
              <p className="text-xs font-black text-slate-500">可执行操作</p>
              <div className="mt-2 flex flex-wrap gap-2">
                {permissionSummary(permissionMember).map((label) => <span key={label} className="inline-flex items-center gap-1 rounded-xl border border-blue-200 bg-white px-3 py-2 text-xs font-bold text-blue-700"><Check className="h-3.5 w-3.5"/>{label}</span>)}
                {permissionSummary(permissionMember).length === 0 && <span className="text-xs leading-5 text-slate-400">当前账号只保留基础登录能力。HR 后续再次打开“编辑权限”即可追加权限，页面入口会随权限同步显示。</span>}
              </div>
            </div>
          </div>
        </div>

        <div className="mt-4 flex flex-wrap justify-between gap-2 border-t border-slate-100 pt-4">
          <div className="flex gap-2">
            <button onClick={() => updateMember(permissionMember.id, { permissions: { ...HR_FULL_PERMISSIONS } })} className="rounded-xl border border-blue-200 bg-blue-50 px-3 py-2 text-xs font-bold text-blue-700">应用 HR 全权限</button>
            <button onClick={() => updateMember(permissionMember.id, { permissions: { ...BUSINESS_INTERVIEW_PERMISSIONS } })} className="rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-xs font-bold text-amber-700">应用业务面试官权限</button>
            <button onClick={() => updateMember(permissionMember.id, { permissions: { ...DEFAULT_MEMBER_PERMISSIONS } })} className="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-bold text-slate-600">清空业务权限</button>
          </div>
          <button onClick={() => setPermissionMemberId('')} className="rounded-xl bg-slate-950 px-4 py-2 text-xs font-bold text-white">完成</button>
        </div>
      </section>
    </div>}
  </div>;
}
