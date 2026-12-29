/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useEffect, useState } from 'react';
import {
  Settings,
  Briefcase,
  Sliders,
  Sparkles,
  Check,
  X,
  Layers,
  AlertCircle,
  Clock,
  Plus,
  Trash2,
  Calendar,
  Mail,
  ArrowUp,
  ArrowDown,
  GitBranch
} from 'lucide-react';
import { JobPosition, Candidate } from '../types';
import { FIXED_RECRUITING_STAGE_OPTIONS, defaultRecruitingStageConfig, getDefaultRecruitingFlowStageConfigs, getDefaultRecruitingFlowStages, normalizeRecruitingStageConfigs, normalizeRecruitingStages, readDefaultRecruitingFlowTemplateId, readRecruitingFlowTemplates, RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, RecruitingFlowTemplate, writeRecruitingFlowTemplates } from './ai-interview/recruiting-flow-template-utils';
import { readDefaultResumeTemplateId, readResumeTemplates, RESUME_TEMPLATES_CHANGED_EVENT, ResumeTemplate } from './ai-interview/resume-template-utils';
import RecruitingFlowTemplateSettings from './ai-interview/recruiting-flow-template-settings';

interface PositionsListViewProps {
  positions: JobPosition[];
  candidates: Candidate[];
  onAddPosition: (pos: JobPosition) => void;
  onUpdatePositions: React.Dispatch<React.SetStateAction<JobPosition[]>>;
}

