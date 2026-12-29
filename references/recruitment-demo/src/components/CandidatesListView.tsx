/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';
import {
  Sparkles,
  Search,
  Filter,
  ArrowRight,
  FolderPlus,
  UserPlus,
  Play,
  ChevronRight,
  AlertTriangle,
  ArrowUpRight,
  Mail,
  Calendar,
  Check,
  FileText,
  Copy,
} from 'lucide-react';
import { Candidate } from '../types';
import AIScoreDetailsModal from './AIScoreDetailsModal';

async function copyTextWithFallback(text: string) {
  try { if (navigator.clipboard && window.isSecureContext) { await navigator.clipboard.writeText(text); return true; } } catch {}
  try { const area=document.createElement('textarea'); area.value=text; area.style.position='fixed'; area.style.opacity='0'; document.body.appendChild(area); area.focus(); area.select(); const ok=document.execCommand('copy'); area.remove(); return ok; } catch { return false; }
}

interface CandidatesListViewProps {
  candidates: Candidate[];
  onSelectCandidate: (cand: Candidate) => void;
  onUpdateCandidate: (updatedCand: Candidate) => void;
  lang?: 'zh' | 'en';
}

export default function CandidatesListView({
  candidates,
  onSelectCandidate,
  onUpdateCandidate,
  lang = 'zh'
}: CandidatesListViewProps) {

  // Search state
  const [searchTerm, setSearchTerm] = useState('');
  const [channelFilter, setChannelFilter] = useState('ALL');
  const [statusFilter, setStatusFilter] = useState('ALL');

  // Interactive AI Score Details modal trigger state
  const [selectedAIExplainCand, setSelectedAIExplainCand] = useState<Candidate | null>(null);

  // Multi-select state for unified batch management
  const [selectedCandidateIds, setSelectedCandidateIds] = useState<string[]>([]);
  const [showBatchInterviewModal, setShowBatchInterviewModal] = useState(false);
  const [batchInterviewType, setBatchInterviewType] = useState<'business' | 'hr' | 'ai'>('ai');
  const [batchNotifyPlatform, setBatchNotifyPlatform] = useState(true);
  const [batchNotifyEmail, setBatchNotifyEmail] = useState(true);
  const [batchNotifyBusiness, setBatchNotifyBusiness] = useState(true);

  // Map database status to display stages
  const getStatusDisplay = (status: Candidate['status']) => {
    switch (status) {
      case 'resume_review': return { text: '简历接入 / 待初筛', color: 'bg-amber-50 text-amber-700 border-amber-100' };
      case 'pending_review': return { text: '用人部门筛选中', color: 'bg-blue-50 text-blue-700 border-blue-100' };
      case 'interview': return { text: '面试安排中', color: 'bg-blue-50 text-blue-700 border-blue-100' };
      case 'offer': return { text: 'Offer确认中', color: 'bg-emerald-50 text-emerald-700 border-emerald-100' };
      case 'onboarded': return { text: '已办理入职', color: 'bg-teal-50 text-teal-700 border-teal-100' };
      case 'rejected': return { text: '不通过/归档', color: 'bg-gray-50 text-gray-500 border-gray-200' };
      case 'archived': return { text: '已归入人才库', color: 'bg-purple-50 text-purple-700 border-purple-100' };
      default: return { text: '处理中', color: 'bg-gray-50 text-gray-600 border-gray-200' };
    }
  };

  // Filter logic
  const filteredCandidates = candidates.filter(cand => {
    const matchesSearch =
      (cand.name || '').includes(searchTerm) ||
      (cand.position || '').includes(searchTerm) ||
      (cand.lastCompany && (cand.lastCompany || '').includes(searchTerm));

    const matchesChannel = channelFilter === 'ALL' || cand.channel === channelFilter;
    const matchesStatus = statusFilter === 'ALL' || cand.status === statusFilter;

    return matchesSearch && matchesChannel && matchesStatus;
  });

  const getCandidateInterviewLinks = (cand: Candidate) => {
    let rules: any[] = [];
    try { rules = JSON.parse(localStorage.getItem('s_ai_interview_booking_rules_v4') || '[]'); } catch { rules = []; }
    const normalized = (value: string) => (value || '').replace(/[（(].*$/, '').trim();
    const candidatePosition = normalized(cand.position || '');
    const matchedRule = rules.find((rule) => {
      const rulePosition = normalized(rule.positionTitle || '');
      return rule.interviewStageType === 'hr' && (candidatePosition === rulePosition || candidatePosition.includes(rulePosition) || rulePosition.includes(candidatePosition));
    }) || rules.find((rule) => rule.interviewStageType === 'hr') || rules[0];
    const positionId = matchedRule?.positionId || '';
    const token = `candidate-${cand.id}`;
    return {
      candidate: `#/candidate-interview?token=${token}&candidateId=${encodeURIComponent(cand.id)}&positionId=${encodeURIComponent(positionId)}`,
      business: `#/business-interview?candidateId=${encodeURIComponent(cand.id)}`
    };
  };

  const copyCandidateInvite = async (cand: Candidate) => {
    const link = getCandidateInterviewLinks(cand).candidate;
    const ok=await copyTextWithFallback(`${window.location.origin}${window.location.pathname}${link}`);
    alert(ok?`已复制 ${cand.name} 的候选人面试邀请链接。`:'复制失败，请手动选择链接。');
  };

  const handleAdvanceState = (cand: Candidate) => {
    let next: Candidate['status'] = 'interview';
    if (cand.status === 'resume_review' || cand.status === 'pending_review') {
      next = 'interview';
    } else if (cand.status === 'interview') {
      next = 'offer';
    } else if (cand.status === 'offer') {
      next = 'onboarded';
    } else {
      next = 'resume_review';
    }

    onUpdateCandidate({
      ...cand,
      status: next,
      updateTime: new Date().toLocaleDateString()
    });
    alert(`成功将候选人 ${cand.name} 推进至：${getStatusDisplay(next).text}`);
  };

  return (
    <div className="space-y-6 animate-fade-in select-none">

      {/* Top Banner: AI Resume Score vs AI Interview Score Dashboard */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        {/* Card 1: AI 简历评分看板 */}
        <div className="bg-gradient-to-r from-blue-500/10 via-indigo-500/5 to-white border border-blue-200/80 p-4 rounded-2xl shadow-2xs flex items-center justify-between">
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <span className="p-2 bg-blue-600 text-white rounded-xl shadow-xs">
                <FileText className="h-4 w-4" />
              </span>
              <div>
                <span className="text-[10px] font-black text-blue-700 uppercase tracking-wider block">AI 简历评估看板</span>
                <span className="text-xs font-black text-gray-900">简历匹配度 & 人岗对标分</span>
              </div>
            </div>
            <p className="text-[11px] text-gray-500 font-medium pt-1">根据岗位 JD 硬性指标与工作经验自动分析解析打分</p>
          </div>

          <div className="flex items-center gap-4 border-l border-blue-150 pl-4">
            <div className="text-center">
              <span className="text-[10px] text-gray-400 font-bold block">平均简历得分</span>
              <span className="text-xl font-black text-blue-900 font-mono">
                {Math.round(candidates.reduce((acc, c) => acc + (c.aiResumeScore || c.matchScore || 85), 0) / (candidates.length || 1))}
                <span className="text-xs font-bold text-blue-600"> 分</span>
              </span>
            </div>
            <div className="text-center">
              <span className="text-[10px] text-gray-400 font-bold block">高匹配简历 (85+)</span>
              <span className="text-xl font-black text-emerald-700 font-mono">
                {candidates.filter(c => (c.aiResumeScore || c.matchScore || 85) >= 85).length}
                <span className="text-xs font-bold text-emerald-600"> 人</span>
              </span>
            </div>
          </div>
        </div>

        {/* Card 2: AI 面试评分看板 */}
        <div className="bg-gradient-to-r from-purple-500/10 via-pink-500/5 to-white border border-purple-200/80 p-4 rounded-2xl shadow-2xs flex items-center justify-between">
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <span className="p-2 bg-purple-600 text-white rounded-xl shadow-xs">
                <Sparkles className="h-4 w-4 text-amber-300" />
              </span>
              <div>
                <span className="text-[10px] font-black text-purple-700 uppercase tracking-wider block">AI 面试评估看板</span>
                <span className="text-xs font-black text-gray-900">面试表现分 & 面评综合分</span>
              </div>
            </div>
            <p className="text-[11px] text-gray-500 font-medium pt-1">由 AI 语音/文字面试互动及考官面评综合计算</p>
          </div>

          <div className="flex items-center gap-4 border-l border-purple-150 pl-4">
            <div className="text-center">
              <span className="text-[10px] text-gray-400 font-bold block">平均面试得分</span>
              <span className="text-xl font-black text-purple-900 font-mono">
                {Math.round(candidates.reduce((acc, c) => acc + (c.aiInterviewScore || (c.matchScore ? Math.min(100, c.matchScore + 2) : 88)), 0) / (candidates.length || 1))}
                <span className="text-xs font-bold text-purple-600"> 分</span>
              </span>
            </div>
            <div className="text-center">
              <span className="text-[10px] text-gray-400 font-bold block">推荐录用 (85+)</span>
              <span className="text-xl font-black text-purple-700 font-mono">
                {candidates.filter(c => (c.aiInterviewScore || (c.matchScore ? Math.min(100, c.matchScore + 2) : 88)) >= 85).length}
                <span className="text-xs font-bold text-purple-600"> 人</span>
              </span>
            </div>
          </div>
        </div>
      </div>

      {/* 1. Header Toolbar */}
      <div className="flex flex-col md:flex-row justify-between items-start md:items-center bg-white border border-gray-100 p-4.5 rounded-2xl shadow-2xs gap-4">
        <div>
          <h2 className="text-base font-bold text-gray-950 tracking-tight">候选人档案库</h2>
          <p className="text-[11px] text-gray-400 mt-0.5">以 Excel 横排高密度表格整合，支持通过点击 AI 评分即时调取分维度的评估报告与追问指南。</p>
        </div>

        {/* Quick Search & Filter tools */}
        <div className="flex flex-wrap items-center gap-2.5 w-full md:w-auto">
          <div className="relative flex-1 md:flex-initial">
            <Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400" />
            <input
              type="text"
              placeholder="搜索姓名、供职前司、岗位..."
              value={searchTerm}
              onChange={(e) => setSearchTerm(e.target.value)}
              className="pl-9 pr-4 py-1.8 bg-gray-50 border border-gray-200 hover:border-gray-300 rounded-xl text-xs font-medium w-full md:w-60 focus:outline-none focus:border-black"
            />
          </div>

          <select
            value={channelFilter}
            onChange={(e) => setChannelFilter(e.target.value)}
            className="px-3 py-1.8 bg-gray-50 border border-gray-200 rounded-xl text-xs font-semibold text-gray-600 focus:outline-none focus:border-black cursor-pointer"
          >
            <option value="ALL">所有渠道来源</option>
            <option value="世纪云猎">世纪云猎</option>
            <option value="员工内推">员工内推</option>
            <option value="手动录入">手动录入</option>
            <option value="批量导入">批量导入</option>
            <option value="邮箱导入">邮箱导入</option>
          </select>

          <select
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
            className="px-3 py-1.8 bg-gray-50 border border-gray-200 rounded-xl text-xs font-semibold text-gray-600 focus:outline-none focus:border-black cursor-pointer"
          >
            <option value="ALL">所有流程状态</option>
            <option value="resume_review">待初筛</option>
            <option value="interview">面试中</option>
            <option value="offer">Offer发放</option>
            <option value="onboarded">已入职</option>
            <option value="archived">已归人才库</option>
          </select>
        </div>
      </div>

      {/* BATCH OPERATION TOOLBAR */}
      {selectedCandidateIds.length > 0 && (
        <div className="bg-gradient-to-r from-blue-900 via-indigo-900 to-slate-900 text-white p-3.5 px-5 rounded-2xl shadow-lg flex flex-wrap items-center justify-between gap-3 animate-scale-up">
          <div className="flex items-center gap-3">
            <span className="px-2.5 py-1 bg-blue-500/30 text-blue-200 font-extrabold text-xs rounded-xl border border-blue-400/30">
              已选中 {selectedCandidateIds.length} 项
            </span>
            <span className="text-xs font-bold text-gray-200">候选人统一批量管理：</span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              onClick={() => setShowBatchInterviewModal(true)}
              className="px-3.5 py-1.5 bg-blue-600 hover:bg-blue-500 text-white font-black text-xs rounded-xl transition-all shadow-md cursor-pointer flex items-center gap-1.5"
            >
              <Calendar className="h-4 w-4" />
              <span>一键统一批量面试邀约</span>
            </button>

            <button
              onClick={() => {
                selectedCandidateIds.forEach(id => {
                  const target = candidates.find(c => c.id === id);
                  if (target) onUpdateCandidate({ ...target, status: 'interview', updateTime: new Date().toLocaleDateString() });
                });
                alert(`已批量推进 ${selectedCandidateIds.length} 位候选人至【面试安排】阶段！`);
                setSelectedCandidateIds([]);
              }}
              className="px-3 py-1.5 bg-emerald-600 hover:bg-emerald-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
            >
              批量标记合适
            </button>

            <button
              onClick={() => {
                selectedCandidateIds.forEach(id => {
                  const target = candidates.find(c => c.id === id);
                  if (target) onUpdateCandidate({ ...target, status: 'rejected', updateTime: new Date().toLocaleDateString() });
                });
                alert(`已批量标记 ${selectedCandidateIds.length} 位候选人为【淘汰/不合适】！`);
                setSelectedCandidateIds([]);
              }}
              className="px-3 py-1.5 bg-rose-600 hover:bg-rose-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
            >
              批量标记不合适
            </button>

            <button
              onClick={() => {
                selectedCandidateIds.forEach(id => {
                  const target = candidates.find(c => c.id === id);
                  if (target) onUpdateCandidate({ ...target, status: 'archived', updateTime: new Date().toLocaleDateString() });
                });
                alert(`已将 ${selectedCandidateIds.length} 位候选人归入【人才库】！`);
                setSelectedCandidateIds([]);
              }}
              className="px-3 py-1.5 bg-purple-600 hover:bg-purple-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
            >
              批量归入人才库
            </button>

            <button
              onClick={() => setSelectedCandidateIds([])}
              className="px-3 py-1.5 bg-white/10 hover:bg-white/20 text-gray-200 font-bold text-xs rounded-xl border border-white/20 transition-all cursor-pointer"
            >
              取消选择
            </button>
          </div>
        </div>
      )}

      {/* 2. Candidate Excel Horizontal Table Layout */}
      <div className="bg-white border border-gray-100 rounded-2xl shadow-2xs overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="bg-gray-50 border-b border-gray-100 text-gray-400 font-bold select-none text-[9.5px] uppercase tracking-wider">
                <th className="p-4 pl-5 w-10">
                  <input
                    type="checkbox"
                    checked={filteredCandidates.length > 0 && selectedCandidateIds.length === filteredCandidates.length}
                    onChange={(e) => {
                      if (e.target.checked) {
                        setSelectedCandidateIds(filteredCandidates.map(c => c.id));
                      } else {
                        setSelectedCandidateIds([]);
                      }
                    }}
                    className="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 cursor-pointer"
                  />
                </th>
                <th className="p-4">候选人姓名</th>
                <th className="p-4">当前申请岗位</th>
                <th className="p-4">来源渠道</th>
                <th className="p-4">最近任职前司</th>
                <th className="p-4">当前职位</th>
                <th className="p-4 text-center">工作年限</th>
                <th className="p-4">流程生命周期</th>
                <th className="p-4 text-center">AI 简历评分</th>
                <th className="p-4 text-center">AI 面试评分</th>
                <th className="p-4">AI 推荐结论</th>
                <th className="p-4">风险标签</th>
                <th className="p-4">更新时间</th>
                <th className="p-4 text-right pr-5">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-100 font-medium text-gray-700">
              {filteredCandidates.map((cand) => {
                const statusInfo = getStatusDisplay(cand.status);

                // Derive mock risk tags
                const getRiskTag = (score: number) => {
                  if (score >= 85) return { text: '低波动性', color: 'bg-emerald-50 text-emerald-700 border-emerald-100/60' };
                  if (score >= 75) return { text: '稳定性待确认', color: 'bg-amber-50 text-amber-700 border-amber-100/60' };
                  return { text: '近期频繁跳槽', color: 'bg-rose-50 text-rose-700 border-rose-100/60' };
                };

                const riskTag = getRiskTag(cand.matchScore);

                return (
                  <tr key={cand.id} className={`hover:bg-gray-50/45 transition-colors ${selectedCandidateIds.includes(cand.id) ? 'bg-blue-50/30' : ''}`}>
                    {/* Multi-select Checkbox */}
                    <td className="p-4 pl-5 w-10">
                      <input
                        type="checkbox"
                        checked={selectedCandidateIds.includes(cand.id)}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setSelectedCandidateIds(prev => [...prev, cand.id]);
                          } else {
                            setSelectedCandidateIds(prev => prev.filter(id => id !== cand.id));
                          }
                        }}
                        className="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 cursor-pointer"
                      />
                    </td>

                    {/* Name -> triggers full detail view */}
                    <td className="p-4 pl-5">
                      <div
                        onClick={() => onSelectCandidate(cand)}
                        className="flex items-center space-x-2.5 cursor-pointer group"
                      >
                        <span className="h-7.5 w-7.5 rounded-full bg-blue-600 text-white flex items-center justify-center font-bold text-[10.5px] group-hover:scale-102 transition-transform shrink-0 shadow-3xs">
                          {cand.avatar}
                        </span>
                        <div>
                          <span className="font-bold text-gray-950 group-hover:text-blue-600 transition-colors block flex items-center gap-0.5">
                            <span>{cand.name}</span>
                            <ArrowUpRight className="h-3 w-3 text-gray-300 group-hover:text-blue-500 opacity-0 group-hover:opacity-100 transition-all" />
                          </span>
                          <span className="text-[10px] text-gray-400 mt-0.5 block">{cand.education.split(' • ')[0]}</span>
                        </div>
                      </div>
                    </td>

                    <td className="p-4 font-bold text-gray-800 truncate max-w-[130px]" title={cand.position}>
                      {cand.position.split(' (')[0]}
                    </td>

                    <td className="p-4">
                      <span className={`px-2 py-0.5 rounded text-[9.5px] font-bold border ${
                        cand.channel === '世纪云猎' ? 'bg-blue-50/50 text-blue-700 border-blue-100/60' :
                        'bg-gray-50 text-gray-600 border-gray-200'
                      }`}>
                        {cand.channel}
                      </span>
                    </td>

                    <td className="p-4 text-gray-800 font-semibold truncate max-w-[120px]" title={cand.lastCompany || '暂无'}>
                      {cand.lastCompany || '自由职业/无'}
                    </td>

                    <td className="p-4 text-gray-400 font-medium truncate max-w-[100px]">{cand.currentPosition || '资深开发/研发'}</td>

                    <td className="p-4 text-center font-mono font-bold text-gray-500">{cand.workYears || Math.floor(Math.random() * 5) + 2}年</td>

                    <td className="p-4">
                      <span className={`px-2.5 py-0.8 rounded-full text-[9px] font-bold border inline-block ${statusInfo.color}`}>
                        {statusInfo.text}
                      </span>
                    </td>

                    {/* AI 简历评分 -> click triggers deep explanation modal */}
                    <td className="p-4 text-center">
                      <button
                        onClick={() => setSelectedAIExplainCand(cand)}
                        className="font-mono font-black text-xs text-blue-700 bg-blue-50 hover:bg-blue-100 px-2 py-1 rounded-lg border border-blue-150 transition-colors cursor-pointer inline-flex items-center gap-1"
                        title="点击获取 AI 简历评分可解释性依据"
                      >
                        <FileText className="h-3 w-3 text-blue-500" />
                        <span>{cand.aiResumeScore || cand.matchScore}分</span>
                      </button>
                    </td>

                    {/* AI 面试评分 -> click triggers deep explanation modal */}
                    <td className="p-4 text-center">
                      <button
                        onClick={() => setSelectedAIExplainCand(cand)}
                        className="font-mono font-black text-xs text-purple-800 bg-purple-50 hover:bg-purple-100 px-2 py-1 rounded-lg border border-purple-200 transition-colors cursor-pointer inline-flex items-center gap-1"
                        title="点击获取 AI 面试评分与考官综合面评"
                      >
                        <Sparkles className="h-3 w-3 text-purple-600 animate-pulse" />
                        <span>{cand.aiInterviewScore || (cand.matchScore ? Math.min(100, Math.max(60, cand.matchScore + 2)) : 88)}分</span>
                      </button>
                    </td>

                    <td className="p-4 font-bold text-gray-900 text-[10.5px]">
                      {cand.matchScore >= 80 ? '推荐面试' : '合格/待定'}
                    </td>

                    <td className="p-4">
                      <span className={`px-2 py-0.5 rounded text-[9.5px] font-bold border ${riskTag.color}`}>
                        {riskTag.text}
                      </span>
                    </td>

                    <td className="p-4 font-mono text-gray-400 text-[9px]">{cand.updateTime || '2026/06/25'}</td>

                    <td className="p-4 text-right pr-5">
                      <div className="flex items-center justify-end space-x-1.5">
                        <button
                          onClick={() => onSelectCandidate(cand)}
                          className="text-[10px] bg-white border border-gray-200 hover:border-black text-gray-700 hover:text-black font-bold px-2 py-1 rounded-lg transition-all cursor-pointer"
                        >
                          查看简历
                        </button>
                        <button
                          onClick={() => copyCandidateInvite(cand)}
                          className="inline-flex items-center gap-1 text-[9px] bg-blue-50 border border-blue-100 hover:bg-blue-100 text-blue-700 font-bold px-2 py-1 rounded-lg transition-all cursor-pointer"
                          title="复制候选人预约面试链接"
                        >
                          <Copy className="h-3 w-3" /> 候选人链接
                        </button>
                        <button
                          onClick={() => handleAdvanceState(cand)}
                          className="text-[10px] bg-neutral-950 hover:bg-black text-white font-bold px-2 py-1 rounded-lg transition-all cursor-pointer"
                          title="一键推入下一流转环节"
                        >
                          推进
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

      {/* REUSABLE AISCORE EXPLANATION MODAL TRIGGER */}
      {selectedAIExplainCand && (
        <AIScoreDetailsModal
          candidate={selectedAIExplainCand}
          isOpen={true}
          onClose={() => setSelectedAIExplainCand(null)}
        />
      )}

      {/* UNIFIED BATCH INTERVIEW INVITATION MODAL */}
      {showBatchInterviewModal && (
        <div className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-3xl max-w-xl w-full shadow-2xl border border-gray-100 overflow-hidden animate-scale-up">
            <div className="bg-gradient-to-r from-blue-900 to-indigo-900 p-5 text-white flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Calendar className="h-5 w-5 text-blue-300" />
                <h3 className="font-extrabold text-base">统一批量面试邀约发起 ({selectedCandidateIds.length} 人)</h3>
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
                    <div className="text-[10px] text-gray-500 font-normal mt-0.5">自动下发多维评估链接，随到随考</div>
                  </button>

                  <button
                    type="button"
                    onClick={() => setBatchInterviewType('business')}
                    className={`p-3 rounded-2xl border text-left transition-all cursor-pointer ${
                      batchInterviewType === 'business' ? 'bg-blue-50 border-blue-500 text-blue-950 font-black shadow-xs ring-2 ring-blue-400/30' : 'bg-gray-50 border-gray-200 text-gray-700 hover:bg-gray-100'
                    }`}
                  >
                    <div className="font-bold">💼 业务部门主管复试</div>
                    <div className="text-[10px] text-gray-500 font-normal mt-0.5">联动用人主管进行深度技术/业务考核</div>
                  </button>

                  <button
                    type="button"
                    onClick={() => setBatchInterviewType('hr')}
                    className={`p-3 rounded-2xl border text-left transition-all cursor-pointer ${
                      batchInterviewType === 'hr' ? 'bg-blue-50 border-blue-500 text-blue-950 font-black shadow-xs ring-2 ring-blue-400/30' : 'bg-gray-50 border-gray-200 text-gray-700 hover:bg-gray-100'
                    }`}
                  >
                    <div className="font-bold">👥 HR 综合素质面试</div>
                    <div className="text-[10px] text-gray-500 font-normal mt-0.5">沟通薪酬意向、文化契合度与入职时间</div>
                  </button>


                </div>
              </div>

              {/* Selected Candidates Preview */}
              <div>
                <label className="text-xs font-bold text-gray-700 block mb-1.5">2. 待发送邀约候选人名单：</label>
                <div className="max-h-36 overflow-y-auto space-y-1.5 border border-gray-200 rounded-xl p-2.5 bg-gray-50/60 text-xs">
                  {selectedCandidateIds.map(id => {
                    const cand = candidates.find(c => c.id === id);
                    if (!cand) return null;
                    return (
                      <div key={id} className="bg-white p-2 rounded-lg border border-gray-200 flex items-center justify-between">
                        <div>
                          <span className="font-bold text-gray-900 mr-2">{cand.name}</span>
                          <span className="text-gray-500">{cand.position || '候选人'}</span>
                        </div>
                        <span className="font-mono text-gray-500 text-[11px]">{cand.email || `${cand.name}@example.invalid`}</span>
                      </div>
                    );
                  })}
                </div>
              </div>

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

                    selectedCandidateIds.forEach(id => {
                      const target = candidates.find(c => c.id === id);
                      if (target) {
                        onUpdateCandidate({ ...target, status: 'interview', updateTime: new Date().toLocaleDateString() });
                      }
                    });

                    alert(`已成功一键为 ${selectedCandidateIds.length} 位候选人统一下发【${modeMap[batchInterviewType]}】邀约！\n通知渠道：${channelText || '招聘平台'}${batchInterviewType === 'business' && batchNotifyBusiness ? '\n业务部门提醒：已同步发送用人主管提醒邮件' : ''}`);
                    setShowBatchInterviewModal(false);
                    setSelectedCandidateIds([]);
                  }}
                  className="px-5 py-2 bg-blue-600 hover:bg-blue-700 text-white font-black text-xs rounded-xl shadow-md cursor-pointer flex items-center gap-1.5"
                >
                  <Check className="h-4 w-4" />
                  <span>一键发送统一批量面试邀约</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

    </div>
  );
}
