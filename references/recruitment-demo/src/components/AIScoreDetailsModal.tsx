/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';
import {
  X,
  Sparkles,
  CheckCircle2,
  AlertTriangle,
  HelpCircle,
  ShieldAlert,
  Layers,
  Check,
  Save,
  MessageSquare,
  Bookmark
} from 'lucide-react';
import { Candidate, AiEvaluation } from '../types';

interface AIScoreDetailsModalProps {
  candidate: Candidate;
  isOpen: boolean;
  onClose: () => void;
  onUpdateCandidate?: (candidate: Candidate) => void;
  customEvaluation?: any; // To support TalentPoolAiEvaluation mapping
}

export default function AIScoreDetailsModal({
  candidate,
  isOpen,
  onClose,
  onUpdateCandidate,
  customEvaluation
}: AIScoreDetailsModalProps) {

  // Calculate dynamic candidate-specific AI evaluation
  const defaultEval: AiEvaluation = {
    totalScore: candidate.matchScore || 80,
    jobMatchScore: Math.min(100, Math.max(40, (candidate.matchScore || 80) + 4)),
    skillScore: Math.min(100, Math.max(40, (candidate.matchScore || 80) + (candidate.skills?.length > 8 ? 8 : 2))),
    experienceScore: Math.min(100, Math.max(40, (candidate.workYears || 4) * 6 + 55)),
    industryScore: Math.min(100, Math.max(40, (candidate.matchScore || 80) - 3)),
    stabilityScore: Math.min(100, Math.max(30, 95 - (candidate.workYears || 4) * 3 - (candidate.aiRisks?.length || 0) * 5)),
    potentialScore: Math.min(100, Math.max(40, (candidate.matchScore || 80) + 6)),
    riskDeduction: (candidate.aiRisks?.length || 0) * 4 || 8,
    conclusion: (candidate.matchScore || 80) >= 85 ? '强烈推荐' : (candidate.matchScore || 80) >= 75 ? '推荐面试' : (candidate.matchScore || 80) >= 60 ? '待人工确认' : '不推荐',
    recommendationReasons: candidate.aiHighlights && candidate.aiHighlights.length > 0
      ? candidate.aiHighlights
      : [
          `候选人拥有丰富的 ${candidate.skills?.slice(0, 3).join('/') || '开发'} 技术实战经验与岗位高契合度。`,
          `学历资质良好，毕业于 ${candidate.education || '优质大学'}，知识底座扎实。`,
          `在 ${candidate.lastCompany || '前任雇主'} 的工作年限与核心项目经历能够完美覆盖此岗位的日常研发挑战。`
        ],
    riskWarnings: candidate.aiRisks && candidate.aiRisks.length > 0
      ? candidate.aiRisks
      : [
          '最近工作任职周期偏短，面试阶段需确认离职动机是否平稳。',
          '部分大并发实战指标（如TPS/QPS提升）在简历中缺乏硬性量化说明。'
        ],
    suggestedQuestions: candidate.suggestedQuestions && candidate.suggestedQuestions.length > 0
      ? candidate.suggestedQuestions
      : [
          `请描述您在 ${candidate.lastCompany || '前任公司'} 期间主导的最有挑战性的技术重构或业务突破？`,
          `您在 ${candidate.skills?.[0] || '核心技术栈'} 领域有长达数年的积累，能否详细谈谈该技术栈的底层高可用演进过程？`,
          `期望薪酬与到岗周期是否在可沟通谈判的合理弹性区间内？`
        ],
    evidenceSources: ['原始简历文本解析', '结构化简历字段映射', '职位JD硬性条件对齐', '企业历史人才画像关联比对'],
    generatedAt: candidate.syncTime || '2026-06-25 10:30:00',
    modelVersion: '本地模拟评分',
    hrAdopted: false,
    hrAdjustmentNote: ''
  };

  const evalData: AiEvaluation = customEvaluation
    ? {
        totalScore: customEvaluation.aiScore ?? customEvaluation.totalScore,
        jobMatchScore: customEvaluation.matchScore ?? customEvaluation.jobMatchScore,
        skillScore: customEvaluation.skillScore ?? 85,
        experienceScore: customEvaluation.experienceScore ?? 80,
        industryScore: customEvaluation.industryScore ?? 82,
        stabilityScore: customEvaluation.stabilityScore ?? 88,
        potentialScore: customEvaluation.potentialScore ?? 85,
        riskDeduction: customEvaluation.riskDeduction ?? 5,
        conclusion: customEvaluation.conclusion,
        recommendationReasons: customEvaluation.recommendationReasons ?? [customEvaluation.conclusion],
        riskWarnings: customEvaluation.riskWarnings ?? customEvaluation.riskTags ?? [],
        suggestedQuestions: customEvaluation.suggestedQuestions ?? [],
        evidenceSources: customEvaluation.evidenceSources ?? ['AI智能评估匹配', '岗位画像比对', '提示词指令流'],
        generatedAt: customEvaluation.generatedAt ?? new Date().toLocaleDateString(),
        modelVersion: customEvaluation.modelVersion ?? '本地模拟评分',
        hrAdopted: customEvaluation.hrAdopted ?? false,
        hrAdjustmentNote: customEvaluation.hrAdjustmentNote ?? ''
      }
    : (candidate.aiEvaluation || defaultEval);

  // Local state for interactive HR feedback
  const [adopted, setAdopted] = useState<boolean>(evalData.hrAdopted ?? false);
  const [note, setNote] = useState<string>(evalData.hrAdjustmentNote ?? '');
  const [saveSuccess, setSaveSuccess] = useState<boolean>(false);

  if (!isOpen) return null;

  const handleSave = () => {
    const updatedEval: AiEvaluation = {
      ...evalData,
      hrAdopted: adopted,
      hrAdjustmentNote: note
    };

    if (onUpdateCandidate) {
      onUpdateCandidate({
        ...candidate,
        aiEvaluation: updatedEval
      });
    }

    setSaveSuccess(true);
    setTimeout(() => {
      setSaveSuccess(false);
    }, 2000);
  };

  const getConclusionBadgeClass = (conclusion: string) => {
    switch (conclusion) {
      case '强烈推荐':
        return 'bg-emerald-100 text-emerald-800 border border-emerald-200';
      case '推荐面试':
        return 'bg-blue-100 text-blue-800 border border-blue-200';
      case '待人工确认':
        return 'bg-amber-100 text-amber-800 border border-amber-200';
      default:
        return 'bg-rose-100 text-rose-800 border border-rose-200';
    }
  };

  return (
    <div className="fixed inset-0 bg-black/50 backdrop-blur-sm flex items-center justify-center z-50 p-4 animate-fade-in select-none">
      <div className="bg-white rounded-3xl border border-gray-200 max-w-4xl w-full max-h-[92vh] overflow-hidden shadow-2xl flex flex-col animate-scale-up">

        {/* HEADER */}
        <div className="px-6 py-4 border-b border-gray-100 flex justify-between items-center bg-gray-50/70 shrink-0">
          <div className="flex items-center space-x-2">
            <Sparkles className="h-5 w-5 text-blue-500 animate-pulse" />
            <div>
              <h3 className="font-black text-sm text-gray-900 tracking-tight">AI评分依据与岗位匹配分析</h3>
              <p className="text-[10px] text-gray-400 mt-0.5">多源异构特征对齐、岗位匹配度及人才画像深度智能评估链路</p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 hover:bg-gray-100 rounded-lg transition-colors cursor-pointer text-gray-400 hover:text-black"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* DISCLAIMER (MANDATORY) */}
        <div className="bg-amber-50 border-b border-amber-100 px-6 py-2.5 flex items-center gap-2 text-[10px] text-amber-800 shrink-0">
          <AlertTriangle className="h-4 w-4 text-amber-600 shrink-0" />
          <span className="font-bold">合规安全声明：</span>
          <span>AI评分仅用于辅助判断，不作为自动录用或自动淘汰的唯一依据。评估模型不采用性别、年龄、婚育情况、地域等敏感隐私属性。</span>
        </div>

        {/* CONTENT */}
        <div className="p-6 space-y-5 overflow-y-auto flex-1">

          {/* 1. TOP OVERVIEW */}
          <div className="bg-blue-600 text-white rounded-2xl p-5 flex flex-col md:flex-row justify-between items-start md:items-center gap-4 relative overflow-hidden shadow-sm">
            <div className="absolute right-0 bottom-0 translate-y-6 translate-x-6 text-white/5 font-black text-8xl pointer-events-none font-mono">
              AI
            </div>

            <div className="space-y-2">
              <div className="flex items-center space-x-2.5">
                <span className="font-black text-base">{candidate.name}</span>
                <span className="text-[10px] bg-white/20 text-white px-2 py-0.5 rounded-lg border border-white/20 font-bold">
                  意向岗位：{customEvaluation ? (customEvaluation.targetJobTitle || candidate.position) : candidate.position}
                </span>
                <span className={`text-[10px] px-2 py-0.5 rounded-lg font-bold ${getConclusionBadgeClass(evalData.conclusion)}`}>
                  {evalData.conclusion}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[10px] text-blue-100 font-bold">
                <span>智能决策版本：{evalData.modelVersion}</span>
                <span>•</span>
                <span>评定时间：{evalData.generatedAt}</span>
              </div>
            </div>

            <div className="flex items-center space-x-4 shrink-0 bg-white/15 px-4.5 py-3 rounded-xl border border-white/10">
              <div className="text-center">
                <span className="text-[9px] text-blue-100 font-bold block uppercase tracking-wider">AI 智筛得分</span>
                <span className="text-2xl font-black text-white block mt-0.5">
                  {evalData.totalScore}
                  <span className="text-[11px] font-bold text-blue-100 ml-0.5">分</span>
                </span>
              </div>
              <div className="h-8 w-px bg-white/10" />
              <div className="text-center">
                <span className="text-[9px] text-blue-100 font-bold block uppercase tracking-wider">岗位匹配度</span>
                <span className="text-2xl font-black text-white block mt-0.5">
                  {evalData.jobMatchScore}
                  <span className="text-[11px] font-bold text-blue-100 ml-0.5">%</span>
                </span>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-5">

            {/* 2. CORE BREAKDOWN */}
            <div className="bg-white border border-gray-200 p-4.5 rounded-2xl space-y-4">
              <h4 className="font-black text-xs text-gray-900 flex items-center gap-1.5">
                <Layers className="h-4 w-4 text-blue-500" />
                <span>精准维度评分拆解 (100分制)</span>
              </h4>

              <div className="space-y-3">
                {/* Skill Score */}
                <div className="space-y-1">
                  <div className="flex justify-between text-[11px] font-bold text-gray-700">
                    <span>核心专业技能匹配</span>
                    <span className="text-gray-950 font-black">{evalData.skillScore} 分</span>
                  </div>
                  <div className="h-2 bg-gray-100 rounded-full overflow-hidden">
                    <div className="bg-blue-500 h-full rounded-full transition-all duration-500" style={{ width: `${evalData.skillScore}%` }} />
                  </div>
                </div>

                {/* Experience Score */}
                <div className="space-y-1">
                  <div className="flex justify-between text-[11px] font-bold text-gray-700">
                    <span>相关工作经验契合度</span>
                    <span className="text-gray-950 font-black">{evalData.experienceScore} 分</span>
                  </div>
                  <div className="h-2 bg-gray-100 rounded-full overflow-hidden">
                    <div className="bg-blue-500 h-full rounded-full transition-all duration-500" style={{ width: `${evalData.experienceScore}%` }} />
                  </div>
                </div>

                {/* Industry Score */}
                <div className="space-y-1">
                  <div className="flex justify-between text-[11px] font-bold text-gray-700">
                    <span>行业背景经历重合率</span>
                    <span className="text-gray-950 font-black">{evalData.industryScore} 分</span>
                  </div>
                  <div className="h-2 bg-gray-100 rounded-full overflow-hidden">
                    <div className="bg-blue-500 h-full rounded-full transition-all duration-500" style={{ width: `${evalData.industryScore}%` }} />
                  </div>
                </div>

                {/* Stability Score */}
                <div className="space-y-1">
                  <div className="flex justify-between text-[11px] font-bold text-gray-700">
                    <span>职业稳定性与续存期预测</span>
                    <span className="text-gray-950 font-black">{evalData.stabilityScore} 分</span>
                  </div>
                  <div className="h-2 bg-gray-100 rounded-full overflow-hidden">
                    <div className="bg-amber-500 h-full rounded-full transition-all duration-500" style={{ width: `${evalData.stabilityScore}%` }} />
                  </div>
                </div>

                {/* Potential Score */}
                <div className="space-y-1">
                  <div className="flex justify-between text-[11px] font-bold text-gray-700">
                    <span>业务成长潜力与驱动爆发力</span>
                    <span className="text-gray-950 font-black">{evalData.potentialScore} 分</span>
                  </div>
                  <div className="h-2 bg-gray-100 rounded-full overflow-hidden">
                    <div className="bg-emerald-500 h-full rounded-full transition-all duration-500" style={{ width: `${evalData.potentialScore}%` }} />
                  </div>
                </div>

                {/* Interview Evaluation Score (面试评价分数) */}
                <div className="space-y-1 bg-purple-50/80 p-2 rounded-xl border border-purple-100">
                  <div className="flex justify-between text-[11px] font-bold text-purple-900">
                    <span className="flex items-center gap-1 font-extrabold">
                      <Sparkles className="h-3.5 w-3.5 text-purple-600" />
                      <span>面试评价综合得分</span>
                    </span>
                    <span className="text-purple-950 font-black">{candidate.matchScore ? Math.min(100, Math.max(60, candidate.matchScore + 2)) : 88} 分</span>
                  </div>
                  <div className="h-2 bg-purple-100 rounded-full overflow-hidden">
                    <div className="bg-purple-600 h-full rounded-full transition-all duration-500" style={{ width: `${candidate.matchScore ? Math.min(100, Math.max(60, candidate.matchScore + 2)) : 88}%` }} />
                  </div>
                </div>

                {/* Risk Deduction */}
                <div className="bg-rose-50 border border-rose-100 p-2.5 rounded-xl flex justify-between items-center text-[10.5px]">
                  <span className="font-bold text-rose-900">AI 负向风险隐患扣分项</span>
                  <span className="font-black text-rose-700">- {evalData.riskDeduction} 分</span>
                </div>
              </div>
            </div>

            {/* 3. REASONS / HIGHLIGHTS */}
            <div className="bg-white border border-gray-200 p-4.5 rounded-2xl space-y-3.5">
              <h4 className="font-black text-xs text-gray-900 flex items-center gap-1.5">
                <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                <span>AI 智能推荐理由说明</span>
              </h4>

              <div className="space-y-2 text-[11px] font-semibold text-gray-600 leading-relaxed">
                {evalData.recommendationReasons.map((reason, idx) => (
                  <div key={idx} className="flex items-start space-x-2 bg-gray-50/50 p-2.5 rounded-xl border border-gray-100">
                    <span className="text-emerald-500 mt-0.5 shrink-0 font-bold">✔</span>
                    <span>{reason}</span>
                  </div>
                ))}
              </div>
            </div>

          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-5">

            {/* 4. RISK NOTICES */}
            <div className="bg-rose-50/30 border border-rose-100 p-4.5 rounded-2xl space-y-3">
              <h4 className="font-black text-xs text-rose-900 flex items-center gap-1.5">
                <ShieldAlert className="h-4 w-4 text-rose-600 animate-pulse" />
                <span>AI 智能识别风险隐患提示</span>
              </h4>
              <ul className="space-y-2 text-[11px] font-bold text-gray-600 list-disc pl-4.5">
                {evalData.riskWarnings.map((warning, idx) => (
                  <li key={idx} className="leading-relaxed">
                    <span className="text-gray-900 font-extrabold">{warning}</span>
                  </li>
                ))}
              </ul>
            </div>

            {/* 5. SUGGESTED QUESTIONS */}
            <div className="bg-blue-50/30 border border-blue-100 p-4.5 rounded-2xl space-y-3">
              <h4 className="font-black text-xs text-blue-900 flex items-center gap-1.5">
                <HelpCircle className="h-4 w-4 text-blue-600" />
                <span>面试/电访智能建议追问点</span>
              </h4>
              <div className="space-y-2.5 text-[11px] font-bold text-gray-600">
                {evalData.suggestedQuestions.map((q, idx) => (
                  <div key={idx} className="flex space-x-2 bg-white/80 p-2 rounded-lg border border-blue-50">
                    <span className="text-blue-600 font-black">Q{idx + 1}.</span>
                    <p className="text-gray-800 leading-relaxed font-semibold">“{q}”</p>
                  </div>
                ))}
              </div>
            </div>
          </div>

          {/* 6. HR INTERACTIVE DECISION & NOTE (MANDATORY UPDATE IN PARENT STATE) */}
          <div className="bg-blue-50/40 border border-blue-150 rounded-2xl p-4.5 space-y-4 shadow-3xs">
            <div className="flex items-center space-x-2">
              <Bookmark className="h-4 w-4 text-blue-600" />
              <h4 className="font-black text-xs text-gray-900">HR 人工复核建议与采纳标记</h4>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-12 gap-4 items-center">

              <div className="md:col-span-4">
                <label className="flex items-center space-x-2.5 p-3 bg-white border border-gray-200 rounded-xl cursor-pointer hover:border-blue-500 transition-colors">
                  <input
                    type="checkbox"
                    checked={adopted}
                    onChange={(e) => setAdopted(e.target.checked)}
                    className="h-4 w-4 rounded text-blue-600 focus:ring-blue-500 cursor-pointer"
                  />
                  <div className="text-[11px]">
                    <span className="font-black text-gray-900 block">采纳该 AI 评估建议</span>
                    <span className="text-[9px] text-gray-400 block mt-0.5">标记系统决策真实有效</span>
                  </div>
                </label>
              </div>

              <div className="md:col-span-8 flex gap-2">
                <div className="flex-1 relative">
                  <MessageSquare className="absolute left-3 top-3 h-4 w-4 text-gray-400" />
                  <input
                    type="text"
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                    placeholder="输入HR复核记录或批注 (例如: 已电访沟通，稳定性极好...)"
                    className="w-full bg-white border border-gray-200 rounded-xl py-2.5 pl-9 pr-3 text-xs font-semibold text-gray-800 placeholder-gray-400 outline-none transition focus:border-blue-500 focus:ring-1 focus:ring-blue-500"
                  />
                </div>
                <button
                  onClick={handleSave}
                  className="bg-blue-600 hover:bg-blue-700 text-white px-4 py-2.5 rounded-xl font-bold text-xs flex items-center space-x-1.5 transition-all cursor-pointer shadow-3xs active:scale-95"
                >
                  <Save className="h-4 w-4" />
                  <span>{evalData.hrAdopted !== adopted || evalData.hrAdjustmentNote !== note ? '保存修改' : '已保存'}</span>
                </button>
              </div>

            </div>

            {saveSuccess && (
              <div className="bg-emerald-50 border border-emerald-150 text-emerald-800 p-2 rounded-xl text-[10px] font-black flex items-center space-x-1 animate-fade-in justify-center">
                <Check className="h-3 w-3 shrink-0" />
                <span>HR 复核状态已实时同步更新，数据已持久化！</span>
              </div>
            )}
          </div>

          {/* 7. DATA SOURCES MAPPING */}
          <div className="bg-gray-50 border border-gray-150 p-3.5 rounded-xl flex flex-col md:flex-row justify-between items-start md:items-center gap-3 shrink-0">
            <div>
              <p className="font-black text-[10px] text-gray-900">智能评分多源数据溯源依据：</p>
              <p className="text-[9px] text-gray-400 mt-0.5">本指标由全域求职意向、历任服务周期、技能多阶碰撞得出，确保符合合规隐私安全标准。</p>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {evalData.evidenceSources.map((src, idx) => (
                <span key={idx} className="bg-white border border-gray-200 text-gray-600 font-bold text-[8.5px] px-2 py-0.5 rounded">
                  {src}
                </span>
              ))}
            </div>
          </div>

        </div>

        {/* FOOTER */}
        <div className="px-6 py-4 border-t border-gray-100 flex justify-end bg-gray-50/40 shrink-0">
          <button
            onClick={onClose}
            className="px-5 py-2 bg-neutral-900 hover:bg-black text-white font-bold text-xs rounded-xl cursor-pointer shadow-xs transition-all active:scale-98"
          >
            完成并关闭
          </button>
        </div>

      </div>
    </div>
  );
}