export default function PositionsListView({
  positions,
  candidates,
  onAddPosition,
  onUpdatePositions
}: PositionsListViewProps) {

  // Job setting modal state
  const [activeSettingsPos, setActiveSettingsPos] = useState<JobPosition | null>(null);

  // New Position creation simple form state
  const [showAddForm, setShowAddForm] = useState(false);
  const [showTemplateLibrary, setShowTemplateLibrary] = useState(false);
  const [newTitle, setNewTitle] = useState('');
  const [newDept1, setNewDept1] = useState('HR SaaS产品中心');
  const [newDept2, setNewDept2] = useState('');
  const [newHeadcount, setNewHeadcount] = useState('5');
  const [newSalary, setNewSalary] = useState('20k - 35k');
  const [newFlowTemplateId, setNewFlowTemplateId] = useState(() => readDefaultRecruitingFlowTemplateId());
  const [newResumeTemplateId, setNewResumeTemplateId] = useState(() => readDefaultResumeTemplateId());

  // Active configurations tab in settings panel
  const [settingsTab, setSettingsTab] = useState<'jd' | 'portrait' | 'rules' | 'prompts' | 'process'>('jd');
  const [flowTemplates, setFlowTemplates] = useState<RecruitingFlowTemplate[]>(() => readRecruitingFlowTemplates());
  const [selectedFlowTemplateId, setSelectedFlowTemplateId] = useState(() => readDefaultRecruitingFlowTemplateId());
  const [resumeTemplates, setResumeTemplates] = useState<ResumeTemplate[]>(() => readResumeTemplates());
  const [selectedResumeTemplateId, setSelectedResumeTemplateId] = useState(() => readDefaultResumeTemplateId());
  const [newPositionStage, setNewPositionStage] = useState('HR面试');

  useEffect(() => {
    const syncFlow = () => { setFlowTemplates(readRecruitingFlowTemplates()); setSelectedFlowTemplateId(readDefaultRecruitingFlowTemplateId()); setNewFlowTemplateId(prev=>readRecruitingFlowTemplates().some(item=>item.id===prev)?prev:readDefaultRecruitingFlowTemplateId()); };
    const syncResume = () => { setResumeTemplates(readResumeTemplates()); setSelectedResumeTemplateId(readDefaultResumeTemplateId()); setNewResumeTemplateId(prev=>readResumeTemplates().some(item=>item.id===prev)?prev:readDefaultResumeTemplateId()); };
    window.addEventListener(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, syncFlow);
    window.addEventListener(RESUME_TEMPLATES_CHANGED_EVENT, syncResume);
    return () => { window.removeEventListener(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, syncFlow); window.removeEventListener(RESUME_TEMPLATES_CHANGED_EVENT, syncResume); };
  }, []);

  // Multi-select state for job positions batch management
  const [selectedPositionIds, setSelectedPositionIds] = useState<string[]>([]);
  const [showBatchInterviewModal, setShowBatchInterviewModal] = useState(false);
  const [showBatchScoreModal, setShowBatchScoreModal] = useState(false);
  const [batchInterviewType, setBatchInterviewType] = useState<'business' | 'hr' | 'ai'>('ai');
  const [batchNotifyPlatform, setBatchNotifyPlatform] = useState(true);
  const [batchNotifyEmail, setBatchNotifyEmail] = useState(true);
  const [batchNotifyBusiness, setBatchNotifyBusiness] = useState(true);

  // Compute stats based on candidate statuses for each position
  const getPositionStats = (posTitle: string) => {
    const posCandidates = candidates.filter(c => c.position.includes(posTitle.split(' (')[0]));
    return {
      total: posCandidates.length + Math.floor(Math.random() * 4) + 2, // realistic counts
      screening: posCandidates.filter(c => c.status === 'resume_review' || c.status === 'pending_review').length + 1,
      interviewing: posCandidates.filter(c => c.status === 'interview').length + 2,
      offered: posCandidates.filter(c => c.status === 'offer').length,
      onboarded: posCandidates.filter(c => c.status === 'onboarded').length + 1,
    };
  };

  const handleSaveSettings = () => {
    if (!activeSettingsPos) return;
    onUpdatePositions(prev => prev.map(p => p.id === activeSettingsPos.id ? activeSettingsPos : p));
    alert('岗位配置已保存。候选人将按该岗位匹配的招聘流程和简历模板进行流转。');
    setActiveSettingsPos(null);
  };

  const handleCreatePositionSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!newTitle.trim()) return;

    const finalDept = newDept2 ? `${newDept1}、${newDept2}` : newDept1;

    const selectedFlow = flowTemplates.find(item=>item.id===newFlowTemplateId) || flowTemplates.find(item=>item.id===readDefaultRecruitingFlowTemplateId());
    const selectedResume = resumeTemplates.find(item=>item.id===newResumeTemplateId) || resumeTemplates.find(item=>item.id===readDefaultResumeTemplateId());
    const newPos: JobPosition = {
      id: `pos_${Date.now()}`,
      title: newTitle,
      department: finalDept,
      location: '北京/总部',
      type: '全职',
      salary: newSalary,
      status: '招募中',
      applicantsCount: 0,
      headcount: Math.max(1, Number(newHeadcount) || 1),
      publishDate: new Date().toLocaleDateString(),
      jdText: '全面主导核心产品线的研发与发布。',
      requirements: ['3年以上开发或产品研发经验', '对微服务技术有深层理解'],
      highlights: ['高并发平台', '核心攻坚组'],
      recruitingStages: selectedFlow?.stages.slice() || getDefaultRecruitingFlowStages(),
      recruitingStageConfigs: selectedFlow ? normalizeRecruitingStageConfigs(selectedFlow.stages, selectedFlow.stageConfigs) : getDefaultRecruitingFlowStageConfigs(),
      recruitingFlowTemplateId: selectedFlow?.id,
      resumeTemplateId: selectedResume?.id,
      resumeTemplateName: selectedResume?.name,
    };

    onAddPosition(newPos);
    setShowAddForm(false);
    setNewTitle('');
    setNewFlowTemplateId(readDefaultRecruitingFlowTemplateId());
    setNewResumeTemplateId(readDefaultResumeTemplateId());
    alert(`新建招聘岗位成功！已匹配流程模板“${selectedFlow?.name || '默认流程'}”和简历模板“${selectedResume?.name || '默认模板'}”。`);
  };

  return (
    <div className="space-y-6 animate-fade-in select-none">

      {/* Table Header Bar */}
      <div className="flex flex-wrap justify-between gap-3 items-center bg-white border border-gray-100 p-4.5 rounded-2xl shadow-2xs">
        <div>
          <h2 className="text-base font-bold text-gray-950 tracking-tight">招聘岗位管理</h2>
          <p className="text-xs text-gray-400 mt-0.5">集中维护岗位、招聘流程和简历模板；每个岗位独立选择并匹配一套流程与模板。</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button onClick={() => setShowTemplateLibrary(true)} className="flex items-center gap-1.5 rounded-xl border border-blue-200 bg-blue-50 px-3.5 py-2 text-xs font-bold text-blue-700 hover:bg-blue-100"><Layers className="h-3.5 w-3.5"/><span>流程与模板库</span></button>
          <button
            onClick={() => setShowAddForm(true)}
            className="bg-black hover:bg-neutral-800 text-white text-xs font-bold px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer shadow-3xs active:scale-98 transition-all"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>新建招聘岗位</span>
          </button>
        </div>
      </div>

      {/* QUICK NEW POSITION FORM POPUP/COLLAPSE */}
      {showAddForm && (
        <form onSubmit={handleCreatePositionSubmit} className="rounded-3xl bg-white p-6 shadow-sm ring-1 ring-gray-200 animate-scale-up">
          <div className="flex items-start justify-between border-b border-gray-100 pb-4">
            <div><h3 className="text-base font-black text-gray-950">新建招聘岗位</h3><p className="mt-1 text-xs leading-5 text-gray-500">先确定岗位基础信息，再直接选择该岗位使用的招聘流程模板和简历模板。</p></div>
            <button type="button" onClick={() => setShowAddForm(false)} className="rounded-lg p-2 text-gray-400 hover:bg-gray-100 hover:text-black"><X className="h-4 w-4" /></button>
          </div>

          <div className="mt-5 grid grid-cols-1 gap-4 text-sm font-bold text-gray-700 md:grid-cols-2 xl:grid-cols-5">
            <div className="space-y-1.5 xl:col-span-2"><label>岗位名称</label><input type="text" placeholder="例如：高级大数据架构师" value={newTitle} onChange={(e) => setNewTitle(e.target.value)} className="h-11 w-full rounded-xl border border-gray-200 bg-white px-3 font-medium outline-none focus:border-blue-500" required /></div>
            <div className="space-y-1.5"><label>所属主部门</label><select value={newDept1} onChange={(e) => setNewDept1(e.target.value)} className="h-11 w-full rounded-xl border border-gray-200 bg-white px-3 font-medium outline-none focus:border-blue-500"><option value="HR SaaS产品中心">HR SaaS产品中心</option><option value="HR SaaS终端研发中心">HR SaaS终端研发中心</option><option value="架构演进小组">架构演进小组</option><option value="业务线支持组">业务线支持组</option><option value="技术研发部">技术研发部</option><option value="算法研究院">算法研究院</option></select></div>
            <div className="space-y-1.5"><label>招聘人数</label><input type="number" value={newHeadcount} onChange={(e) => setNewHeadcount(e.target.value)} className="h-11 w-full rounded-xl border border-gray-200 bg-white px-3 font-medium outline-none focus:border-blue-500" /></div>
            <div className="space-y-1.5"><label>薪资带宽</label><input type="text" value={newSalary} onChange={(e) => setNewSalary(e.target.value)} className="h-11 w-full rounded-xl border border-gray-200 bg-white px-3 font-medium outline-none focus:border-blue-500" /></div>
            <div className="space-y-1.5 xl:col-span-2"><label>协同 / 次要部门（可选）</label><select value={newDept2} onChange={(e) => setNewDept2(e.target.value)} className="h-11 w-full rounded-xl border border-gray-200 bg-white px-3 font-medium outline-none"><option value="">无协同部门</option><option value="HR SaaS产品中心">HR SaaS产品中心</option><option value="HR SaaS终端研发中心">HR SaaS终端研发中心</option><option value="架构演进小组">架构演进小组</option><option value="业务线支持组">业务线支持组</option><option value="技术研发部">技术研发部</option><option value="算法研究院">算法研究院</option></select></div>
          </div>

          <div className="mt-5 grid gap-4 lg:grid-cols-2">
            <section className="rounded-2xl bg-blue-50/60 p-4 ring-1 ring-blue-100">
              <div className="flex items-center gap-2"><GitBranch className="h-4 w-4 text-blue-600"/><p className="font-black text-gray-950">招聘流程模板</p></div>

              <select value={newFlowTemplateId} onChange={e=>setNewFlowTemplateId(e.target.value)} className="mt-3 h-11 w-full rounded-xl border border-blue-200 bg-white px-3 text-sm font-bold text-gray-800">{flowTemplates.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select>
              <p className="mt-2 text-xs text-blue-700">{flowTemplates.find(item=>item.id===newFlowTemplateId)?.description}</p>
            </section>
            <section className="rounded-2xl bg-indigo-50/60 p-4 ring-1 ring-indigo-100">
              <div className="flex items-center gap-2"><Layers className="h-4 w-4 text-indigo-600"/><p className="font-black text-gray-950">简历模板</p></div>
              <p className="mt-1 text-xs leading-5 text-gray-500">决定该岗位候选人档案优先展示的简历结构与内容模块。</p>
              <select value={newResumeTemplateId} onChange={e=>setNewResumeTemplateId(e.target.value)} className="mt-3 h-11 w-full rounded-xl border border-indigo-200 bg-white px-3 text-sm font-bold text-gray-800">{resumeTemplates.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select>
              <p className="mt-2 text-xs text-indigo-700">{resumeTemplates.find(item=>item.id===newResumeTemplateId)?.description}</p>
            </section>
          </div>

          <div className="mt-5 flex justify-end gap-3 border-t border-gray-100 pt-4"><button type="button" onClick={() => setShowAddForm(false)} className="h-10 rounded-xl border border-gray-200 px-5 text-sm font-bold text-gray-600 hover:bg-gray-50">取消</button><button type="submit" className="h-10 rounded-xl bg-neutral-950 px-5 text-sm font-bold text-white hover:bg-black">创建岗位</button></div>
        </form>
      )}

      {/* BATCH OPERATION TOOLBAR FOR POSITIONS */}
      {selectedPositionIds.length > 0 && (
        <div className="bg-gradient-to-r from-gray-900 via-slate-900 to-zinc-900 text-white p-3.5 px-5 rounded-2xl shadow-lg flex flex-wrap items-center justify-between gap-3 animate-scale-up">
          <div className="flex items-center gap-3">
            <span className="px-2.5 py-1 bg-blue-500/30 text-blue-200 font-extrabold text-xs rounded-xl border border-blue-400/30">
              已选中 {selectedPositionIds.length} 个岗位
            </span>
            <span className="text-xs font-bold text-gray-200">岗位统一批量操作：</span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              onClick={() => setShowBatchScoreModal(true)}
              className="px-3.5 py-1.5 bg-gradient-to-r from-purple-600 to-indigo-600 hover:from-purple-500 hover:to-indigo-500 text-white font-black text-xs rounded-xl transition-all shadow-md cursor-pointer flex items-center gap-1.5"
            >
              <Sparkles className="h-4 w-4 text-amber-300" />
              <span>多选批量 AI 评分与胜任力重新打分</span>
            </button>

            <button
              onClick={() => setShowBatchInterviewModal(true)}
              className="px-3.5 py-1.5 bg-blue-600 hover:bg-blue-500 text-white font-black text-xs rounded-xl transition-all shadow-md cursor-pointer flex items-center gap-1.5"
            >
              <Calendar className="h-4 w-4 text-blue-200" />
              <span>一键关联候选人批量面试邀约</span>
            </button>

            <button
              onClick={() => {
                onUpdatePositions(prev => prev.map(p => selectedPositionIds.includes(p.id) ? { ...p, status: '已暂停' } : p));
                alert(`已成功将 ${selectedPositionIds.length} 个岗位批量设为【暂停招募】！`);
                setSelectedPositionIds([]);
              }}
              className="px-3 py-1.5 bg-amber-600 hover:bg-amber-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
            >
              批量暂停招募
            </button>

            <button
              onClick={() => {
                onUpdatePositions(prev => prev.map(p => selectedPositionIds.includes(p.id) ? { ...p, status: '招募中' } : p));
                alert(`已成功将 ${selectedPositionIds.length} 个岗位批量设为【开启招募中】！`);
                setSelectedPositionIds([]);
              }}
              className="px-3 py-1.5 bg-emerald-600 hover:bg-emerald-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
            >
              批量开启招募
            </button>

            <button
              onClick={() => {
                if (window.confirm(`确定要批量删除已选中的 ${selectedPositionIds.length} 个招聘岗位吗？`)) {
                  onUpdatePositions(prev => prev.filter(p => !selectedPositionIds.includes(p.id)));
                  alert(`已成功删除 ${selectedPositionIds.length} 个岗位！`);
                  setSelectedPositionIds([]);
                }
              }}
              className="px-3 py-1.5 bg-rose-600 hover:bg-rose-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
            >
              批量删除岗位
            </button>

            <button
              onClick={() => setSelectedPositionIds([])}
              className="px-3 py-1.5 bg-white/10 hover:bg-white/20 text-gray-200 font-bold text-xs rounded-xl border border-white/20 transition-all cursor-pointer"
            >
              取消选择
            </button>
          </div>
        </div>
      )}

      {/* EXCEL STYLE HORIZONTAL TABLE */}
      <div className="bg-white border border-gray-100 rounded-2xl shadow-2xs overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="bg-gray-50 border-b border-gray-100 text-gray-400 font-bold select-none text-[9.5px] uppercase tracking-wider">
                <th className="p-4 pl-5 w-10">
                  <input
                    type="checkbox"
                    checked={positions.length > 0 && selectedPositionIds.length === positions.length}
                    onChange={(e) => {
                      if (e.target.checked) {
                        setSelectedPositionIds(positions.map(p => p.id));
                      } else {
                        setSelectedPositionIds([]);
                      }
                    }}
                    className="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 cursor-pointer"
                  />
                </th>
                <th className="p-4">岗位名称</th>
                <th className="p-4">所属部门</th>
                <th className="p-4">流程 / 简历模板</th>
                <th className="p-4 text-center">招聘人数</th>
                <th className="p-4 text-center">候选人总数</th>
                <th className="p-4 text-center">待初筛</th>
                <th className="p-4 text-center">面试中</th>
                <th className="p-4 text-center">Offer</th>
                <th className="p-4 text-center">已入职</th>
                <th className="p-4">更新时间</th>
                <th className="p-4 text-right pr-5">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-100 font-medium text-gray-700">
              {positions.map((pos) => {
                const stats = getPositionStats(pos.title);
                return (
                  <tr key={pos.id} className={`hover:bg-gray-50/45 transition-colors ${selectedPositionIds.includes(pos.id) ? 'bg-blue-50/30' : ''}`}>
                    <td className="p-4 pl-5 w-10">
                      <input
                        type="checkbox"
                        checked={selectedPositionIds.includes(pos.id)}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setSelectedPositionIds(prev => [...prev, pos.id]);
                          } else {
                            setSelectedPositionIds(prev => prev.filter(id => id !== pos.id));
                          }
                        }}
                        className="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 cursor-pointer"
                      />
                    </td>
                    <td className="p-4">
                      <div className="flex items-center space-x-2.5">
                        <div className="h-7 w-7 bg-blue-50 text-blue-700 rounded-lg flex items-center justify-center shrink-0 border border-blue-100/60">
                          <Briefcase className="h-3.5 w-3.5" />
                        </div>
                        <div>
                          <span className="font-bold text-gray-950 block">{pos.title}</span>
                          <span className="text-xs text-blue-500 font-bold mt-0.5 block">{pos.salary}</span>
                        </div>
                      </div>
                    </td>
                    <td className="p-4 font-bold text-gray-800">{pos.department}</td>
                    <td className="p-4">
                      <div className="max-w-[220px] space-y-1.5">
                        <p className="truncate text-xs font-bold text-blue-700" title={flowTemplates.find(item=>item.id===pos.recruitingFlowTemplateId)?.name || '默认招聘流程'}><GitBranch className="mr-1 inline h-3.5 w-3.5"/>{flowTemplates.find(item=>item.id===pos.recruitingFlowTemplateId)?.name || '默认招聘流程'}</p>
                        <p className="truncate text-xs font-bold text-indigo-600" title={pos.resumeTemplateName || resumeTemplates.find(item=>item.id===pos.resumeTemplateId)?.name || '默认简历模板'}><Layers className="mr-1 inline h-3.5 w-3.5"/>{pos.resumeTemplateName || resumeTemplates.find(item=>item.id===pos.resumeTemplateId)?.name || '默认简历模板'}</p>
                      </div>
                    </td>
                    <td className="p-4 text-center font-mono font-bold text-gray-500">{pos.headcount || 1}人</td>
                    <td className="p-4 text-center font-mono font-bold text-blue-600">{stats.total}人</td>
                    <td className="p-4 text-center">
                      <span className="font-mono font-bold text-amber-600 bg-amber-50/60 px-2 py-0.5 rounded-full border border-amber-100">
                        {stats.screening}人
                      </span>
                    </td>
                    <td className="p-4 text-center">
                      <span className="font-mono font-bold text-blue-600 bg-blue-50/60 px-2 py-0.5 rounded-full border border-blue-100">
                        {stats.interviewing}人
                      </span>
                    </td>
                    <td className="p-4 text-center">
                      <span className="font-mono font-bold text-blue-600 bg-blue-50/60 px-2 py-0.5 rounded-full border border-blue-100">
                        {stats.offered}人
                      </span>
                    </td>
                    <td className="p-4 text-center">
                      <span className="font-mono font-bold text-emerald-600 bg-emerald-50/60 px-2 py-0.5 rounded-full border border-emerald-100">
                        {stats.onboarded}人
                      </span>
                    </td>
                    <td className="p-4 font-mono text-gray-400 text-xs">{pos.publishDate}</td>
                    <td className="p-4 text-right pr-5">
                      <div className="flex justify-end items-center space-x-1.5">
                        <button
                          onClick={() => {
                            setActiveSettingsPos({ ...pos, recruitingStages: normalizeRecruitingStages(pos.recruitingStages?.length ? pos.recruitingStages : getDefaultRecruitingFlowStages()), recruitingStageConfigs: normalizeRecruitingStageConfigs(pos.recruitingStages?.length ? pos.recruitingStages : getDefaultRecruitingFlowStages(), pos.recruitingStageConfigs), resumeTemplateId: pos.resumeTemplateId || readDefaultResumeTemplateId(), resumeTemplateName: pos.resumeTemplateName || resumeTemplates.find(item=>item.id===(pos.resumeTemplateId||readDefaultResumeTemplateId()))?.name });
                            setSelectedFlowTemplateId(pos.recruitingFlowTemplateId || readDefaultRecruitingFlowTemplateId());
                            setSelectedResumeTemplateId(pos.resumeTemplateId || readDefaultResumeTemplateId());
                            setSettingsTab('jd');
                          }}
                          className="p-1.8 bg-gray-50 hover:bg-neutral-900 border border-gray-200 hover:border-black text-gray-500 hover:text-white rounded-lg transition-all cursor-pointer inline-flex items-center gap-1 font-bold"
                          title="配置岗位设置"
                        >
                          <Settings className="h-3.5 w-3.5" />
                          <span className="text-xs">岗位设置</span>
                        </button>
                        <button
                          onClick={() => {
                            if (confirm(`确定要彻底删除招聘岗位「${pos.title}」吗？`)) {
                              onUpdatePositions(prev => prev.filter(p => p.id !== pos.id));
                              alert(`已成功删除岗位「${pos.title}」！`);
                            }
                          }}
                          className="p-1.8 bg-red-50 hover:bg-red-650 border border-red-150 hover:border-red-650 text-red-600 hover:text-white rounded-lg transition-all cursor-pointer inline-flex items-center gap-1 font-bold"
                          title="删除岗位"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                          <span className="text-xs">删除</span>
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>

      {showTemplateLibrary && (
        <div className="fixed inset-0 z-[120] flex items-center justify-center bg-slate-950/45 p-4 backdrop-blur-sm">
          <button className="absolute inset-0" onClick={() => setShowTemplateLibrary(false)} aria-label="关闭流程与模板库" />
          <section className="relative flex max-h-[94vh] w-full max-w-7xl flex-col overflow-hidden rounded-3xl bg-white shadow-2xl">
            <header className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-6 py-4">
              <div>
                <h3 className="text-lg font-black text-slate-950">岗位流程与模板库</h3>
                <p className="mt-1 text-xs text-slate-500">在岗位管理内维护可复用模板；新建或编辑岗位时可直接选择并完成匹配。</p>
              </div>
              <button onClick={() => setShowTemplateLibrary(false)} className="rounded-xl border border-slate-200 p-2 text-slate-500 hover:bg-slate-50"><X className="h-4 w-4" /></button>
            </header>
            <div className="min-h-0 flex-1 overflow-auto p-6"><RecruitingFlowTemplateSettings /></div>
          </section>
        </div>
      )}

      {/* POS SETTINGS DRAWER OVERLAY (岗位设置侧滑抽屉或弹窗) */}
      {activeSettingsPos && (
        <div className="fixed inset-0 bg-black/45 backdrop-blur-xs flex items-center justify-end z-100 animate-fade-in">
          <div className="bg-white w-full max-w-2xl h-full shadow-2xl flex flex-col animate-slide-in-right border-l border-gray-150">

            {/* Drawer Header */}
            <div className="p-5 border-b border-gray-100 flex justify-between items-center bg-gray-50">
              <div className="flex items-center space-x-2">
                <Settings className="h-4.5 w-4.5 text-gray-500 animate-spin-slow" />
                <div>
                  <h3 className="font-bold text-sm text-gray-950">岗位设置与招聘规则</h3>
                  <p className="text-xs text-gray-400 mt-0.5">配置岗位：{activeSettingsPos.title}</p>
                </div>
              </div>
              <button
                onClick={() => setActiveSettingsPos(null)}
                className="p-1 hover:bg-gray-200 rounded-lg text-gray-400 hover:text-black cursor-pointer"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            {/* Config Horizontal Tab Switcher */}
            <div className="px-5 border-b border-gray-100 flex space-x-4 bg-white">
              {[
                { id: 'jd', label: '岗位描述 (JD)' },
                { id: 'portrait', label: '人才画像' },
                { id: 'rules', label: '筛选条件' },
                { id: 'prompts', label: '简历分析提示词' },
                { id: 'process', label: '流程与模板匹配' }
              ].map((tab) => (
                <button
                  key={tab.id}
                  onClick={() => setSettingsTab(tab.id as any)}
                  className={`py-3.5 text-xs font-bold border-b-2 transition-all cursor-pointer ${
                    settingsTab === tab.id
                      ? 'border-black text-black'
                      : 'border-transparent text-gray-400 hover:text-black'
                  }`}
                >
                  {tab.label}
                </button>
              ))}
            </div>

            {/* Tab Panels */}
            <div className="flex-1 p-6 overflow-y-auto space-y-4">

              {/* Tab 1: JD Description */}
              {settingsTab === 'jd' && (
                <div className="space-y-3.5 text-xs font-bold text-gray-700">
                  <div className="space-y-1.5">
                    <label>岗位职责与任职标准原始文本 (JD)</label>
                    <textarea
                      className="w-full h-72 border border-gray-200 rounded-xl p-3 font-medium text-gray-600 leading-relaxed focus:outline-none focus:border-black"
                      value={activeSettingsPos.jdText || '正在生成...'}
                      onChange={(e) => setActiveSettingsPos({ ...activeSettingsPos, jdText: e.target.value })}
                    />
                  </div>
                  <div className="p-3 bg-blue-50/40 rounded-xl border border-blue-100/60 text-xs text-gray-500 font-medium leading-relaxed">
                    💡 **AI 智能赋能**：上述原始文本会自动在后台转化为结构化的硬性指标与知识图谱，用于和候选人简历进行高精度多维度碰撞。
                  </div>
                </div>
              )}

              {/* Tab 2: Talent Portrait */}
              {settingsTab === 'portrait' && (
                <div className="space-y-4 text-xs font-bold text-gray-700">
                  <div className="p-4 bg-gray-50 rounded-xl space-y-3">
                    <h4 className="text-xs text-gray-950 border-b border-gray-200 pb-1.5">AI 自动生成高契合人才画像</h4>
                    <div className="space-y-2 font-medium text-gray-600">
                      <div>
                        <span className="font-bold text-gray-900 block">学历要求：</span>
                        <span>{activeSettingsPos.talentPortrait?.education || '双一流本科及以上学府，计算机软件科学及人力资源相关专业。'}</span>
                      </div>
                      <div>
                        <span className="font-bold text-gray-900 block">硬核技术标签：</span>
                        <span>{(activeSettingsPos.talentPortrait?.skills || ['Java', 'Spring Cloud', 'Redis', 'Docker']).join(' / ')}</span>
                      </div>
                      <div>
                        <span className="font-bold text-gray-900 block">理想业务经历：</span>
                        <span>{activeSettingsPos.talentPortrait?.experience || '具备大流量中台、高复杂微服务集群高抗压底层攻坚调优重构经历。'}</span>
                      </div>
                    </div>
                  </div>
                </div>
              )}

              {/* Tab 3: Screening Conditions */}
              {settingsTab === 'rules' && (
                <div className="space-y-4 text-xs font-bold text-gray-700">
                  <div className="space-y-2">
                    <label className="text-gray-950 block">硬性一票否决指标 (Dealbreakers)</label>
                    <ul className="space-y-2">
                      {activeSettingsPos.screeningRules?.dealbreakers?.map((rule, idx) => (
                        <li key={idx} className="p-2.5 bg-rose-50/50 text-rose-800 rounded-xl border border-rose-100 flex items-center gap-2">
                          <X className="h-4 w-4 stroke-[3]" />
                          <span>{rule}</span>
                        </li>
                      )) || (
                        <li className="p-2.5 bg-rose-50/50 text-rose-800 rounded-xl border border-rose-100 flex items-center gap-2">
                          <X className="h-4 w-4 stroke-[3]" />
                          <span>近2年内换过 3 次及以上工作（跳槽过频，自动扣分预警）</span>
                        </li>
                      )}
                    </ul>
                  </div>

                  <div className="space-y-2">
                    <label className="text-gray-950 block">加分策略条件 (Bonus Points)</label>
                    <ul className="space-y-2">
                      {activeSettingsPos.screeningRules?.bonusPoints?.map((rule, idx) => (
                        <li key={idx} className="p-2.5 bg-emerald-50/50 text-emerald-800 rounded-xl border border-emerald-100 flex items-center gap-2">
                          <Check className="h-4 w-4 stroke-[3]" />
                          <span>{rule}</span>
                        </li>
                      )) || (
                        <li className="p-2.5 bg-emerald-50/50 text-emerald-800 rounded-xl border border-emerald-100 flex items-center gap-2">
                          <Check className="h-4 w-4 stroke-[3]" />
                          <span>拥有知名一线大厂背景或主导过千万日活微服务项目</span>
                        </li>
                      )}
                    </ul>
                  </div>
                </div>
              )}

              {/* Tab 4: AI Prompt */}
              {settingsTab === 'prompts' && (
                <div className="space-y-5 text-sm font-bold text-gray-700">
                  <section className="rounded-2xl border border-gray-200 bg-white p-4">
                    <h4 className="text-base font-black text-gray-950">简历分析 Prompt</h4>
                    <p className="mt-1 text-xs font-medium text-gray-500">用于人才库简历解析、人岗匹配与筛选，不用于面试现场提问。</p>
                    <textarea className="mt-3 h-32 w-full rounded-xl border border-gray-200 p-3 text-sm font-medium leading-6 text-gray-600 outline-none focus:border-blue-400" value={activeSettingsPos.promptTemplate || '重点提取与岗位JD直接相关的项目证据、个人贡献、量化结果和风险点。'} onChange={(e) => setActiveSettingsPos({ ...activeSettingsPos, promptTemplate: e.target.value })}/>
                  </section>
                </div>
              )}

              {/* Tab 5: Candidate Process Config */}
              {settingsTab === 'process' && (
                <div className="space-y-5 text-sm font-bold text-gray-700">
                  <div className="grid gap-4 lg:grid-cols-2">
                    <section className="rounded-2xl bg-blue-50/60 p-4 ring-1 ring-blue-100">
                      <div className="flex items-center gap-2"><GitBranch className="h-4 w-4 text-blue-600"/><h4 className="font-black text-gray-950">招聘流程模板</h4></div>
                      <p className="mt-1 text-xs font-medium leading-5 text-gray-500">候选人的推进顺序只来自该岗位流程。节点名称为系统固定值。</p>
                      <div className="mt-3 flex gap-2"><select value={selectedFlowTemplateId} onChange={e=>setSelectedFlowTemplateId(e.target.value)} className="h-10 min-w-0 flex-1 rounded-xl border border-blue-200 bg-white px-3 text-sm font-bold text-gray-700">{flowTemplates.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select><button type="button" onClick={()=>{const template=flowTemplates.find(item=>item.id===selectedFlowTemplateId);if(template)setActiveSettingsPos({...activeSettingsPos,recruitingStages:template.stages.slice(),recruitingStageConfigs:normalizeRecruitingStageConfigs(template.stages,template.stageConfigs),recruitingFlowTemplateId:template.id});}} className="h-10 shrink-0 rounded-xl bg-blue-600 px-3 text-sm font-bold text-white">匹配到岗位</button></div>
                      <p className="mt-2 text-xs font-medium text-blue-700">当前匹配：{flowTemplates.find(item=>item.id===activeSettingsPos.recruitingFlowTemplateId)?.name || '岗位自定义流程'}</p>
                    </section>
                    <section className="rounded-2xl bg-indigo-50/60 p-4 ring-1 ring-indigo-100">
                      <div className="flex items-center gap-2"><Layers className="h-4 w-4 text-indigo-600"/><h4 className="font-black text-gray-950">简历模板</h4></div>
                      <p className="mt-1 text-xs font-medium leading-5 text-gray-500">决定该岗位候选人档案优先展示的简历结构。</p>
                      <select value={activeSettingsPos.resumeTemplateId||selectedResumeTemplateId} onChange={e=>{const template=resumeTemplates.find(item=>item.id===e.target.value);setSelectedResumeTemplateId(e.target.value);setActiveSettingsPos({...activeSettingsPos,resumeTemplateId:e.target.value,resumeTemplateName:template?.name});}} className="mt-3 h-10 w-full rounded-xl border border-indigo-200 bg-white px-3 text-sm font-bold text-gray-700">{resumeTemplates.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select>
                      <p className="mt-2 text-xs font-medium text-indigo-700">当前匹配：{activeSettingsPos.resumeTemplateName || resumeTemplates.find(item=>item.id===activeSettingsPos.resumeTemplateId)?.name || '默认简历模板'}</p>
                    </section>
                  </div>

                  <section className="rounded-2xl bg-white p-4 ring-1 ring-gray-200">
                    <div className="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between"><div><h4 className="font-black text-gray-950">当前岗位流程节点</h4></div><div className="flex gap-2"><select value={newPositionStage} onChange={e=>setNewPositionStage(e.target.value)} className="h-10 rounded-xl border border-gray-200 bg-white px-3 text-sm font-bold">{FIXED_RECRUITING_STAGE_OPTIONS.map(item=><option key={item.id} value={item.label}>{item.label}</option>)}</select><button type="button" onClick={()=>{const stages=[...normalizeRecruitingStages(activeSettingsPos.recruitingStages||getDefaultRecruitingFlowStages()),newPositionStage];const configs=[...normalizeRecruitingStageConfigs(activeSettingsPos.recruitingStages||getDefaultRecruitingFlowStages(),activeSettingsPos.recruitingStageConfigs),defaultRecruitingStageConfig(newPositionStage)];setActiveSettingsPos({...activeSettingsPos,recruitingStages:stages,recruitingStageConfigs:normalizeRecruitingStageConfigs(stages,configs)});}} className="inline-flex h-10 items-center gap-1.5 rounded-xl bg-blue-600 px-3 text-sm font-bold text-white"><Plus className="h-4 w-4"/>添加节点</button></div></div>
                    <div className="mt-4 space-y-2.5">
                      {normalizeRecruitingStages(activeSettingsPos.recruitingStages?.length ? activeSettingsPos.recruitingStages : getDefaultRecruitingFlowStages()).map((stage, idx, array) => {
                        const configs=normalizeRecruitingStageConfigs(activeSettingsPos.recruitingStages||getDefaultRecruitingFlowStages(),activeSettingsPos.recruitingStageConfigs);
                        const config=configs[idx];
                        const human=stage==='HR面试'||stage==='业务部门面试';
                        const setConfig=(patch:Record<string,unknown>)=>{const next=configs.map(item=>({...item}));next[idx]={...next[idx],...patch,stage};setActiveSettingsPos({...activeSettingsPos,recruitingStageConfigs:next});};
                        return <div key={`${idx}-${stage}`} className="rounded-xl bg-gray-50 p-3 ring-1 ring-gray-200">
                          <div className="flex items-center gap-2">
                            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-white text-xs font-black text-gray-500 ring-1 ring-gray-200">{idx + 1}</span>
                            <select value={stage} onChange={e=>{const stages=array.map((item,index)=>index===idx?e.target.value:item);const next=configs.map(item=>({...item}));next[idx]=defaultRecruitingStageConfig(e.target.value);setActiveSettingsPos({...activeSettingsPos,recruitingStages:stages,recruitingStageConfigs:normalizeRecruitingStageConfigs(stages,next)});}} className="h-10 min-w-0 flex-1 rounded-lg border border-gray-200 bg-white px-3 text-sm font-bold text-gray-800">{FIXED_RECRUITING_STAGE_OPTIONS.map(item=><option key={item.id} value={item.label}>{item.label}</option>)}</select>
                            <button type="button" disabled={idx===0} onClick={()=>{const stages=array.slice();const next=configs.map(item=>({...item}));[stages[idx-1],stages[idx]]=[stages[idx],stages[idx-1]];[next[idx-1],next[idx]]=[next[idx],next[idx-1]];setActiveSettingsPos({...activeSettingsPos,recruitingStages:stages,recruitingStageConfigs:normalizeRecruitingStageConfigs(stages,next)});}} className="rounded-lg border border-gray-200 bg-white p-2.5 text-gray-500 disabled:opacity-30"><ArrowUp className="h-4 w-4"/></button>
                            <button type="button" disabled={idx===array.length-1} onClick={()=>{const stages=array.slice();const next=configs.map(item=>({...item}));[stages[idx+1],stages[idx]]=[stages[idx],stages[idx+1]];[next[idx+1],next[idx]]=[next[idx],next[idx+1]];setActiveSettingsPos({...activeSettingsPos,recruitingStages:stages,recruitingStageConfigs:normalizeRecruitingStageConfigs(stages,next)});}} className="rounded-lg border border-gray-200 bg-white p-2.5 text-gray-500 disabled:opacity-30"><ArrowDown className="h-4 w-4"/></button>
                            <button type="button" disabled={array.length<=2} onClick={()=>{const stages=array.filter((_,index)=>index!==idx);const next=configs.filter((_,index)=>index!==idx);setActiveSettingsPos({...activeSettingsPos,recruitingStages:stages,recruitingStageConfigs:normalizeRecruitingStageConfigs(stages,next)});}} className="rounded-lg border border-rose-100 bg-white p-2.5 text-rose-500 disabled:opacity-30"><Trash2 className="h-4 w-4"/></button>
                          </div>
                          {stage==='AI面试'&&<div className="ml-11 mt-2 rounded-lg bg-violet-50 px-3 py-2 text-xs text-violet-700"><b>在线视频：</b>AI面试固定使用系统面试间，不占用人工面试官。</div>}
                          {human&&<div className="ml-11 mt-3 grid gap-3 rounded-xl border border-blue-100 bg-white p-3 lg:grid-cols-3">
                            <label className="text-xs font-bold text-gray-600">面试方式<select value={config.meetingMode||'online'} onChange={e=>setConfig({meetingMode:e.target.value,offlineAddress:e.target.value==='online'?'':config.offlineAddress||''})} className="mt-1 h-9 w-full rounded-lg border border-gray-200 px-2"><option value="online">在线视频</option><option value="offline">线下面试</option></select></label>
                            <label className="text-xs font-bold text-gray-600">预约方式<select value={config.bookingMode||'candidate-select'} onChange={e=>setConfig({bookingMode:e.target.value})} className="mt-1 h-9 w-full rounded-lg border border-gray-200 px-2"><option value="candidate-select">候选人自主选时</option><option value="hr-schedule">HR/业务直接排期</option></select></label>
                            <label className="text-xs font-bold text-gray-600">面试官规则<select value={config.interviewerAssignment||'auto-pool'} onChange={e=>setConfig({interviewerAssignment:e.target.value})} className="mt-1 h-9 w-full rounded-lg border border-gray-200 px-2"><option value="auto-pool">按空闲面试官自动分配</option><option value="manual">HR指定面试官</option></select></label>
                            {config.meetingMode==='offline'&&<label className="lg:col-span-3 text-xs font-bold text-gray-600">线下面试地址<input value={config.offlineAddress||''} onChange={e=>setConfig({offlineAddress:e.target.value})} placeholder="请输入候选人需要到达的线下面试地址" className="mt-1 h-10 w-full rounded-lg border border-amber-200 bg-amber-50/50 px-3 text-sm"/></label>}
                            <div className="lg:col-span-3 grid gap-3 rounded-xl bg-gray-50 p-3 md:grid-cols-2"><div><p className="text-xs font-bold text-gray-600">通知候选人</p><div className="mt-2 flex flex-wrap gap-2">{[['sms','短信'],['email','邮件'],['system','系统通知']].map(([value,label])=>{const active=(config.candidateNoticeChannels||['sms','email','system']).includes(value as any);return <button key={value} type="button" onClick={()=>{const current=config.candidateNoticeChannels||['sms','email','system'];setConfig({candidateNoticeChannels:active?current.filter(item=>item!==value):[...current,value]});}} className={`rounded-lg border px-2.5 py-1.5 text-xs font-bold ${active?'border-blue-200 bg-blue-50 text-blue-700':'border-gray-200 bg-white text-gray-400'}`}>{label}</button>;})}</div></div><div><p className="text-xs font-bold text-gray-600">通知面试官</p><div className="mt-2 flex flex-wrap gap-2">{[['sms','短信'],['email','邮件'],['system','系统通知']].map(([value,label])=>{const active=(config.interviewerNoticeChannels||['email','system']).includes(value as any);return <button key={value} type="button" onClick={()=>{const current=config.interviewerNoticeChannels||['email','system'];setConfig({interviewerNoticeChannels:active?current.filter(item=>item!==value):[...current,value]});}} className={`rounded-lg border px-2.5 py-1.5 text-xs font-bold ${active?'border-amber-200 bg-amber-50 text-amber-700':'border-gray-200 bg-white text-gray-400'}`}>{label}</button>;})}</div></div></div>
                            <div className="lg:col-span-3 flex flex-wrap gap-2 rounded-lg bg-slate-50 px-3 py-2 text-xs font-bold text-slate-600"><span>节点规则</span><span className="rounded-md bg-white px-2 py-1 ring-1 ring-slate-200">{config.bookingMode==='hr-schedule'?'人工排期':'候选人选时'}</span><span className="rounded-md bg-white px-2 py-1 ring-1 ring-slate-200">{config.interviewerAssignment==='manual'?'指定面试官':'自动分配面试官'}</span><span className="rounded-md bg-white px-2 py-1 ring-1 ring-slate-200">{config.meetingMode==='offline'?'线下面试':'在线视频'}</span></div>
                          </div>}
                        </div>;
                      })}
                    </div>
                  </section>

                  <div className="flex justify-end"><button type="button" onClick={()=>{const name=window.prompt('请输入要保存的流程模板名称',`${activeSettingsPos.title}流程模板`);if(!name?.trim())return;const item:RecruitingFlowTemplate={id:`flow-from-job-${Date.now()}`,name:name.trim(),description:`由岗位“${activeSettingsPos.title}”保存`,stages:normalizeRecruitingStages(activeSettingsPos.recruitingStages||getDefaultRecruitingFlowStages()),stageConfigs:normalizeRecruitingStageConfigs(activeSettingsPos.recruitingStages||getDefaultRecruitingFlowStages(),activeSettingsPos.recruitingStageConfigs),updatedAt:new Date().toISOString()};const next=[...flowTemplates,item];writeRecruitingFlowTemplates(next);setFlowTemplates(next);setSelectedFlowTemplateId(item.id);alert('已保存为可复用流程模板。');}} className="inline-flex h-10 items-center gap-1.5 rounded-xl bg-gray-950 px-4 text-sm font-bold text-white"><Sparkles className="h-4 w-4"/>保存当前流程为模板</button></div>
                </div>
              )}

            </div>

            {/* Drawer Footer Actions */}
            <div className="p-5 border-t border-gray-100 flex justify-end space-x-3 bg-gray-50">
              <button
                onClick={() => setActiveSettingsPos(null)}
                className="px-5 py-2 border border-gray-200 text-gray-600 hover:bg-white rounded-xl text-xs font-bold cursor-pointer"
              >
                取消
              </button>
              <button
                onClick={handleSaveSettings}
                className="px-5 py-2 bg-neutral-950 hover:bg-black text-white rounded-xl text-xs font-bold cursor-pointer shadow-3xs"
              >
                保存岗位配置
              </button>
            </div>

          </div>
        </div>
      )}

      {/* UNIFIED POSITION BATCH INTERVIEW INVITATION MODAL */}
      {showBatchInterviewModal && (
        <div className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-3xl max-w-xl w-full shadow-2xl border border-gray-100 overflow-hidden animate-scale-up">
            <div className="bg-gradient-to-r from-blue-900 to-indigo-900 p-5 text-white flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Calendar className="h-5 w-5 text-blue-300" />
                <h3 className="font-extrabold text-base">岗位关联候选人批量面试邀约 ({selectedPositionIds.length} 个岗位)</h3>
              </div>
              <button
                onClick={() => setShowBatchInterviewModal(false)}
                className="text-white/70 hover:text-white text-lg font-bold p-1 cursor-pointer"
              >
                ✕
              </button>
            </div>

            <div className="p-6 space-y-4">
              {/* Interview Mode Selector */}
              <div>
                <label className="text-xs font-bold text-gray-700 block mb-2">1. 选择统一面试形式：</label>
                <div className="grid grid-cols-2 gap-2 text-xs">
                  <button
                    type="button"
                    onClick={() => setBatchInterviewType('ai')}
                    className={`p-3 rounded-2xl border text-left transition-all cursor-pointer ${
                      batchInterviewType === 'ai' ? 'bg-blue-50 border-blue-500 text-blue-950 font-black shadow-xs ring-2 ring-blue-400/30' : 'bg-gray-50 border-gray-200 text-gray-700 hover:bg-gray-100'
                    }`}
                  >
                    <div className="font-bold">🤖 AI 智能数字人面试</div>
                    <div className="text-xs text-gray-500 font-normal mt-0.5">自动下发多维评估链接，随到随考</div>
                  </button>

                  <button
                    type="button"
                    onClick={() => setBatchInterviewType('business')}
                    className={`p-3 rounded-2xl border text-left transition-all cursor-pointer ${
                      batchInterviewType === 'business' ? 'bg-blue-50 border-blue-500 text-blue-950 font-black shadow-xs ring-2 ring-blue-400/30' : 'bg-gray-50 border-gray-200 text-gray-700 hover:bg-gray-100'
                    }`}
                  >
                    <div className="font-bold">💼 业务部门主管复试</div>
                    <div className="text-xs text-gray-500 font-normal mt-0.5">联动用人主管进行深度技术/业务考核</div>
                  </button>

                  <button
                    type="button"
                    onClick={() => setBatchInterviewType('hr')}
                    className={`p-3 rounded-2xl border text-left transition-all cursor-pointer ${
                      batchInterviewType === 'hr' ? 'bg-blue-50 border-blue-500 text-blue-950 font-black shadow-xs ring-2 ring-blue-400/30' : 'bg-gray-50 border-gray-200 text-gray-700 hover:bg-gray-100'
                    }`}
                  >
                    <div className="font-bold">👥 HR 综合素质面试</div>
                    <div className="text-xs text-gray-500 font-normal mt-0.5">沟通薪酬意向、文化契合度与入职时间</div>
                  </button>


                </div>
              </div>

              {/* Position and Affected Candidates Summary */}
              {(() => {
                const affectedCandidates = candidates.filter(c =>
                  selectedPositionIds.some(pid => {
                    const pos = positions.find(p => p.id === pid);
                    return pos && c.position.includes(pos.title.split(' (')[0]);
                  })
                );
                return (
                  <div>
                    <div className="flex justify-between items-center mb-1.5 text-xs font-bold text-gray-700">
                      <span>2. 选中岗位覆盖的在流程候选人名单：</span>
                      <span className="text-blue-600 font-extrabold">共 {affectedCandidates.length} 位候选人</span>
                    </div>
                    <div className="max-h-36 overflow-y-auto space-y-1.5 border border-gray-200 rounded-xl p-2.5 bg-gray-50/60 text-xs">
                      {affectedCandidates.length > 0 ? affectedCandidates.map(cand => (
                        <div key={cand.id} className="bg-white p-2 rounded-lg border border-gray-200 flex items-center justify-between">
                          <div>
                            <span className="font-bold text-gray-900 mr-2">{cand.name}</span>
                            <span className="text-gray-500">{cand.position}</span>
                          </div>
                          <span className="font-mono text-gray-500 text-xs">{cand.email || `${cand.name}@example.invalid`}</span>
                        </div>
                      )) : (
                        <div className="p-3 text-center text-gray-400 text-xs font-bold">
                          选中的岗位下暂无待安排面试的候选人，系统将为后续入围候选人启用统一邀约规则。
                        </div>
                      )}
                    </div>
                  </div>
                );
              })()}

              {/* Notification Channel Configuration */}
              <div className="bg-blue-50/70 p-3.5 rounded-2xl border border-blue-150 space-y-2 text-xs">
                <div className="font-extrabold text-blue-950 flex items-center gap-1.5">
                  <Mail className="h-4 w-4 text-blue-600" />
                  <span>3. 邀约通知渠道配置：</span>
                </div>

                <div className="space-y-2 text-[11.5px] font-bold text-gray-700">
                  <div className="flex items-center justify-between">
                    <span className="text-gray-600">候选人通知渠道：</span>
                    <div className="flex items-center gap-3">
                      <label className="flex items-center gap-1 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={batchNotifyPlatform}
                          onChange={e => setBatchNotifyPlatform(e.target.checked)}
                          className="h-3.5 w-3.5 text-blue-600 rounded border-gray-300 focus:ring-blue-500 cursor-pointer"
                        />
                        <span>招聘平台站内信</span>
                      </label>
                      <label className="flex items-center gap-1 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={batchNotifyEmail}
                          onChange={e => setBatchNotifyEmail(e.target.checked)}
                          className="h-3.5 w-3.5 text-blue-600 rounded border-gray-300 focus:ring-blue-500 cursor-pointer"
                        />
                        <span>电子邮箱 (Email)</span>
                      </label>
                    </div>
                  </div>

                  {batchInterviewType === 'business' && (
                    <div className="flex items-center justify-between border-t border-blue-200/60 pt-2">
                      <span className="text-gray-600">业务部门 / 考官通知：</span>
                      <label className="flex items-center gap-1 cursor-pointer text-blue-900 font-extrabold">
                        <input
                          type="checkbox"
                          checked={batchNotifyBusiness}
                          onChange={e => setBatchNotifyBusiness(e.target.checked)}
                          className="h-3.5 w-3.5 text-blue-600 rounded border-gray-300 focus:ring-blue-500 cursor-pointer"
                        />
                        <span>发送业务部门邮件 & 站内提醒</span>
                      </label>
                    </div>
                  )}
                </div>
              </div>

              {/* Action Buttons */}
              <div className="flex justify-end gap-3 pt-3 border-t border-gray-100">
                <button
                  onClick={() => setShowBatchInterviewModal(false)}
                  className="px-4 py-2 bg-gray-100 hover:bg-gray-200 text-gray-700 font-bold text-xs rounded-xl cursor-pointer"
                >
                  取消
                </button>
                <button
                  onClick={() => {
                    const modeMap = { business: '业务部门面试', hr: 'HR面试', ai: 'AI面试' };
                    const channelText = [batchNotifyPlatform && '招聘平台站内信', batchNotifyEmail && '电子邮箱'].filter(Boolean).join(' + ');

                    const affectedCandidates = candidates.filter(c =>
                      selectedPositionIds.some(pid => {
                        const pos = positions.find(p => p.id === pid);
                        return pos && c.position.includes(pos.title.split(' (')[0]);
                      })
                    );

                    alert(`已成功一键为选中的 ${selectedPositionIds.length} 个岗位 (覆盖 ${affectedCandidates.length} 位候选人) 发起【${modeMap[batchInterviewType]}】统一面试邀约！\n通知渠道：${channelText || '招聘平台'}${batchInterviewType === 'business' && batchNotifyBusiness ? '\n业务部门提醒：已同步下发用人主管通知邮件' : ''}`);
                    setShowBatchInterviewModal(false);
                    setSelectedPositionIds([]);
                  }}
                  className="px-5 py-2 bg-blue-600 hover:bg-blue-700 text-white font-black text-xs rounded-xl shadow-md cursor-pointer flex items-center gap-1.5"
                >
                  <Check className="h-4 w-4" />
                  <span>一键发送岗位统一批量面试邀约</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* BATCH POSITIONS AI SCORING MODAL */}
      {showBatchScoreModal && (
        <div className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-3xl max-w-xl w-full shadow-2xl border border-gray-100 overflow-hidden animate-scale-up">
            <div className="bg-gradient-to-r from-purple-900 to-indigo-900 p-5 text-white flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <Sparkles className="h-5 w-5 text-amber-300" />
                <h3 className="font-extrabold text-base">岗位多选批量 AI 综合评分与人效建模</h3>
              </div>
              <button
                onClick={() => setShowBatchScoreModal(false)}
                className="text-white/70 hover:text-white text-lg font-bold p-1 cursor-pointer"
              >
                ✕
              </button>
            </div>

            <div className="p-6 space-y-4">
              <div className="text-xs text-gray-600 bg-purple-50 p-3 rounded-xl border border-purple-100">
                系统将针对选中的 <span className="font-extrabold text-purple-900">{selectedPositionIds.length} 个岗位</span> 下的所有候选人进行 AI 人岗契合度、JD精准度比对与综合能力胜任力重新打分：
              </div>

              <div className="max-h-52 overflow-y-auto space-y-2 border border-gray-150 rounded-2xl p-3 bg-gray-50/50">
                {selectedPositionIds.map(pid => {
                  const pos = positions.find(p => p.id === pid);
                  if (!pos) return null;
                  const posCands = candidates.filter(c => c.position.includes(pos.title.split(' (')[0]));
                  return (
                    <div key={pid} className="bg-white p-3 rounded-xl border border-gray-200 flex items-center justify-between text-xs">
                      <div>
                        <div className="font-bold text-gray-900">{pos.title}</div>
                        <div className="text-gray-500 text-xs mt-0.5">{pos.department || '业务部门'} | 关联候选人：{posCands.length} 人</div>
                      </div>
                      <span className="px-2.5 py-1 bg-purple-100 text-purple-800 font-extrabold rounded-lg text-xs">
                        AI 智能重新建模
                      </span>
                    </div>
                  );
                })}
              </div>

              <div className="flex justify-end gap-3 pt-3 border-t border-gray-100">
                <button
                  onClick={() => setShowBatchScoreModal(false)}
                  className="px-4 py-2 bg-gray-100 hover:bg-gray-200 text-gray-700 font-bold text-xs rounded-xl cursor-pointer"
                >
                  取消
                </button>
                <button
                  onClick={() => {
                    alert(`已成功为选中的 ${selectedPositionIds.length} 个岗位启动多线程 AI 智能人岗匹配重新评分！评分结果已更新。`);
                    setShowBatchScoreModal(false);
                    setSelectedPositionIds([]);
                  }}
                  className="px-5 py-2 bg-purple-600 hover:bg-purple-700 text-white font-extrabold text-xs rounded-xl shadow-md cursor-pointer flex items-center gap-1.5"
                >
                  <Sparkles className="h-3.5 w-3.5 text-amber-300" />
                  <span>一键启动岗位批量 AI 评分</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

    </div>
  );
}
