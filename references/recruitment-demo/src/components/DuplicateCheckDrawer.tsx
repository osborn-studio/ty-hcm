/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';
import {
  X,
  Layers,
  Check,
  AlertTriangle,
  Layers2,
  RefreshCw,
  ChevronRight,
  ShieldCheck,
  UserCheck,
  UserX,
  PlusCircle,
  Clock
} from 'lucide-react';
import { Candidate, DuplicateCheckResult } from '../types';

interface DuplicateCheckDrawerProps {
  candidate: Candidate;
  isOpen: boolean;
  onClose: () => void;
  onUpdateCandidate: (candidate: Candidate) => void;
  allCandidates?: Candidate[];
}

export default function DuplicateCheckDrawer({
  candidate,
  isOpen,
  onClose,
  onUpdateCandidate,
  allCandidates = []
}: DuplicateCheckDrawerProps) {

  // Calculate dynamic candidate-specific duplicate check results
  const defaultDupResult: DuplicateCheckResult = {
    duplicateRate: candidate.name === '样例03' ? 92 : (candidate.dedupStatus === 'suspected' ? 78 : (candidate.dedupStatus === 'merged' ? 100 : 12)),
    status: candidate.name === '样例03' ? '疑似重复' : (candidate.dedupStatus === 'suspected' ? '疑似重复' : (candidate.dedupStatus === 'merged' ? '已合并' : '低重复')),
    possibleDuplicateCandidateIds: ['cand_sample01'],
    sources: candidate.channel === '世纪云猎' ? ['Boss直聘', '猎聘'] : ['世纪云猎'],
    reasons: candidate.name === '样例03' || candidate.dedupStatus === 'suspected'
      ? ['联系电话完全一致 (100****0000)', '主要工作经历相似度高达 92%', '最高学位与毕业院校一致']
      : ['全网独立档案，暂未触发任何高危字段碰撞红线'],
    phoneMatched: candidate.name === '样例03' || candidate.dedupStatus === 'suspected',
    emailMatched: candidate.name === '样例03' || candidate.dedupStatus === 'suspected',
    nameCompanyMatched: candidate.name === '样例03' || candidate.dedupStatus === 'suspected',
    nameSchoolMajorMatched: candidate.name === '样例03' || candidate.dedupStatus === 'suspected',
    workExperienceSimilarity: candidate.name === '样例03' ? 92 : 15,
    profileLinkMatched: false,
    mergeRecommendation: candidate.name === '样例03' ? '建议合并' : (candidate.dedupStatus === 'suspected' ? '建议人工确认' : '无需合并'),
    currentResumeVersion: 'V2 (2026-06-25 世纪云猎同步版)',
    historicalResumeVersions: ['V1 (2024-05-21 Boss直聘存量版)']
  };

  const dupData: DuplicateCheckResult = candidate.duplicateCheckResult || defaultDupResult;

  const [selectedVersion, setSelectedVersion] = useState<string>('v2');
  const [feedbackMessage, setFeedbackMessage] = useState<string>('');
  const [showFeedback, setShowFeedback] = useState<boolean>(false);

  if (!isOpen) return null;

  const handleAction = (actionName: string) => {
    let updatedDedupStatus: 'no_repeat' | 'suspected' | 'confirmed' | 'merged' = candidate.dedupStatus || 'no_repeat';
    let newRate = dupData.duplicateRate;
    let newStatus = dupData.status;
    let newRecommendation = dupData.mergeRecommendation;

    if (actionName === '合并档案') {
      updatedDedupStatus = 'merged';
      newRate = 100;
      newStatus = '已合并';
      newRecommendation = '建议合并';
      setFeedbackMessage('一键合并档案成功！历史渠道沟通日志与多版本已无缝融合。');
    } else if (actionName === '保留新版本') {
      updatedDedupStatus = 'confirmed';
      newRate = 12;
      newStatus = '低重复';
      newRecommendation = '无需合并';
      setFeedbackMessage('操作成功：保留最新世纪云猎版本，历史旧版本自动置为过期状态。');
    } else if (actionName === '标记为非重复') {
      updatedDedupStatus = 'no_repeat';
      newRate = 12;
      newStatus = '人工确认非重复';
      newRecommendation = '无需合并';
      setFeedbackMessage('HR人工复核：确认两个候选人确属不同个体，已排除并取消重复标记！');
    } else if (actionName === '转人工确认') {
      updatedDedupStatus = 'suspected';
      newRate = 78;
      newStatus = '疑似重复';
      newRecommendation = '建议人工确认';
      setFeedbackMessage('已提交至人工核对队列，等待下一步招聘主管确认。');
    }

    const updatedResult: DuplicateCheckResult = {
      ...dupData,
      duplicateRate: newRate,
      status: newStatus,
      mergeRecommendation: newRecommendation
    };

    onUpdateCandidate({
      ...candidate,
      dedupStatus: updatedDedupStatus,
      duplicateRate: newRate,
      duplicateCheckResult: updatedResult
    });

    setShowFeedback(true);
    setTimeout(() => {
      setShowFeedback(false);
    }, 3500);
  };

  const isSuspected = dupData.duplicateRate > 30;

  // Find other potential duplicate candidates for dynamic display
  const matchedCandidate: any = allCandidates.find(c => c.id !== candidate.id && c.name === candidate.name) || {
    id: 'cand_sample01',
    name: candidate.name,
    lastCompany: '示例企业01',
    position: candidate.position || '核心开发工程师',
    phone: candidate.phone ? candidate.phone.replace(/(\d{3})\d{4}(\d{4})/, '$1****$2') : '100****0000',
    email: candidate.email ? candidate.email.replace(/(.{3}).*(@.*)/, '$1***$2') : 'profile***@example.invalid',
    school: '示例院校05',
    major: '计算机科学与技术',
    channel: 'Boss直聘',
    syncTime: '2024-05-21'
  };

  return (
    <div className="fixed inset-y-0 right-0 w-full max-w-xl bg-white border-l border-gray-200 shadow-2xl z-50 flex flex-col animate-slide-in select-none">

      {/* HEADER */}
      <div className="px-5 py-4 border-b border-gray-100 flex justify-between items-center bg-gray-50/60 shrink-0">
        <div className="flex items-center space-x-2">
          <Layers className="h-5 w-5 text-rose-500 animate-pulse" />
          <div>
            <h3 className="font-black text-sm text-gray-900 tracking-tight">查重与候选人合并建议</h3>
            <p className="text-[10px] text-gray-400 mt-0.5">智能识重引擎实时匹配高危信息点，并提供多轨道流转路径</p>
          </div>
        </div>
        <button
          onClick={onClose}
          className="p-1.5 hover:bg-gray-100 rounded-lg text-gray-400 hover:text-black transition-colors cursor-pointer"
        >
          <X className="h-5 w-5" />
        </button>
      </div>

      {/* FEEDBACK BANNER (TOAST REPLACEMENT) */}
      {showFeedback && (
        <div className="bg-emerald-50 border-b border-emerald-150 text-emerald-800 px-5 py-3 text-xs font-bold flex items-center space-x-2 animate-fade-in shrink-0">
          <Check className="h-4 w-4 shrink-0 bg-emerald-500 text-white rounded-full p-0.5" />
          <span className="leading-relaxed">{feedbackMessage}</span>
        </div>
      )}

      {/* CONTENT */}
      <div className="flex-1 overflow-y-auto p-5 space-y-5">

        {/* STATUS CARD */}
        <div className={`p-4 rounded-2xl border ${
          isSuspected
            ? 'bg-rose-50/30 border-rose-100 text-rose-950'
            : 'bg-emerald-50/30 border-emerald-100 text-emerald-950'
        } space-y-2.5 shadow-3xs`}>
          <div className="flex items-center justify-between">
            <span className="text-[10px] uppercase font-black tracking-wider text-gray-400">当前识重状态</span>
            <span className={`text-[10px] font-black px-2.5 py-0.5 rounded-lg ${
              isSuspected ? 'bg-rose-100 text-rose-800' : 'bg-emerald-100 text-emerald-800'
            }`}>
              {dupData.status}
            </span>
          </div>
          <div className="flex items-baseline space-x-1">
            <span className="text-2xl font-black">{dupData.duplicateRate}%</span>
            <span className="text-xs font-bold text-gray-500">加权字段同源相似度</span>
          </div>
          <p className="text-[11px] leading-relaxed text-gray-600 font-semibold">
            {isSuspected
              ? `系统检测到候选人「${candidate.name}」与本地简历库已有候选人高度碰撞！加权比对逻辑已触发（手机号及教育背景极度相似）。合并建议：【${dupData.mergeRecommendation}】。`
              : `候选人「${candidate.name}」在全局档案库中属于安全范畴。当前匹配度较低（${dupData.duplicateRate}%），已通过智能防重墙。`
            }
          </p>
        </div>

        {/* REASONS LIST */}
        <div className="space-y-2.5">
          <h4 className="font-bold text-xs text-gray-900 flex items-center gap-1">
            <Clock className="h-3.5 w-3.5 text-blue-500" />
            <span>查重命中判定依据</span>
          </h4>
          <div className="space-y-1.5">
            {dupData.reasons.map((reason, idx) => (
              <div key={idx} className="bg-gray-50 border border-gray-150 p-2.5 rounded-xl text-[10.5px] font-semibold text-gray-700 flex items-center space-x-2">
                <span className={`h-1.5 w-1.5 rounded-full ${isSuspected ? 'bg-rose-500' : 'bg-emerald-500'}`} />
                <span>{reason}</span>
              </div>
            ))}
          </div>
        </div>

        {isSuspected && (
          <>
            {/* COMPARISON TABLE */}
            <div className="space-y-2.5">
              <h4 className="font-bold text-xs text-gray-900">命中撞车字段明细对比 (一览表)</h4>
              <div className="bg-white border border-gray-150 rounded-2xl overflow-hidden shadow-3xs text-[10.5px] font-bold">
                <div className="p-3 flex justify-between items-center bg-gray-50 border-b border-gray-100 text-gray-400">
                  <span>匹配核心属性</span>
                  <div className="flex space-x-12 pr-4">
                    <span>当前新简历</span>
                    <span>库中已有简历</span>
                  </div>
                </div>
                <div className="divide-y divide-gray-100 font-semibold text-gray-700">
                  <div className="p-3 flex justify-between items-center">
                    <span className="text-gray-900 font-black">候选姓名</span>
                    <div className="flex space-x-12 pr-4 text-right">
                      <span className="w-20 truncate">{candidate.name}</span>
                      <span className="w-20 truncate">{matchedCandidate.name}</span>
                    </div>
                  </div>
                  <div className="p-3 flex justify-between items-center">
                    <span className="text-gray-900 font-black">手机号码</span>
                    <div className="flex space-x-12 pr-4 text-right">
                      <span className={dupData.phoneMatched ? "text-rose-600 font-bold w-20" : "text-gray-600 w-20"}>
                        {candidate.phone ? candidate.phone.replace(/(\d{3})\d{4}(\d{4})/, '$1****$2') : '100****0000'}
                      </span>
                      <span className={dupData.phoneMatched ? "text-rose-600 font-bold w-20" : "text-gray-600 w-20"}>
                        {matchedCandidate.phone}
                      </span>
                    </div>
                  </div>
                  <div className="p-3 flex justify-between items-center">
                    <span className="text-gray-900 font-black">电子邮箱</span>
                    <div className="flex space-x-12 pr-4 text-right">
                      <span className="w-20 truncate">{candidate.email ? candidate.email.replace(/(.{3}).*(@.*)/, '$1***$2') : 'profile***@example.invalid'}</span>
                      <span className="w-20 truncate">{matchedCandidate.email}</span>
                    </div>
                  </div>
                  <div className="p-3 flex justify-between items-center">
                    <span className="text-gray-900 font-black">毕业学校</span>
                    <div className="flex space-x-12 pr-4 text-right">
                      <span className="w-20 truncate">{candidate.education ? candidate.education.split(' • ')[0] : '示例院校01'}</span>
                      <span className="w-20 truncate">{matchedCandidate.school}</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>

            {/* DUPLICATE DETAILS CARD */}
            <div className="space-y-2.5">
              <h4 className="font-bold text-xs text-gray-900">疑似同源存量候选人档案</h4>
              <div className="bg-gray-50 border border-gray-150 rounded-2xl p-4 space-y-3 shadow-3xs">
                <div className="flex justify-between items-start">
                  <div>
                    <p className="font-black text-xs text-gray-900">{matchedCandidate.name}</p>
                    <p className="text-[10px] text-gray-400 mt-0.5 font-semibold">{matchedCandidate.school} · {matchedCandidate.major}</p>
                  </div>
                  <span className="bg-blue-50 border border-blue-100 text-blue-700 font-black text-[9px] px-2.5 py-0.5 rounded-lg">
                    已有档案来源: {matchedCandidate.channel} ({matchedCandidate.syncTime})
                  </span>
                </div>
                <div className="pt-2 border-t border-gray-100 flex items-center justify-between text-[10px] text-gray-500 font-semibold">
                  <span>期望求职岗位: {matchedCandidate.position}</span>
                  <span className="flex items-center text-blue-600 hover:underline cursor-pointer">
                    <span>查看完整历史档案</span>
                    <ChevronRight className="h-3 w-3" />
                  </span>
                </div>
              </div>
            </div>

            {/* VERSION SWITCHER */}
            <div className="space-y-2.5">
              <div className="flex justify-between items-center">
                <h4 className="font-bold text-xs text-gray-900">跨渠道多版本简历轨迹轨迹</h4>
                <span className="text-[10px] text-gray-400 font-bold">两份简历版本对齐</span>
              </div>
              <div className="grid grid-cols-2 gap-2.5">
                <button
                  onClick={() => setSelectedVersion('v2')}
                  className={`p-3 rounded-2xl border text-left cursor-pointer transition-all ${
                    selectedVersion === 'v2'
                      ? 'border-blue-600 bg-slate-900 text-white shadow-sm'
                      : 'border-gray-200 bg-white hover:bg-gray-50'
                  }`}
                >
                  <p className="text-[10.5px] font-black">当前全新版本 (V2)</p>
                  <p className="text-[9px] opacity-75 mt-1 font-medium">同步自 世纪云猎 ({candidate.syncTime || '2026-06-25'})</p>
                </button>
                <button
                  onClick={() => setSelectedVersion('v1')}
                  className={`p-3 rounded-2xl border text-left cursor-pointer transition-all ${
                    selectedVersion === 'v1'
                      ? 'border-blue-600 bg-slate-900 text-white shadow-sm'
                      : 'border-gray-200 bg-white hover:bg-gray-50'
                  }`}
                >
                  <p className="text-[10.5px] font-black">历史存量版本 (V1)</p>
                  <p className="text-[9px] opacity-75 mt-1 font-medium">录入自 {matchedCandidate.channel} ({matchedCandidate.syncTime})</p>
                </button>
              </div>
            </div>
          </>
        )}

        {/* PRESET DE-DEPLICATION RULES */}
        <div className="space-y-2.5">
          <h4 className="font-bold text-xs text-gray-900">防重叠排重系统预设规则</h4>
          <div className="grid grid-cols-2 gap-2 text-[10px] text-gray-600 font-bold">
            {[
              { label: '电话唯一性强校对', active: true },
              { label: '注册邮箱一致性判定', active: true },
              { label: '同名 + 最新任职公司对齐', active: true },
              { label: '同名 + 毕业院校 + 专业比对', active: true },
              { label: '工作经历详情哈希排重相似度 > 85%', active: true },
              { label: '第三方投递链接完全重复', active: true }
            ].map((rule, idx) => (
              <div key={idx} className="bg-gray-50 border border-gray-150 px-3 py-2 rounded-xl flex items-center justify-between">
                <span>{rule.label}</span>
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
              </div>
            ))}
          </div>
        </div>

      </div>

      {/* FOOTER ACTION BUTTONS */}
      <div className="px-5 py-4 border-t border-gray-100 flex flex-wrap gap-2 justify-end bg-gray-50/60 shrink-0">
        {isSuspected ? (
          <>
            <button
              onClick={() => handleAction('合并档案')}
              className="bg-neutral-900 hover:bg-black text-white font-bold text-xs px-4 py-2.5 rounded-xl cursor-pointer shadow-xs transition-all flex items-center space-x-1 hover:scale-101 active:scale-97"
            >
              <Layers2 className="h-4 w-4 shrink-0" />
              <span>合并档案</span>
            </button>
            <button
              onClick={() => handleAction('保留新版本')}
              className="bg-white border border-gray-250 hover:border-black text-gray-700 font-bold text-xs px-4 py-2.5 rounded-xl cursor-pointer transition-all hover:bg-gray-50 active:scale-97"
            >
              保留新版本
            </button>
            <button
              onClick={() => handleAction('标记为非重复')}
              className="bg-white border border-gray-250 hover:border-rose-500 hover:text-rose-600 text-gray-700 font-bold text-xs px-4 py-2.5 rounded-xl cursor-pointer transition-all hover:bg-rose-50/50 active:scale-97"
            >
              标记为非重复
            </button>
            <button
              onClick={() => handleAction('转人工确认')}
              className="bg-blue-50 hover:bg-blue-100 text-blue-700 font-bold text-xs px-4 py-2.5 rounded-xl cursor-pointer transition-all active:scale-97"
            >
              转人工确认
            </button>
          </>
        ) : (
          <button
            onClick={onClose}
            className="bg-neutral-900 hover:bg-black text-white font-bold text-xs px-5 py-2.5 rounded-xl cursor-pointer shadow-xs active:scale-98"
          >
            我已核对
          </button>
        )}
      </div>
    </div>
  );
}
