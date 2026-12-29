/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';
import {
  Sparkles,
  Briefcase,
  Check,
  X,
  MessageSquare,
  AlertTriangle,
  GraduationCap,
  ShieldCheck,
  Plus,
  RefreshCw,
  Search,
  FileText,
  Sliders,
  ChevronDown,
  ChevronUp
} from 'lucide-react';
import { Candidate, JobPosition } from '../types';

interface RoleWorkspaceViewsProps {
  currentRole: 'hiring_manager' | 'interviewer' | 'supplier';
  candidates: Candidate[];
  positions: JobPosition[];
  onUpdateCandidate: (updatedCand: Candidate) => void;
  onAddCandidate: (cand: Candidate) => void;
  lang?: 'zh' | 'en';
}

export default function RoleWorkspaceViews({
  currentRole,
  candidates,
  positions,
  onUpdateCandidate,
  onAddCandidate,
  lang = 'zh'
}: RoleWorkspaceViewsProps) {

  // States for Hiring Manager (用人部门二筛)
  const [selectedReviewCandId, setSelectedReviewCandId] = useState<string>(() => {
    const pending = candidates.find(c => c.status === 'pending_review');
    return pending ? pending.id : '';
  });
  const [reviewFeedback, setReviewFeedback] = useState('');
  const [showJdRef, setShowJdRef] = useState(false);

  // States for Interviewer
  const [selectedInterviewerCandId, setSelectedInterviewerCandId] = useState<string>(() => {
    const interviewCand = candidates.find(c => c.status === 'interview');
    return interviewCand ? interviewCand.id : '';
  });
  const [interviewerRatings, setInterviewerRatings] = useState({
    professional: 4,
    communication: 4,
    stability: 3,
    culturalFit: 4
  });
  const [interviewerNotes, setInterviewerNotes] = useState('');

  // States for Supplier
  const [selectedJobId, setSelectedJobId] = useState(positions[0]?.id || '');
  const [recName, setRecName] = useState('');
  const [recPhone, setRecPhone] = useState('');
  const [recSchool, setRecSchool] = useState('');
  const [recCompany, setRecCompany] = useState('');
  const [recSkills, setRecSkills] = useState('');

  // 1. HIRING MANAGER WORKSPACE (用人部门二筛)
  if (currentRole === 'hiring_manager') {
    const reviewCandidates = candidates.filter(c => c.status === 'pending_review');
    const activeReviewCand = candidates.find(c => c.id === selectedReviewCandId) || reviewCandidates[0];

    const handleHiringDecision = (decision: 'approve' | 'reject') => {
      if (!activeReviewCand) return;

      const nextStatus = decision === 'approve' ? 'interview' : 'rejected';
      const actionText = decision === 'approve' ? '用人部门二筛通过，已邀约安排面试' : '用人部门二筛未通过 (淘汰)';

      onUpdateCandidate({
        ...activeReviewCand,
        status: nextStatus,
        reviewerNotes: reviewFeedback,
        activityTimeline: [
          {
            title: actionText,
            operator: '用人部门负责人',
            time: new Date().toLocaleDateString() + ' ' + new Date().toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' }),
            details: reviewFeedback
          },
          ...(activeReviewCand.activityTimeline || [])
        ]
      });

      alert(lang === 'zh' ? '决策提交成功！系统已将面试通知和反馈信息沉淀至候选人日志中。' : 'Decision submitted successfully!');
      setReviewFeedback('');
      // Autoselect next pending
      const nextPending = reviewCandidates.find(c => c.id !== activeReviewCand.id);
      if (nextPending) setSelectedReviewCandId(nextPending.id);
    };

    return (
      <div className="space-y-6 animate-fade-in">
        <div className="bg-white border border-gray-150 p-5 rounded-2xl shadow-sm">
          <h3 className="font-bold text-sm text-gray-900 tracking-tight">用人部门招聘二筛工作面板</h3>
          <p className="text-[10px] text-gray-400 mt-0.5 font-medium">审阅HR初筛推荐的候选人结构化简历、评估AI人岗配比，直接录入业务部门筛选结果。</p>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
          {/* Left panel: list of pending (4 cols) */}
          <div className="lg:col-span-4 bg-white border border-gray-150 rounded-2xl p-4.5 space-y-4 shadow-sm">
            <h4 className="font-bold text-xs uppercase text-gray-400 tracking-wider">待二筛候选人列表 ({reviewCandidates.length}人)</h4>

            <div className="space-y-2.5">
              {reviewCandidates.map(c => (
                <button
                  key={c.id}
                  onClick={() => setSelectedReviewCandId(c.id)}
                  className={`w-full p-3.5 rounded-xl border text-left cursor-pointer transition-all flex items-center justify-between ${
                    (activeReviewCand && activeReviewCand.id === c.id) ? 'border-black bg-black text-white' : 'border-gray-200 hover:border-gray-300 bg-white text-gray-700'
                  }`}
                >
                  <div className="flex items-center space-x-2.5">
                    <span className={`h-7 w-7 rounded-full flex items-center justify-center font-bold text-xs ${
                      (activeReviewCand && activeReviewCand.id === c.id) ? 'bg-neutral-800 text-white' : 'bg-gray-100 text-gray-700'
                    }`}>
                      {c.avatar}
                    </span>
                    <div>
                      <span className="font-bold block text-xs">{c.name}</span>
                      <span className={`text-[10px] mt-0.5 block ${
                        (activeReviewCand && activeReviewCand.id === c.id) ? 'text-gray-300' : 'text-gray-400'
                      }`}>{c.education.split('·')[0]}</span>
                    </div>
                  </div>
                  <ChevronDown className="h-4 w-4 opacity-50" />
                </button>
              ))}

              {reviewCandidates.length === 0 && (
                <p className="text-center text-gray-400 py-8 italic">暂无流转到用人部门待筛的候选人。</p>
              )}
            </div>
          </div>

          {/* Right panel: candidate details & actions (8 cols) */}
          {activeReviewCand ? (
            <div className="lg:col-span-8 bg-white border border-gray-150 rounded-2xl p-6 shadow-sm space-y-6">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between border-b border-gray-100 pb-4 gap-4">
                <div className="flex items-center space-x-3">
                  <div className="h-12 w-12 bg-blue-50 border border-blue-100 text-blue-600 rounded-full flex items-center justify-center font-bold text-base">
                    {activeReviewCand.avatar}
                  </div>
                  <div>
                    <h3 className="font-bold text-lg text-black">{activeReviewCand.name} 的简历评估</h3>
                    <p className="text-xs text-gray-400 mt-1">
                      申报岗位: <span className="text-gray-800 font-bold">{activeReviewCand.position}</span> · 毕业院校: <span className="text-gray-600 font-semibold">{activeReviewCand.education}</span>
                    </p>
                  </div>
                </div>

                <div className="bg-blue-50 border border-blue-100/60 rounded-xl p-2.5 text-center shrink-0">
                  <p className="text-[9px] text-blue-500 font-bold uppercase">AI 建议匹配度</p>
                  <p className="text-lg font-black text-blue-600 mt-0.5">{activeReviewCand.matchScore}%</p>
                </div>
              </div>

              {/* Collapsible JD reference */}
              <div className="border border-gray-150 rounded-xl overflow-hidden bg-gray-50/20">
                <button
                  onClick={() => setShowJdRef(!showJdRef)}
                  className="w-full bg-gray-50 px-4 py-2 flex items-center justify-between font-bold text-xs text-gray-700 hover:bg-gray-100/60 cursor-pointer"
                >
                  <div className="flex items-center space-x-1.5">
                    <Briefcase className="h-4 w-4 text-gray-500" />
                    <span>查看关联招聘岗位 JD 职责要求</span>
                  </div>
                  {showJdRef ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                </button>
                {showJdRef && (
                  <div className="p-4 bg-white border-t border-gray-150 text-xs text-gray-600 leading-relaxed font-semibold whitespace-pre-wrap">
                    {positions.find(p => p.title.includes(activeReviewCand.position.split('(')[0]))?.jdText || '正在调取该岗位智能描述与考核重点...'}
                  </div>
                )}
              </div>

              {/* AI summary & Structured segments */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">

                {/* Highlights & Summary */}
                <div className="bg-blue-50/30 border border-blue-100/50 p-4.5 rounded-2xl space-y-3">
                  <h4 className="font-bold text-blue-800 text-xs flex items-center gap-1">
                    <Sparkles className="h-4 w-4" />
                    <span>AI 简历摘要 (用人部门业务透视)</span>
                  </h4>
                  <p className="text-xs text-gray-700 font-semibold leading-relaxed">
                    {activeReviewCand.aiSummary || '5年大流量产品规划经历，有卓越的A/B测试与多重漏斗归因沉淀。非常契合我司千万级日活 HR SaaS 升级架构设计。'}
                  </p>

                  <div className="space-y-1.5 pt-2 border-t border-blue-100/40">
                    <span className="text-[10px] text-gray-400 font-bold uppercase tracking-wider block">核心业务亮点：</span>
                    {activeReviewCand.aiHighlights?.map((hl, idx) => (
                      <div key={idx} className="flex items-start space-x-1.5 text-xs text-gray-700 font-bold">
                        <span className="text-emerald-500">✓</span>
                        <span>{hl}</span>
                      </div>
                    ))}
                  </div>
                </div>

                {/* Structured experience detail */}
                <div className="border border-gray-150 p-4.5 rounded-2xl space-y-3">
                  <h4 className="font-bold text-gray-800 text-xs">最近一份工作详情</h4>
                  {activeReviewCand.workHistory && activeReviewCand.workHistory[0] ? (
                    <div className="space-y-2">
                      <div className="flex justify-between font-bold text-black text-[11px]">
                        <span>{activeReviewCand.workHistory[0].company}</span>
                        <span className="text-gray-400 font-mono text-[9px]">{activeReviewCand.workHistory[0].period}</span>
                      </div>
                      <p className="text-xs font-semibold text-gray-600">{activeReviewCand.workHistory[0].position}</p>
                      <p className="text-gray-400 line-clamp-3 text-[10px] leading-relaxed whitespace-pre-wrap">{activeReviewCand.workHistory[0].desc}</p>
                    </div>
                  ) : (
                    <p className="text-xs text-gray-400 italic">暂无具体经历结构化展开。建议参阅原始PDF简历文件。</p>
                  )}
                </div>

              </div>

              {/* Risks box */}
              {activeReviewCand.aiRisks && activeReviewCand.aiRisks.length > 0 && (
                <div className="bg-amber-50/50 border border-amber-200/40 p-4 rounded-xl flex items-start space-x-2.5 text-xs text-amber-800">
                  <AlertTriangle className="h-4.5 w-4.5 text-amber-500 shrink-0" />
                  <div>
                    <span className="font-bold block">AI 重点考核风险提醒：</span>
                    <p className="mt-0.5 font-semibold text-amber-700">{activeReviewCand.aiRisks.join('、')}</p>
                  </div>
                </div>
              )}

              {/* Feedback form & Decisions */}
              <div className="space-y-3 pt-4 border-t border-gray-100">
                <label className="text-[10px] text-gray-400 font-bold uppercase tracking-wider">业务初筛评价/电访追问方向备注 (必填)</label>
                <textarea
                  placeholder="请输入您对该候选人简历的初步看法，或要求HR顾问在接下来的面试邀约电访中重点考量或追问的问题（如工作年限重合、千万级增长落地实绩等）"
                  value={reviewFeedback}
                  onChange={(e) => setReviewFeedback(e.target.value)}
                  className="w-full bg-gray-50 focus:bg-white border border-gray-200 focus:border-black rounded-xl p-3 text-xs font-semibold focus:outline-none min-h-[90px] transition-all"
                />

                <div className="flex justify-end gap-3.5 pt-2">
                  <button
                    onClick={() => handleHiringDecision('reject')}
                    disabled={!reviewFeedback.trim()}
                    className="px-5 py-2.5 border border-rose-200 hover:bg-rose-50 text-rose-700 font-bold text-xs rounded-xl cursor-pointer disabled:opacity-40 transition-colors"
                  >
                    不通过/淘汰
                  </button>
                  <button
                    onClick={() => handleHiringDecision('approve')}
                    disabled={!reviewFeedback.trim()}
                    className="px-6 py-2.5 bg-black hover:bg-neutral-800 text-white font-bold text-xs rounded-xl cursor-pointer disabled:opacity-40 transition-colors shadow-xs"
                  >
                    通过二筛并通知HR约面试
                  </button>
                </div>
              </div>
            </div>
          ) : (
            <div className="lg:col-span-8 bg-white border border-gray-150 rounded-2xl p-12 text-center text-gray-400">
              <ShieldCheck className="h-8 w-8 text-emerald-500 mx-auto mb-2" />
              <p className="font-bold">恭喜！当前无待二筛的候选人</p>
              <p className="text-[10px] mt-1">HR团队将会持续进行各大平台回流与初筛解析。</p>
            </div>
          )}
        </div>
      </div>
    );
  }

  // 2. INTERVIEWER WORKSPACE (面试官工作台)
  if (currentRole === 'interviewer') {
    const interviewCandidates = candidates.filter(c => c.status === 'interview');
    const activeInterviewCand = candidates.find(c => c.id === selectedInterviewerCandId) || interviewCandidates[0];

    const handleSubmitInterviewFeedback = () => {
      if (!activeInterviewCand) return;

      const scoreAvg = ((interviewerRatings.professional + interviewerRatings.communication + interviewerRatings.stability + interviewerRatings.culturalFit) / 4).toFixed(1);
      const logText = `面试官完成了第一轮技术/业务面试评估。综合分数: ${scoreAvg}星。意见: ${interviewerNotes}`;

      onUpdateCandidate({
        ...activeInterviewCand,
        status: 'offer', // Move forward to offer queue
        reviewerNotes: interviewerNotes,
        activityTimeline: [
          {
            title: `首轮技术面试打分结束: 【${scoreAvg}星】`,
            operator: '技术面试官',
            time: new Date().toLocaleDateString() + ' ' + new Date().toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' }),
            details: logText
          },
          ...(activeInterviewCand.activityTimeline || [])
        ]
      });

      alert(lang === 'zh' ? '面试反馈提交成功！该候选人档案已同步自动流转至【待发 Offer】队列，系统将自动发起通知邮箱合并。' : 'Feedback recorded!');
      setInterviewerNotes('');
      // Autoselect next
      const nextPending = interviewCandidates.find(c => c.id !== activeInterviewCand.id);
      if (nextPending) setSelectedInterviewerCandId(nextPending.id);
    };

    return (
      <div className="space-y-6 animate-fade-in">
        <div className="bg-white border border-gray-150 p-5 rounded-2xl shadow-sm">
          <h3 className="font-bold text-sm text-gray-900 tracking-tight">面试官专业评价控制台</h3>
          <p className="text-[10px] text-gray-400 mt-0.5 font-medium">查看今日面试安排，在 AI 推荐面试追问问题的辅助下对候选人进行多维度评估打分，并撰写录用反馈。</p>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">

          {/* Left panel: list (4 cols) */}
          <div className="lg:col-span-4 bg-white border border-gray-150 rounded-2xl p-4.5 space-y-4 shadow-sm">
            <h4 className="font-bold text-xs uppercase text-gray-400 tracking-wider">今日面试日程 ({interviewCandidates.length}人)</h4>

            <div className="space-y-2.5">
              {interviewCandidates.map(c => (
                <button
                  key={c.id}
                  onClick={() => setSelectedInterviewerCandId(c.id)}
                  className={`w-full p-3.5 rounded-xl border text-left cursor-pointer transition-all flex items-center justify-between ${
                    (activeInterviewCand && activeInterviewCand.id === c.id) ? 'border-[#1677FF] bg-[#1677FF] text-white shadow-xs' : 'border-gray-200 hover:border-blue-200 bg-white text-gray-700 hover:bg-blue-50/10'
                  }`}
                >
                  <div className="flex items-center space-x-2.5">
                    <span className={`h-7 w-7 rounded-full flex items-center justify-center font-bold text-xs ${
                      (activeInterviewCand && activeInterviewCand.id === c.id) ? 'bg-blue-800 text-white' : 'bg-blue-50 text-blue-700 border border-blue-100/40'
                    }`}>
                      {c.avatar}
                    </span>
                    <div>
                      <span className="font-bold block text-xs">{c.name}</span>
                      <span className={`text-[10px] mt-0.5 block ${
                        (activeInterviewCand && activeInterviewCand.id === c.id) ? 'text-gray-300' : 'text-gray-400'
                      }`}>{c.position}</span>
                    </div>
                  </div>
                  <ChevronDown className="h-4 w-4 opacity-50" />
                </button>
              ))}

              {interviewCandidates.length === 0 && (
                <p className="text-center text-gray-400 py-8 italic">今日暂无面试日程排期。</p>
              )}
            </div>
          </div>

          {/* Right panel: Evaluation Workspace (8 cols) */}
          {activeInterviewCand ? (
            <div className="lg:col-span-8 bg-white border border-gray-150 rounded-2xl p-6 shadow-sm space-y-6">

              <div className="flex items-center space-x-3 pb-4 border-b border-gray-100">
                <div className="h-11 w-11 bg-blue-50 border border-blue-100 text-blue-600 rounded-full flex items-center justify-center font-bold text-sm">
                  {activeInterviewCand.avatar}
                </div>
                <div>
                  <h3 className="font-bold text-base text-gray-900">{activeInterviewCand.name} - 正在面试中</h3>
                  <p className="text-[10px] text-gray-400 mt-0.5">申报岗位：{activeInterviewCand.position} · 本科院校：{activeInterviewCand.education}</p>
                </div>
              </div>

              {/* AI Interview Questions (Highly useful!) */}
              <div className="bg-blue-50/30 border border-blue-100/50 p-4 rounded-xl space-y-3">
                <h4 className="font-bold text-blue-800 text-xs flex items-center gap-1">
                  <Sparkles className="h-4 w-4 animate-pulse" />
                  <span>AI 智能面试辅佐问题（基于此简历的核心亮点与跳槽频度诊断生成）</span>
                </h4>

                <div className="space-y-2 text-xs text-gray-700 font-semibold leading-relaxed">
                  {activeInterviewCand.suggestedQuestions?.map((q, idx) => (
                    <div key={idx} className="bg-white p-2.5 rounded-lg border border-blue-100/30">
                      {idx + 1}. {q}
                    </div>
                  )) || (
                    <div className="bg-white p-2.5 rounded-lg border border-blue-100/30">
                      1. 请谈一谈您近期项目实绩中，高吞吐量架构调优的架构逻辑？
                    </div>
                  )}
                </div>
              </div>

              {/* Interactive evaluation sheet */}
              <div className="space-y-4">
                <h4 className="font-bold text-gray-800 text-xs">面试官打分评价表</h4>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-4.5 text-xs font-bold text-gray-700">

                  {/* Rating 1: Professional skill */}
                  <div className="space-y-2">
                    <div className="flex justify-between">
                      <span>技术深度与专业实战</span>
                      <span className="text-blue-600">{interviewerRatings.professional} / 5</span>
                    </div>
                    <input
                      type="range" min="1" max="5"
                      value={interviewerRatings.professional}
                      onChange={(e) => setInterviewerRatings({ ...interviewerRatings, professional: parseInt(e.target.value) })}
                      className="w-full h-1.5 bg-gray-200 rounded-lg appearance-none cursor-pointer accent-black focus:outline-none"
                    />
                  </div>

                  {/* Rating 2: Communication */}
                  <div className="space-y-2">
                    <div className="flex justify-between">
                      <span>团队沟通与表达统筹</span>
                      <span className="text-blue-600">{interviewerRatings.communication} / 5</span>
                    </div>
                    <input
                      type="range" min="1" max="5"
                      value={interviewerRatings.communication}
                      onChange={(e) => setInterviewerRatings({ ...interviewerRatings, communication: parseInt(e.target.value) })}
                      className="w-full h-1.5 bg-gray-200 rounded-lg appearance-none cursor-pointer accent-black focus:outline-none"
                    />
                  </div>

                  {/* Rating 3: Stability */}
                  <div className="space-y-2">
                    <div className="flex justify-between">
                      <span>稳定性与跳槽耐受力</span>
                      <span className="text-blue-600">{interviewerRatings.stability} / 5</span>
                    </div>
                    <input
                      type="range" min="1" max="5"
                      value={interviewerRatings.stability}
                      onChange={(e) => setInterviewerRatings({ ...interviewerRatings, stability: parseInt(e.target.value) })}
                      className="w-full h-1.5 bg-gray-200 rounded-lg appearance-none cursor-pointer accent-black focus:outline-none"
                    />
                  </div>

                  {/* Rating 4: Culture match */}
                  <div className="space-y-2">
                    <div className="flex justify-between">
                      <span>企业文化认同与价值观契合</span>
                      <span className="text-blue-600">{interviewerRatings.culturalFit} / 5</span>
                    </div>
                    <input
                      type="range" min="1" max="5"
                      value={interviewerRatings.culturalFit}
                      onChange={(e) => setInterviewerRatings({ ...interviewerRatings, culturalFit: parseInt(e.target.value) })}
                      className="w-full h-1.5 bg-gray-200 rounded-lg appearance-none cursor-pointer accent-black focus:outline-none"
                    />
                  </div>

                </div>
              </div>

              {/* qualitative notes */}
              <div className="space-y-3">
                <label className="text-[10px] text-gray-400 font-bold uppercase tracking-wider">面试定性评价及最终决议（必填）</label>
                <textarea
                  placeholder="请在此详细录入对候选人的首轮专业面评、项目细节反馈（例如，重点验证其千万级项目微服务容灾演练指标等真实性，评价其编码功力或Owner意识是否到位）"
                  value={interviewerNotes}
                  onChange={(e) => setInterviewerNotes(e.target.value)}
                  className="w-full bg-gray-50 focus:bg-white border border-gray-200 focus:border-black rounded-xl p-3 text-xs font-semibold focus:outline-none min-h-[90px] transition-all"
                />

                <div className="flex justify-end pt-2">
                  <button
                    onClick={handleSubmitInterviewFeedback}
                    disabled={!interviewerNotes.trim()}
                    className="px-6 py-2.5 bg-black hover:bg-neutral-800 text-white font-bold text-xs rounded-xl cursor-pointer disabled:opacity-40 shadow-xs transition-all"
                  >
                    提交面试决议并流转 HR
                  </button>
                </div>
              </div>

            </div>
          ) : (
            <div className="lg:col-span-8 bg-white border border-gray-150 rounded-2xl p-12 text-center text-gray-400">
              <ShieldCheck className="h-8 w-8 text-emerald-500 mx-auto mb-2" />
              <p className="font-bold">今日没有排期的面试任务</p>
              <p className="text-[10px] mt-1">您可以合理安排其他研发及架构管理事项。</p>
            </div>
          )}

        </div>
      </div>
    );
  }

  // 3. SUPPLIER / HEADHUNTER GATEWAY (供应商/猎头专属面板)
  if (currentRole === 'supplier') {
    const supplierCandidates = candidates.filter(c => c.channel === '供应商推荐');
    const activePosition = positions.find(p => p.id === selectedJobId) || positions[0];

    const handleSupplierRecommend = (e: React.FormEvent) => {
      e.preventDefault();
      if (!recName.trim() || !recPhone.trim() || !recSchool.trim()) return;

      const newCand: Candidate = {
        id: 'cand_sup_' + Math.random().toString(36).substr(2, 5),
        name: recName,
        position: activePosition ? activePosition.title : '前端架构专家',
        avatar: recName[0] || '推',
        channel: '供应商推荐',
        phone: recPhone,
        email: `${recName.toLowerCase()}@example.invalid`,
        status: 'resume_review',
        matchScore: Math.floor(75 + Math.random() * 20),
        updateTime: new Date().toLocaleDateString(),
        skills: recSkills.split(',').map(s => s.trim()).filter(Boolean),
        education: `${recSchool} · 本科`,
        experience: `由外部猎头渠道推荐，候选人拥有 ${recCompany || '未知'} 相关的实操背景，正在看新机会。`,
        lastCompany: recCompany || '保密',
        gender: '男',
        age: 29,
        workYears: 5,
        degree: '本科',
        major: '计算机科学',
        parseStatus: 'success',
        dedupStatus: 'no_repeat',
        completeness: 80,
        aiSummary: '猎头渠道推荐候选人。工作稳定性较好，主攻技术领域，已启动去重碰撞隔离防翻单。'
      };

      onAddCandidate(newCand);
      alert(lang === 'zh' ? '候选人推荐成功！防翻单安全锁已自动落锁。HR部门将在今日完成初筛。' : 'Recommendation submitted successfully!');

      // Reset
      setRecName('');
      setRecPhone('');
      setRecSchool('');
      setRecCompany('');
      setRecSkills('');
    };

    return (
      <div className="space-y-6 animate-fade-in">
        <div className="bg-white border border-gray-150 p-5 rounded-2xl shadow-sm">
          <h3 className="font-bold text-sm text-gray-900 tracking-tight flex items-center gap-1.5">
            <ShieldCheck className="h-5 w-5 text-blue-500" />
            <span>世纪云猎供应商协作协同端</span>
          </h3>
          <p className="text-[10px] text-gray-400 mt-0.5 font-medium">外部猎头、供应商推荐专属通道。实时审视企业开放需求，极速推单查重，保护推荐业绩，信息防翻单。</p>
        </div>

        {/* Warning Badge */}
        <div className="bg-amber-50 border border-amber-200/50 p-4 rounded-xl flex items-start space-x-2.5 text-xs text-amber-800">
          <AlertTriangle className="h-4.5 w-4.5 text-amber-500 shrink-0" />
          <div>
            <span className="font-bold block">供应商数据隔离保护中：</span>
            <p className="mt-0.5 font-semibold text-amber-700/90">作为合作伙伴，您的权限仅限审视当前关联开放的职位列表及您本人推荐的候选人流转记录。企业主人才库、云猎自动API等功能已依据保密协议进行安全隔离遮蔽。</p>
          </div>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">

          {/* Left column: Submit Recommender (6 cols) */}
          <div className="lg:col-span-6 bg-white border border-gray-150 rounded-2xl p-6 shadow-sm space-y-5">
            <h4 className="font-bold text-sm text-gray-900 tracking-tight">上传推荐候选人简历</h4>

            <form onSubmit={handleSupplierRecommend} className="space-y-4 text-xs">
              <div className="grid grid-cols-2 gap-4">
                <div className="space-y-1">
                  <label className="text-[10px] text-gray-400 font-bold uppercase">候选人演示姓名 *</label>
                  <input
                    type="text" required placeholder="如 样例录入01"
                    value={recName} onChange={(e) => setRecName(e.target.value)}
                    className="w-full bg-gray-50 border border-gray-200 rounded-lg p-2.5 focus:outline-none"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-[10px] text-gray-400 font-bold uppercase">电话 (唯一防重碰撞项) *</label>
                  <input
                    type="tel" required placeholder="13XXXXXXXXX"
                    value={recPhone} onChange={(e) => setRecPhone(e.target.value)}
                    className="w-full bg-gray-50 border border-gray-200 rounded-lg p-2.5 focus:outline-none"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <label className="text-[10px] text-gray-400 font-bold uppercase">推荐目标职位 *</label>
                <select
                  value={selectedJobId} onChange={(e) => setSelectedJobId(e.target.value)}
                  className="w-full bg-gray-50 border border-gray-200 rounded-lg p-2.5 focus:outline-none font-semibold text-xs text-gray-700"
                >
                  {positions.map(p => (
                    <option key={p.id} value={p.id}>{p.title} ({p.salary})</option>
                  ))}
                </select>
              </div>

              <div className="grid grid-cols-2 gap-4">
                <div className="space-y-1">
                  <label className="text-[10px] text-gray-400 font-bold uppercase">毕业院校 *</label>
                  <input
                    type="text" required placeholder="如 示例院校12"
                    value={recSchool} onChange={(e) => setRecSchool(e.target.value)}
                    className="w-full bg-gray-50 border border-gray-200 rounded-lg p-2.5 focus:outline-none"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-[10px] text-gray-400 font-bold uppercase">最近供职企业</label>
                  <input
                    type="text" placeholder="如 拼多多"
                    value={recCompany} onChange={(e) => setRecCompany(e.target.value)}
                    className="w-full bg-gray-50 border border-gray-200 rounded-lg p-2.5 focus:outline-none"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <label className="text-[10px] text-gray-400 font-bold uppercase">核心技能关键词 (用逗号隔开)</label>
                <input
                  type="text" placeholder="如 React, TypeScript, Low-Code"
                  value={recSkills} onChange={(e) => setRecSkills(e.target.value)}
                  className="w-full bg-gray-50 border border-gray-200 rounded-lg p-2.5 focus:outline-none"
                />
              </div>

              <div className="pt-2 border-t border-gray-100">
                <button
                  type="submit"
                  className="w-full py-2.5 bg-black hover:bg-neutral-800 text-white font-bold rounded-xl cursor-pointer shadow-xs transition-colors"
                >
                  提交防翻单重合碰撞并上传
                </button>
              </div>
            </form>
          </div>

          {/* Right column: Recommendation progress list (6 cols) */}
          <div className="lg:col-span-6 space-y-6">

            {/* Recommendation list */}
            <div className="bg-white border border-gray-150 rounded-2xl p-5 shadow-sm space-y-4">
              <h4 className="font-bold text-sm text-gray-900 tracking-tight">我的推荐流转记录 ({supplierCandidates.length}人)</h4>

              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs border-collapse">
                  <thead>
                    <tr className="bg-gray-50 border-b border-gray-150 text-gray-400 font-bold select-none text-[9px] uppercase tracking-wider">
                      <th className="p-3">姓名</th>
                      <th className="p-3">意向职位</th>
                      <th className="p-3 text-center">AI 匹配度</th>
                      <th className="p-3 text-center">流转阶段</th>
                      <th className="p-3 text-right">时间</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-gray-100 font-medium text-gray-700">
                    {supplierCandidates.map(c => (
                      <tr key={c.id}>
                        <td className="p-3">
                          <div>
                            <p className="font-bold text-gray-900">{c.name}</p>
                            <p className="text-[10px] text-gray-400 mt-0.5">{c.education.split('·')[0]}</p>
                          </div>
                        </td>
                        <td className="p-3 truncate max-w-[110px]" title={c.position}>{c.position}</td>
                        <td className="p-3 text-center">
                          <span className="font-mono font-bold text-blue-600">{c.matchScore}%</span>
                        </td>
                        <td className="p-3 text-center">
                          <span className={`px-2 py-0.5 rounded-full text-[9px] font-bold inline-block ${
                            c.status === 'rejected' ? 'bg-rose-50 text-rose-600 border border-rose-100' :
                            c.status === 'interview' ? 'bg-blue-50 text-blue-600 border border-blue-100' :
                            c.status === 'offer' ? 'bg-emerald-50 text-emerald-600 border border-emerald-100' :
                            'bg-gray-50 text-gray-500'
                          }`}>
                            {c.status === 'resume_review' && '简历初筛'}
                            {c.status === 'interview' && '面试邀约'}
                            {c.status === 'offer' && '待发Offer'}
                            {c.status === 'rejected' && '已淘汰'}
                          </span>
                        </td>
                        <td className="p-3 text-right font-mono text-gray-400 text-[10px]">{c.updateTime}</td>
                      </tr>
                    ))}

                    {supplierCandidates.length === 0 && (
                      <tr>
                        <td colSpan={5} className="p-8 text-center text-gray-400 italic">
                          暂无您的历史推单记录。
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>

          </div>

        </div>
      </div>
    );
  }

  return null;
}
