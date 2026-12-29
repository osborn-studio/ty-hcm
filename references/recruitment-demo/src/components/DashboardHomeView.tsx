/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useState, useEffect } from 'react';
import {
  Sparkles,
  RefreshCw,
  Layers,
  Clock,
  ChevronRight,
  ChevronLeft,
  UserCheck,
  AlertCircle,
  FileText,
  CheckCircle2,
  AlertTriangle,
  FolderOpen,
  Eye,
  Activity,
  User,
  Plus,
  Trash2,
  CheckSquare,
  Square,
  Filter,
  ChevronDown,
  Search,
  X,
  Check,
  SlidersHorizontal
} from 'lucide-react';
import { Candidate, Enterprise, JobPosition, HomeResumeRecord } from '../types';

interface DashboardHomeViewProps {
  activeCompany: Enterprise;
  candidates: Candidate[];
  positions: JobPosition[];
  homeResumeRecords: HomeResumeRecord[];
  onSetHomeResumeRecords: React.Dispatch<React.SetStateAction<HomeResumeRecord[]>>;
  syncDoneTrigger: number;
  onSelectCandidateWithView: (cand: Candidate, view?: 'ai' | 'dup') => void;
  onSyncTrigger: () => void;
  onBulkTrigger: () => void;
  isSyncingLoader?: boolean;
}

export default function DashboardHomeView({
  activeCompany,
  candidates,
  positions,
  homeResumeRecords,
  onSetHomeResumeRecords,
  syncDoneTrigger,
  onSelectCandidateWithView,
  onSyncTrigger,
  onBulkTrigger,
  isSyncingLoader = false
}: DashboardHomeViewProps) {

  // Local active card state:
  // 'cloud_sync' | 'manual_bulk_import' | 'pending_parse' | 'suspected_duplicate' | 'high_match'
  const [activeHomeDataView, setActiveHomeDataView] = useState<'cloud_sync' | 'manual_bulk_import' | 'pending_parse' | 'suspected_duplicate' | 'high_match'>('cloud_sync');

  // Client-side pagination state
  const [currentPage, setCurrentPage] = useState(1);
  const itemsPerPage = 10;

  // Local feedback notification states
  const [actionSuccessMessage, setActionSuccessMessage] = useState<string | null>(null);
  const [reparsingId, setReparsingId] = useState<string | null>(null);

  // Multi-select position filter for 待解析简历
  const [selectedPositionsForPending, setSelectedPositionsForPending] = useState<string[]>([]);
  const [showPositionFilterDropdown, setShowPositionFilterDropdown] = useState(false);
  const [positionSearchKeyword, setPositionSearchKeyword] = useState('');

  // Multi-select resume IDs for 待解析简历 batch operations
  const [selectedPendingRecordIds, setSelectedPendingRecordIds] = useState<string[]>([]);
  const [isBatchParsing, setIsBatchParsing] = useState(false);

  // Extract all synced position titles from positions prop and homeResumeRecords
  const allSyncedPositionTitles = Array.from(
    new Set([
      ...positions.map(p => p.title),
      ...homeResumeRecords.map(r => r.jobTitle).filter(Boolean)
    ])
  );

  const filteredPositionTitles = allSyncedPositionTitles.filter(title =>
    title.toLowerCase().includes(positionSearchKeyword.toLowerCase())
  );

  // Trigger select active card and scroll on global sync complete
  useEffect(() => {
    if (syncDoneTrigger > 0) {
      setActiveHomeDataView('cloud_sync');
      setTimeout(() => {
        const element = document.getElementById('home-data-details-section');
        if (element) {
          element.scrollIntoView({ behavior: 'smooth', block: 'start' });
        }
      }, 100);
    }
  }, [syncDoneTrigger]);

  // Reset pagination and selection on tab/filter changes
  useEffect(() => {
    setCurrentPage(1);
    setSelectedPendingRecordIds([]);
  }, [activeHomeDataView, selectedPositionsForPending]);

  // Calculated stats based on unified state:
  const totalSyncToday = homeResumeRecords.filter(r => r.importMethod === '云猎同步').length;
  const totalUploadToday = homeResumeRecords.filter(r => r.importMethod === '手动录入' || r.importMethod === '批量导入').length;
  const pendingParseCount = homeResumeRecords.filter(r => r.parseStatus === '待解析' || r.parseStatus === '解析中' || r.parseStatus === '解析失败').length;
  const suspectedDuplicatesCount = homeResumeRecords.filter(r => r.duplicateStatus === '疑似重复' || r.duplicateStatus === '高重复' || r.duplicateStatus === '待人工确认').length;
  const highMatchCount = homeResumeRecords.filter(r => (r.aiScore ?? 0) >= 80 && (r.aiConclusion === '强烈推荐' || r.aiConclusion === '推荐面试')).length;

  // Filter records based on active home view:
  const filteredRecords = homeResumeRecords.filter(record => {
    switch (activeHomeDataView) {
      case 'cloud_sync':
        return record.importMethod === '云猎同步';
      case 'manual_bulk_import':
        return record.importMethod === '手动录入' || record.importMethod === '批量导入';
      case 'pending_parse': {
        const isPending = record.parseStatus === '待解析' || record.parseStatus === '解析中' || record.parseStatus === '解析失败';
        if (!isPending) return false;
        if (selectedPositionsForPending.length > 0) {
          return selectedPositionsForPending.includes(record.jobTitle);
        }
        return true;
      }
      case 'suspected_duplicate':
        return record.duplicateStatus === '疑似重复' || record.duplicateStatus === '高重复' || record.duplicateStatus === '待人工确认';
      case 'high_match':
        return (record.aiScore ?? 0) >= 80 && (record.aiConclusion === '强烈推荐' || record.aiConclusion === '推荐面试');
      default:
        return true;
    }
  });

  // Pagination calculation
  const totalItems = filteredRecords.length;
  const totalPages = Math.ceil(totalItems / itemsPerPage) || 1;
  const paginatedRecords = filteredRecords.slice((currentPage - 1) * itemsPerPage, currentPage * itemsPerPage);

  // Helper: Open Candidate from Home Record
  const handleOpenCandidate = (record: HomeResumeRecord, defaultView?: 'ai' | 'dup') => {
    let cand = candidates.find(c => c.id === record.candidateId);
    if (!cand) {
      // Create high-fidelity dynamic Candidate object for historic padded entries
      cand = {
        id: record.candidateId,
        name: record.candidateName,
        position: record.jobTitle,
        avatar: record.candidateName.charAt(0),
        channel: record.source as any,
        phone: '100' + String(Math.floor(10000000 + Math.random() * 90000000)),
        email: `${record.candidateId}@example.invalid`,
        status: 'resume_review',
        matchScore: record.aiScore || 75,
        updateTime: record.importTime,
        skills: ['React', 'TypeScript', 'Java', 'Spring Cloud', '数据分析', 'Axure', 'Go', 'Redis', 'Python'].slice(0, 4 + ((record.aiScore ?? 75) % 4)),
        education: '大厂大学 • 本科',
        experience: `具备长年相关领域产品研发积累，在 ${record.source} 渠道脱颖而出，契合度高。`,
        lastCompany: '互联网知名企业',
        currentPosition: record.jobTitle,
        gender: '男',
        age: 28,
        city: '北京',
        workYears: 4,
        degree: '本科',
        major: '软件工程',
        parseStatus: record.parseStatus === '解析成功' ? 'success' : (record.parseStatus === '待解析' ? 'pending' : (record.parseStatus === '解析中' ? 'parsing' : 'failed')),
        dedupStatus: record.duplicateStatus === '低重复' ? 'no_repeat' : 'suspected',
        aiSummary: `该简历来自首页数据看板。模型分析评分：${record.aiScore ?? 75}分，建议结论：${record.aiConclusion || '推荐面试'}。`,
        aiHighlights: ['核心技术栈覆盖面广', '项目流水分销链路设计经验完整'],
        aiRisks: ['离职空窗期约为1.5个月，需简单核实背景'],
        completeness: 88,
        syncTime: record.syncTime,
        aiEvaluation: {
          totalScore: record.aiScore ?? 75,
          jobMatchScore: record.matchScore ?? 78,
          skillScore: 82,
          experienceScore: 80,
          industryScore: 75,
          stabilityScore: 85,
          potentialScore: 88,
          riskDeduction: 5,
          conclusion: record.aiConclusion || '推荐面试',
          recommendationReasons: [
            '技术栈硬核，熟悉微服务分布式重构，能承担起技术研发。',
            '学历正规优秀，思维敏捷，逻辑归因严丝合缝。'
          ],
          riskWarnings: [
            '部分历史任职阶段稍短，电访需重点观察稳定性倾向。'
          ],
          suggestedQuestions: [
            '请结合简历描述一次您遭遇过最棘手的高吞吐雪崩场景，以及最终是如何利用缓存/限流自愈渡过难关的？'
          ],
          evidenceSources: ['简历结构特征映射', '岗位JD画像硬性碰撞'],
          generatedAt: record.importTime,
          modelVersion: '本地模拟评分'
        }
      };
    }
    onSelectCandidateWithView(cand, defaultView);
  };

  // Helper: Trigger Action with temporary success toast
  const triggerSuccessMsg = (msg: string) => {
    setActionSuccessMessage(msg);
    setTimeout(() => {
      setActionSuccessMessage(null);
    }, 4000);
  };

  // Action: Handle re-parsing
  const handleReparse = (recordId: string) => {
    setReparsingId(recordId);
    setTimeout(() => {
      onSetHomeResumeRecords(prev => prev.map(r => {
        if (r.id === recordId) {
          return {
            ...r,
            parseStatus: '解析成功',
            aiScore: r.aiScore ?? 81,
            matchScore: r.matchScore ?? 81,
            aiConclusion: r.aiConclusion ?? '推荐面试',
            failureReason: undefined
          };
        }
        return r;
      }));
      setReparsingId(null);
      triggerSuccessMsg('简历已调度到AI多模态解析底座，结构化重构成功！已自动更新评分。');
    }, 1000);
  };

  // Action: Change duplicate status
  const handleUpdateDuplicateStatus = (recordId: string, status: HomeResumeRecord['duplicateStatus']) => {
    onSetHomeResumeRecords(prev => prev.map(r => {
      if (r.id === recordId) {
        return {
          ...r,
          duplicateStatus: status
        };
      }
      return r;
    }));
    triggerSuccessMsg(`已成功完成人工排重确权！标记为：[${status}]。`);
  };

  // Action: Push hiring pipeline
  const handleAdvancePipeline = (recordName: string) => {
    triggerSuccessMsg(`候选人【${recordName}】已被成功推进至 [用人部门初筛] 阶段，已触发自动邮件邀请。`);
  };

  // Action: Add candidate to Talent Pool
  const handleAddToTalentPool = (recordName: string) => {
    triggerSuccessMsg(`候选人【${recordName}】已被成功编入 [企业高价值数字人才储备库]！`);
  };

  // Action: Toggle individual record selection
  const handleToggleSelectRecord = (id: string) => {
    setSelectedPendingRecordIds(prev =>
      prev.includes(id) ? prev.filter(i => i !== id) : [...prev, id]
    );
  };

  // Action: Toggle select current page
  const handleSelectCurrentPage = () => {
    const currentPageIds = paginatedRecords.map(r => r.id);
    const allCurrentSelected = currentPageIds.length > 0 && currentPageIds.every(id => selectedPendingRecordIds.includes(id));
    if (allCurrentSelected) {
      setSelectedPendingRecordIds(prev => prev.filter(id => !currentPageIds.includes(id)));
    } else {
      setSelectedPendingRecordIds(prev => Array.from(new Set([...prev, ...currentPageIds])));
    }
  };

  // Action: Select ALL filtered records across all pages
  const handleSelectAllFilteredRecords = () => {
    const allFilteredIds = filteredRecords.map(r => r.id);
    const isAllSelected = allFilteredIds.length > 0 && allFilteredIds.every(id => selectedPendingRecordIds.includes(id));
    if (isAllSelected) {
      setSelectedPendingRecordIds([]);
    } else {
      setSelectedPendingRecordIds(allFilteredIds);
    }
  };

  // Action: Batch AI Parse selected records
  const handleBatchParseSelected = () => {
    if (selectedPendingRecordIds.length === 0) return;
    setIsBatchParsing(true);
    setTimeout(() => {
      onSetHomeResumeRecords(prev => prev.map(r => {
        if (selectedPendingRecordIds.includes(r.id)) {
          return {
            ...r,
            parseStatus: '解析成功',
            aiScore: r.aiScore ?? Math.floor(78 + Math.random() * 15),
            matchScore: r.matchScore ?? Math.floor(80 + Math.random() * 14),
            aiConclusion: r.aiConclusion ?? '推荐面试',
            failureReason: undefined
          };
        }
        return r;
      }));
      const count = selectedPendingRecordIds.length;
      setSelectedPendingRecordIds([]);
      setIsBatchParsing(false);
      triggerSuccessMsg(`已成功完成选中的 ${count} 份待解析简历的 AI 智能解析与深度算法评估！`);
    }, 1200);
  };

  // Action: Batch Delete selected records
  const handleBatchDeleteSelected = () => {
    if (selectedPendingRecordIds.length === 0) return;
    if (window.confirm(`确定要从待解析列表中彻底删除选中的 ${selectedPendingRecordIds.length} 份简历吗？`)) {
      const count = selectedPendingRecordIds.length;
      onSetHomeResumeRecords(prev => prev.filter(r => !selectedPendingRecordIds.includes(r.id)));
      setSelectedPendingRecordIds([]);
      triggerSuccessMsg(`已成功批量删除 ${count} 份待解析简历！`);
    }
  };

  // Action: Single Delete record
  const handleSingleDeleteRecord = (record: HomeResumeRecord) => {
    if (window.confirm(`确定要删除候选人【${record.candidateName}】的待解析简历吗？`)) {
      onSetHomeResumeRecords(prev => prev.filter(r => r.id !== record.id));
      setSelectedPendingRecordIds(prev => prev.filter(id => id !== record.id));
      triggerSuccessMsg(`已成功删除候选人【${record.candidateName}】的待解析简历！`);
    }
  };

  return (
    <div className="space-y-6 animate-fade-in select-none">

      {/* 1. Grid: 5 Redesigned Stats Cards with active highlight */}
      <div className="grid grid-cols-2 lg:grid-cols-5 gap-4">

        {/* Card 1: 今日云猎同步 */}
        <div
          onClick={() => setActiveHomeDataView('cloud_sync')}
          className={`p-4.5 rounded-2xl shadow-xs cursor-pointer transition-all duration-200 border ${
            activeHomeDataView === 'cloud_sync'
              ? 'border-blue-400 bg-blue-50/15 shadow-sm ring-1 ring-blue-100'
              : 'bg-white border-gray-150 hover:border-blue-300'
          }`}
        >
          <div className="flex justify-between items-start">
            <p className={`text-[10px] font-bold uppercase tracking-wider ${activeHomeDataView === 'cloud_sync' ? 'text-blue-600' : 'text-gray-400'}`}>今日云猎同步</p>
            <span className="h-5 w-5 bg-blue-50 rounded-lg flex items-center justify-center text-blue-600 font-bold text-[10px]">云</span>
          </div>
          <div className="flex items-baseline space-x-1 mt-2">
            <p className="text-2xl font-black text-gray-950">{totalSyncToday}</p>
            <span className="text-[10px] text-gray-400 font-bold">份</span>
          </div>
          <span className={`text-[9px] font-bold mt-2.5 inline-block transition-all ${activeHomeDataView === 'cloud_sync' ? 'text-blue-700' : 'text-gray-400'}`}>
            {activeHomeDataView === 'cloud_sync' ? '● 正在查看此明细' : '点击切换下方明细 →'}
          </span>
        </div>

        {/* Card 2: 今日手动/批量导入 */}
        <div
          onClick={() => setActiveHomeDataView('manual_bulk_import')}
          className={`p-4.5 rounded-2xl shadow-xs cursor-pointer transition-all duration-200 border ${
            activeHomeDataView === 'manual_bulk_import'
              ? 'border-blue-400 bg-blue-50/15 shadow-sm ring-1 ring-blue-100'
              : 'bg-white border-gray-150 hover:border-blue-300'
          }`}
        >
          <div className="flex justify-between items-start">
            <p className={`text-[10px] font-bold uppercase tracking-wider ${activeHomeDataView === 'manual_bulk_import' ? 'text-blue-600' : 'text-gray-400'}`}>今日手动/批量导入</p>
            <span className="h-5 w-5 bg-emerald-50 rounded-lg flex items-center justify-center text-emerald-600 font-bold text-[10px]">手</span>
          </div>
          <div className="flex items-baseline space-x-1 mt-2">
            <p className="text-2xl font-black text-gray-950">{totalUploadToday}</p>
            <span className="text-[10px] text-gray-400 font-bold">份</span>
          </div>
          <span className={`text-[9px] font-bold mt-2.5 inline-block transition-all ${activeHomeDataView === 'manual_bulk_import' ? 'text-blue-700' : 'text-gray-400'}`}>
            {activeHomeDataView === 'manual_bulk_import' ? '● 正在查看此明细' : '点击切换下方明细 →'}
          </span>
        </div>

        {/* Card 3: 待解析简历 */}
        <div
          onClick={() => setActiveHomeDataView('pending_parse')}
          className={`p-4.5 rounded-2xl shadow-xs cursor-pointer transition-all duration-200 border ${
            activeHomeDataView === 'pending_parse'
              ? 'border-blue-400 bg-blue-50/15 shadow-sm ring-1 ring-blue-100'
              : 'bg-white border-gray-150 hover:border-blue-300'
          }`}
        >
          <div className="flex justify-between items-start">
            <p className={`text-[10px] font-bold uppercase tracking-wider ${activeHomeDataView === 'pending_parse' ? 'text-blue-600' : 'text-gray-400'}`}>待解析简历</p>
            <span className="h-5 w-5 bg-amber-50 rounded-lg flex items-center justify-center text-amber-600 font-bold text-[10px]">析</span>
          </div>
          <div className="flex items-baseline space-x-1 mt-2">
            <p className="text-2xl font-black text-amber-600">{pendingParseCount}</p>
            <span className="text-[10px] text-amber-500 font-bold">份</span>
          </div>
          <span className={`text-[9px] font-bold mt-2.5 inline-block transition-all ${activeHomeDataView === 'pending_parse' ? 'text-blue-700' : 'text-gray-400'}`}>
            {activeHomeDataView === 'pending_parse' ? '● 正在查看此明细' : '点击切换下方明细 →'}
          </span>
        </div>

        {/* Card 4: 疑似重复简历 */}
        <div
          onClick={() => setActiveHomeDataView('suspected_duplicate')}
          className={`p-4.5 rounded-2xl shadow-xs cursor-pointer transition-all duration-200 border ${
            activeHomeDataView === 'suspected_duplicate'
              ? 'border-blue-400 bg-blue-50/15 shadow-sm ring-1 ring-blue-100'
              : 'bg-white border-gray-150 hover:border-blue-300'
          }`}
        >
          <div className="flex justify-between items-start">
            <p className={`text-[10px] font-bold uppercase tracking-wider ${activeHomeDataView === 'suspected_duplicate' ? 'text-blue-600' : 'text-gray-400'}`}>疑似重复简历</p>
            <span className="h-5 w-5 bg-rose-50 rounded-lg flex items-center justify-center text-rose-600 font-bold text-[10px]">重</span>
          </div>
          <div className="flex items-baseline space-x-1 mt-2">
            <p className="text-2xl font-black text-rose-600">{suspectedDuplicatesCount}</p>
            <span className="text-[10px] text-rose-500 font-bold">份</span>
          </div>
          <span className={`text-[9px] font-bold mt-2.5 inline-block transition-all ${activeHomeDataView === 'suspected_duplicate' ? 'text-blue-700' : 'text-gray-400'}`}>
            {activeHomeDataView === 'suspected_duplicate' ? '● 正在查看此明细' : '点击切换下方明细 →'}
          </span>
        </div>

        {/* Card 5: 高匹配候选人 */}
        <div
          onClick={() => setActiveHomeDataView('high_match')}
          className={`p-4.5 rounded-2xl shadow-xs cursor-pointer transition-all duration-200 border col-span-2 lg:col-span-1 ${
            activeHomeDataView === 'high_match'
              ? 'border-blue-400 bg-blue-50/15 shadow-sm ring-1 ring-blue-100'
              : 'bg-white border-gray-150 hover:border-blue-300'
          }`}
        >
          <div className="flex justify-between items-start">
            <p className={`text-[10px] font-bold uppercase tracking-wider ${activeHomeDataView === 'high_match' ? 'text-blue-600' : 'text-gray-400'}`}>高匹配候选人</p>
            <span className="h-5 w-5 bg-blue-50 rounded-lg flex items-center justify-center text-blue-600 font-bold text-[10px]">荐</span>
          </div>
          <div className="flex items-baseline space-x-1 mt-2">
            <p className="text-2xl font-black text-blue-600">{highMatchCount}</p>
            <span className="text-[10px] text-blue-500 font-bold">人</span>
          </div>
          <span className={`text-[9px] font-bold mt-2.5 inline-block transition-all ${activeHomeDataView === 'high_match' ? 'text-blue-700' : 'text-gray-400'}`}>
            {activeHomeDataView === 'high_match' ? '● 正在查看此明细' : '点击切换下方明细 →'}
          </span>
        </div>
      </div>

      {/* 2. Embedded Real-time Details Panel */}
      <div id="home-data-details-section" className="bg-white border border-gray-150 rounded-3xl shadow-xs overflow-hidden transition-all duration-300">

        {/* Panel Header */}
        <div className="p-5 border-b border-gray-100 bg-gray-50/50 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
          <div className="space-y-1">
            <h3 className="font-bold text-sm text-gray-950 flex items-center gap-1.5">
              <Activity className="h-4.5 w-4.5 text-blue-600" />
              {activeHomeDataView === 'cloud_sync' && '今日云猎同步明细'}
              {activeHomeDataView === 'manual_bulk_import' && '今日手动/批量导入明细'}
              {activeHomeDataView === 'pending_parse' && '云猎同步待解析简历 (暂存区)'}
              {activeHomeDataView === 'suspected_duplicate' && '疑似重复简历明细'}
              {activeHomeDataView === 'high_match' && '高匹配候选人明细'}
            </h3>
            <p className="text-[10.5px] text-gray-400 font-medium">
              {activeHomeDataView === 'cloud_sync' && `今日已从世纪云猎同步 ${totalSyncToday} 份简历，以下为同步、解析、查重和AI处理记录。`}
              {activeHomeDataView === 'manual_bulk_import' && `今日通过手动上传 and 批量导入进入系统的简历，共 ${totalUploadToday} 份。`}
              {activeHomeDataView === 'pending_parse' && `云猎同步进来的简历在此暂存，尚未进行 AI 结构化解析。支持按岗位多选筛选，可选择整页或全选批量进行 AI 解析或删除。`}
              {activeHomeDataView === 'suspected_duplicate' && `检测到有 ${suspectedDuplicatesCount} 份可能包含相似手机、邮箱、经历的疑似重复简历档案。`}
              {activeHomeDataView === 'high_match' && `AI 筛选结果符合：评分 >= 80 且 推荐结论为[强烈推荐]或[推荐面试]的高契合英才，共 ${highMatchCount} 人。`}
            </p>
          </div>

          {/* Special Toolbar for 待解析简历 */}
          {activeHomeDataView === 'pending_parse' && (
            <div className="flex flex-wrap items-center gap-2.5">
              {/* Position Filter Multi-Select Dropdown */}
              <div className="relative">
                <button
                  onClick={() => setShowPositionFilterDropdown(!showPositionFilterDropdown)}
                  className={`px-3 py-1.5 rounded-xl border text-xs font-bold flex items-center gap-2 transition-all cursor-pointer shadow-3xs ${
                    selectedPositionsForPending.length > 0
                      ? 'bg-blue-50 border-blue-300 text-blue-700'
                      : 'bg-white border-gray-200 text-gray-700 hover:border-gray-300'
                  }`}
                >
                  <SlidersHorizontal className="h-3.5 w-3.5 text-blue-600" />
                  <span>
                    {selectedPositionsForPending.length === 0
                      ? '按同步岗位筛选'
                      : `已选岗位 (${selectedPositionsForPending.length})`}
                  </span>
                  <ChevronDown className={`h-3.5 w-3.5 text-gray-400 transition-transform ${showPositionFilterDropdown ? 'rotate-180' : ''}`} />
                </button>

                {/* Dropdown Menu */}
                {showPositionFilterDropdown && (
                  <div className="absolute right-0 mt-2 w-72 bg-white border border-gray-200 rounded-2xl shadow-xl z-30 p-3 space-y-2.5 animate-fade-in">
                    <div className="flex items-center justify-between pb-2 border-b border-gray-100">
                      <span className="text-xs font-bold text-gray-900 flex items-center gap-1.5">
                        <Filter className="h-3.5 w-3.5 text-blue-600" />
                        云猎同步岗位筛选
                      </span>
                      {selectedPositionsForPending.length > 0 && (
                        <button
                          onClick={() => setSelectedPositionsForPending([])}
                          className="text-[10px] text-blue-600 hover:text-blue-800 font-bold"
                        >
                          清空已选
                        </button>
                      )}
                    </div>

                    {/* Search Input */}
                    <div className="relative">
                      <Search className="h-3.5 w-3.5 absolute left-2.5 top-2.5 text-gray-400" />
                      <input
                        type="text"
                        placeholder="搜索同步岗位名称..."
                        value={positionSearchKeyword}
                        onChange={(e) => setPositionSearchKeyword(e.target.value)}
                        className="w-full pl-8 pr-3 py-1.5 bg-gray-50 border border-gray-200 rounded-xl text-xs focus:outline-none focus:border-blue-500 focus:bg-white"
                      />
                    </div>

                    {/* Quick Selection Buttons */}
                    <div className="flex items-center justify-between text-[11px] text-gray-500 px-0.5">
                      <button
                        onClick={() => setSelectedPositionsForPending([...allSyncedPositionTitles])}
                        className="text-blue-600 hover:underline font-bold"
                      >
                        勾选全部岗位 ({allSyncedPositionTitles.length})
                      </button>
                      <span>已选中 {selectedPositionsForPending.length} 个</span>
                    </div>

                    {/* Position List */}
                    <div className="max-h-48 overflow-y-auto divide-y divide-gray-50 space-y-0.5 pr-1">
                      {filteredPositionTitles.length === 0 ? (
                        <p className="text-center py-4 text-xs text-gray-400">无匹配同步岗位</p>
                      ) : (
                        filteredPositionTitles.map((title) => {
                          const isChecked = selectedPositionsForPending.includes(title);
                          const count = homeResumeRecords.filter(r =>
                            (r.parseStatus === '待解析' || r.parseStatus === '解析中' || r.parseStatus === '解析失败') &&
                            r.jobTitle === title
                          ).length;

                          return (
                            <label
                              key={title}
                              onClick={(e) => {
                                e.preventDefault();
                                setSelectedPositionsForPending(prev =>
                                  isChecked ? prev.filter(t => t !== title) : [...prev, title]
                                );
                              }}
                              className="flex items-center justify-between p-2 hover:bg-blue-50/50 rounded-xl cursor-pointer text-xs transition-colors"
                            >
                              <div className="flex items-center gap-2">
                                <div className={`h-4 w-4 rounded flex items-center justify-center border transition-all ${
                                  isChecked ? 'bg-blue-600 border-blue-600 text-white' : 'border-gray-300 bg-white'
                                }`}>
                                  {isChecked && <Check className="h-3 w-3 stroke-[3]" />}
                                </div>
                                <span className="font-semibold text-gray-800">{title}</span>
                              </div>
                              <span className="text-[10px] font-bold px-1.5 py-0.5 bg-gray-100 text-gray-600 rounded-md">
                                {count}份待解析
                              </span>
                            </label>
                          );
                        })
                      )}
                    </div>

                    {/* Footer */}
                    <div className="pt-2 border-t border-gray-100 flex justify-end">
                      <button
                        onClick={() => setShowPositionFilterDropdown(false)}
                        className="px-3 py-1 bg-blue-600 text-white rounded-lg text-xs font-bold hover:bg-blue-700 transition-colors"
                      >
                        完成筛选
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {/* Quick Batch Selection Buttons */}
              <button
                onClick={handleSelectCurrentPage}
                className="px-3 py-1.5 rounded-xl border border-gray-200 bg-white hover:bg-gray-50 text-gray-700 text-xs font-bold flex items-center gap-1.5 transition-colors cursor-pointer shadow-3xs"
              >
                <CheckSquare className="h-3.5 w-3.5 text-blue-600" />
                <span>选择本页 ({paginatedRecords.length})</span>
              </button>

              <button
                onClick={handleSelectAllFilteredRecords}
                className="px-3 py-1.5 rounded-xl border border-blue-200 bg-blue-50/50 hover:bg-blue-100/50 text-blue-700 text-xs font-bold flex items-center gap-1.5 transition-colors cursor-pointer shadow-3xs"
              >
                <Layers className="h-3.5 w-3.5 text-blue-600" />
                <span>
                  {selectedPendingRecordIds.length === filteredRecords.length && filteredRecords.length > 0
                    ? '取消全选'
                    : `全选所有简历 (${filteredRecords.length})`}
                </span>
              </button>
            </div>
          )}
        </div>

        {/* Selected Positions Chips (if filtered) */}
        {activeHomeDataView === 'pending_parse' && selectedPositionsForPending.length > 0 && (
          <div className="px-5 py-2.5 bg-blue-50/40 border-b border-gray-100 flex flex-wrap items-center gap-2">
            <span className="text-[11px] text-gray-500 font-bold flex items-center gap-1">
              <Filter className="h-3 w-3 text-blue-600" />
              当前岗位筛选：
            </span>
            {selectedPositionsForPending.map(pos => (
              <span key={pos} className="inline-flex items-center gap-1 px-2.5 py-1 bg-white border border-blue-200 text-blue-700 font-bold text-[10.5px] rounded-lg shadow-3xs">
                {pos}
                <button
                  onClick={() => setSelectedPositionsForPending(prev => prev.filter(p => p !== pos))}
                  className="hover:text-rose-600 transition-colors cursor-pointer"
                >
                  <X className="h-3 w-3" />
                </button>
              </span>
            ))}
            <button
              onClick={() => setSelectedPositionsForPending([])}
              className="text-[10.5px] text-blue-600 hover:underline font-bold ml-1"
            >
              重置筛选
            </button>
          </div>
        )}

        {/* Floating / Top Batch Action Banner for 待解析简历 */}
        {activeHomeDataView === 'pending_parse' && selectedPendingRecordIds.length > 0 && (
          <div className="m-4 p-3.5 bg-gradient-to-r from-blue-900 to-indigo-900 text-white rounded-2xl shadow-lg flex flex-col sm:flex-row items-center justify-between gap-3 animate-fade-in border border-blue-700/50">
            <div className="flex items-center gap-2.5">
              <div className="h-8 w-8 rounded-xl bg-blue-500/20 border border-blue-400/30 flex items-center justify-center font-black text-amber-300 text-sm">
                {selectedPendingRecordIds.length}
              </div>
              <div>
                <p className="font-bold text-xs">已选中 {selectedPendingRecordIds.length} 份云猎待解析简历</p>
                <p className="text-[10px] text-blue-200 mt-0.5">可执行一键 AI 批量解析生成人才档案，或彻底删除无用简历</p>
              </div>
            </div>

            <div className="flex items-center gap-2 w-full sm:w-auto justify-end">
              <button
                onClick={handleBatchParseSelected}
                disabled={isBatchParsing}
                className="px-3.5 py-1.5 bg-gradient-to-r from-amber-400 to-amber-500 hover:from-amber-500 hover:to-amber-600 text-gray-950 rounded-xl text-xs font-black flex items-center gap-1.5 transition-all shadow-md cursor-pointer disabled:opacity-50"
              >
                {isBatchParsing ? (
                  <>
                    <RefreshCw className="h-3.5 w-3.5 animate-spin" />
                    <span>AI 深度解析中...</span>
                  </>
                ) : (
                  <>
                    <Sparkles className="h-3.5 w-3.5 text-gray-950" />
                    <span>批量 AI 解析 ({selectedPendingRecordIds.length})</span>
                  </>
                )}
              </button>

              <button
                onClick={handleBatchDeleteSelected}
                disabled={isBatchParsing}
                className="px-3.5 py-1.5 bg-rose-600/90 hover:bg-rose-600 text-white rounded-xl text-xs font-bold flex items-center gap-1.5 transition-colors shadow-sm cursor-pointer"
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>批量删除</span>
              </button>

              <button
                onClick={() => setSelectedPendingRecordIds([])}
                className="px-2.5 py-1.5 bg-white/10 hover:bg-white/20 text-blue-100 rounded-xl text-xs font-bold transition-colors cursor-pointer"
              >
                取消
              </button>
            </div>
          </div>
        )}

        {/* Action toast inside panel */}
        {actionSuccessMessage && (
          <div className="mx-5 mt-4 p-3.5 bg-blue-50 border border-blue-100 text-blue-800 rounded-xl text-[10.5px] font-bold flex items-center justify-between animate-fade-in">
            <div className="flex items-center space-x-2">
              <span className="h-1.5 w-1.5 bg-blue-500 rounded-full animate-ping" />
              <span>{actionSuccessMessage}</span>
            </div>
            <button onClick={() => setActionSuccessMessage(null)} className="text-blue-400 hover:text-blue-700">关闭</button>
          </div>
        )}

        {/* Table representation */}
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs border-collapse">
            <thead>
              <tr className="bg-gray-50/55 border-b border-gray-100 text-gray-400 font-bold select-none text-[9.5px] uppercase tracking-wider">
                {activeHomeDataView === 'pending_parse' && (
                  <th className="p-3.5 pl-5 w-12 text-center">
                    <input
                      type="checkbox"
                      checked={paginatedRecords.length > 0 && paginatedRecords.every(r => selectedPendingRecordIds.includes(r.id))}
                      onChange={handleSelectCurrentPage}
                      className="rounded border-gray-300 text-blue-600 focus:ring-blue-500 h-4 w-4 cursor-pointer"
                      title="勾选/取消勾选当前页整页"
                    />
                  </th>
                )}
                <th className={`p-3.5 ${activeHomeDataView === 'pending_parse' ? 'pl-2' : 'pl-6'}`}>候选人姓名</th>
                {activeHomeDataView === 'manual_bulk_import' && <th className="p-3.5">导入方式</th>}
                {activeHomeDataView === 'manual_bulk_import' && <th className="p-3.5">文件名称</th>}
                {activeHomeDataView === 'cloud_sync' && <th className="p-3.5">来源平台</th>}
                <th className="p-3.5">{activeHomeDataView === 'pending_parse' ? '同步岗位名称' : '关联岗位'}</th>
                {(activeHomeDataView === 'cloud_sync' || activeHomeDataView === 'manual_bulk_import' || activeHomeDataView === 'pending_parse') && (
                  <th className="p-3.5">{activeHomeDataView === 'pending_parse' ? '同步时间' : '导入/同步时间'}</th>
                )}
                {activeHomeDataView === 'cloud_sync' && <th className="p-3.5">简历更新时间</th>}
                {activeHomeDataView === 'suspected_duplicate' && <th className="p-3.5 text-center">重复率</th>}
                {activeHomeDataView === 'suspected_duplicate' && <th className="p-3.5">疑似重复来源</th>}
                {activeHomeDataView === 'suspected_duplicate' && <th className="p-3.5">查重原因</th>}
                {activeHomeDataView === 'suspected_duplicate' && <th className="p-3.5">合并建议</th>}
                {activeHomeDataView === 'high_match' && <th className="p-3.5">最近任职公司</th>}
                {activeHomeDataView === 'high_match' && <th className="p-3.5">当前职位</th>}
                {activeHomeDataView !== 'pending_parse' && activeHomeDataView !== 'suspected_duplicate' && <th className="p-3.5 text-center">AI评分</th>}
                {activeHomeDataView === 'high_match' && <th className="p-3.5 text-center">岗位匹配度</th>}
                {activeHomeDataView === 'high_match' && <th className="p-3.5 text-center">AI推荐结论</th>}
                {activeHomeDataView !== 'pending_parse' && activeHomeDataView !== 'suspected_duplicate' && <th className="p-3.5">当前阶段</th>}
                <th className="p-3.5 text-center">状态</th>
                {activeHomeDataView === 'pending_parse' && <th className="p-3.5">失败原因/日志</th>}
                <th className="p-3.5 text-right pr-6">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-100 font-medium text-gray-700">
              {paginatedRecords.length === 0 ? (
                <tr>
                  <td colSpan={10} className="text-center py-12 text-gray-400 font-medium">
                    <p className="text-sm">暂无符合条件的待解析简历数据</p>
                    {selectedPositionsForPending.length > 0 && (
                      <button
                        onClick={() => setSelectedPositionsForPending([])}
                        className="mt-2 text-xs text-blue-600 hover:underline font-bold"
                      >
                        重置筛选条件
                      </button>
                    )}
                  </td>
                </tr>
              ) : (
                paginatedRecords.map((rec) => {
                  const isParsingThis = reparsingId === rec.id;
                  const isSelected = selectedPendingRecordIds.includes(rec.id);

                  return (
                    <tr
                      key={rec.id}
                      className={`transition-colors ${
                        isSelected ? 'bg-blue-50/40 hover:bg-blue-50/60' : 'hover:bg-gray-50/30'
                      }`}
                    >
                      {/* Selection Checkbox for pending parse */}
                      {activeHomeDataView === 'pending_parse' && (
                        <td className="p-3.5 pl-5 w-12 text-center">
                          <input
                            type="checkbox"
                            checked={isSelected}
                            onChange={() => handleToggleSelectRecord(rec.id)}
                            className="rounded border-gray-300 text-blue-600 focus:ring-blue-500 h-4 w-4 cursor-pointer"
                          />
                        </td>
                      )}

                      {/* 候选人姓名 */}
                      <td className={`p-3.5 ${activeHomeDataView === 'pending_parse' ? 'pl-2' : 'pl-6'}`}>
                        <div className="flex items-center space-x-2.5">
                          <div className="h-7 w-7 rounded-full bg-blue-600 text-white flex items-center justify-center font-bold text-[10px] shadow-3xs">
                            {rec.candidateName.charAt(0)}
                          </div>
                          <div>
                            <p className="font-bold text-gray-950">{rec.candidateName}</p>
                            <p className="text-[9.5px] text-gray-400 mt-0.5">{rec.source}</p>
                          </div>
                        </div>
                      </td>

                      {/* 导入方式 (手动/批量专属) */}
                      {activeHomeDataView === 'manual_bulk_import' && (
                        <td className="p-3.5 text-gray-800">
                          <span className={`px-2 py-0.5 rounded-lg text-[9.5px] font-bold ${
                            rec.importMethod === '手动录入' ? 'bg-amber-50 text-amber-700 border border-amber-100' : 'bg-blue-50 text-blue-700 border border-blue-100'
                          }`}>
                            {rec.importMethod}
                          </span>
                        </td>
                      )}

                      {/* 导入文件名 */}
                      {activeHomeDataView === 'manual_bulk_import' && (
                        <td className="p-3.5 text-gray-400 font-mono text-[10px] truncate max-w-[120px]" title={rec.fileName}>
                          {rec.fileName}
                        </td>
                      )}

                      {/* 来源平台 (云猎专属) */}
                      {activeHomeDataView === 'cloud_sync' && (
                        <td className="p-3.5 text-gray-600 font-semibold">{rec.source}</td>
                      )}

                      {/* 关联岗位 / 同步岗位名称 */}
                      <td className="p-3.5 text-gray-900 font-semibold truncate max-w-[150px]" title={rec.jobTitle}>
                        <span className="px-2 py-0.5 bg-gray-100 text-gray-800 rounded-md font-bold text-xs">
                          {rec.jobTitle}
                        </span>
                      </td>

                      {/* 同步/导入时间 */}
                      {(activeHomeDataView === 'cloud_sync' || activeHomeDataView === 'manual_bulk_import' || activeHomeDataView === 'pending_parse') && (
                        <td className="p-3.5 text-gray-400 font-mono text-[10px]">
                          {rec.importTime}
                        </td>
                      )}

                      {/* 简历更新时间 */}
                      {activeHomeDataView === 'cloud_sync' && (
                        <td className="p-3.5 text-gray-400 font-mono text-[10px]">
                          {rec.resumeUpdatedAt}
                        </td>
                      )}

                      {/* 重复率 (查重专属) */}
                      {activeHomeDataView === 'suspected_duplicate' && (
                        <td className="p-3.5 text-center font-mono font-black text-rose-600">
                          {rec.duplicateRate ?? 85}%
                        </td>
                      )}

                      {/* 疑似重复来源 */}
                      {activeHomeDataView === 'suspected_duplicate' && (
                        <td className="p-3.5 text-gray-700 font-bold">
                          {rec.candidateName === '样例03' ? '样例01' : '样例历史01 (企业历史人才库)'}
                        </td>
                      )}

                      {/* 查重原因 */}
                      {activeHomeDataView === 'suspected_duplicate' && (
                        <td className="p-3.5 text-gray-500 text-[10.5px]">
                          {rec.candidateName === '样例03' ? '手机号完全重合' : '姓名与最近工作经历强相似'}
                        </td>
                      )}

                      {/* 合并建议 */}
                      {activeHomeDataView === 'suspected_duplicate' && (
                        <td className="p-3.5">
                          <span className={`px-2 py-0.5 rounded text-[9px] font-bold ${
                            rec.duplicateRate && rec.duplicateRate >= 90 ? 'bg-rose-50 text-rose-700 border border-rose-100' : 'bg-amber-50 text-amber-700 border border-amber-100'
                          }`}>
                            {rec.duplicateRate && rec.duplicateRate >= 90 ? '高危：建议物理合并' : '建议人工审核'}
                          </span>
                        </td>
                      )}

                      {/* 最近任职公司 */}
                      {activeHomeDataView === 'high_match' && (
                        <td className="p-3.5 text-gray-800 font-bold">
                          {rec.candidateName === '样例04' ? '示例企业11' : '示例企业03 / 知名互联网公司'}
                        </td>
                      )}

                      {/* 当前职位 */}
                      {activeHomeDataView === 'high_match' && (
                        <td className="p-3.5 text-gray-500 font-medium">
                          {rec.candidateName === '样例04' ? '后端开发工程师' : '资深产品经理'}
                        </td>
                      )}

                      {/* AI 评分 */}
                      {activeHomeDataView !== 'pending_parse' && activeHomeDataView !== 'suspected_duplicate' && (
                        <td className="p-3.5 text-center font-mono font-bold text-gray-950">
                          {rec.aiScore ? (
                            <span className={`px-2 py-0.5 rounded-lg text-xs font-black ${
                              rec.aiScore >= 85 ? 'text-emerald-700 bg-emerald-50' : 'text-blue-700 bg-blue-50'
                            }`}>
                              {rec.aiScore}分
                            </span>
                          ) : '—'}
                        </td>
                      )}

                      {/* 岗位匹配度 */}
                      {activeHomeDataView === 'high_match' && (
                        <td className="p-3.5 text-center font-mono font-black text-emerald-600">
                          {rec.matchScore ?? 90}%
                        </td>
                      )}

                      {/* AI推荐结论 */}
                      {activeHomeDataView === 'high_match' && (
                        <td className="p-3.5 text-center">
                          <span className={`px-2 py-0.5 rounded text-[9.5px] font-bold ${
                            rec.aiConclusion === '强烈推荐' ? 'bg-emerald-100 text-emerald-800' : 'bg-blue-100 text-blue-800'
                          }`}>
                            {rec.aiConclusion}
                          </span>
                        </td>
                      )}

                      {/* 当前阶段 */}
                      {activeHomeDataView !== 'pending_parse' && activeHomeDataView !== 'suspected_duplicate' && (
                        <td className="p-3.5 text-gray-500">
                          <span className="bg-gray-100 text-gray-700 px-2 py-0.5 rounded text-[10px] font-bold">{rec.processStatus}</span>
                        </td>
                      )}

                      {/* 解析状态 */}
                      <td className="p-3.5 text-center">
                        {isParsingThis ? (
                          <span className="text-[10px] text-blue-600 font-bold flex items-center justify-center gap-1.5">
                            <RefreshCw className="h-3 w-3 animate-spin text-blue-500" />
                            <span>AI处理中...</span>
                          </span>
                        ) : (
                          <span className={`px-2 py-0.5 rounded-lg text-[9.5px] font-bold ${
                            rec.parseStatus === '解析成功' ? 'bg-emerald-50 text-emerald-700' :
                            rec.parseStatus === '解析中' ? 'bg-blue-50 text-blue-700 animate-pulse' :
                            rec.parseStatus === '待解析' ? 'bg-amber-50 text-amber-700 border border-amber-200' :
                            'bg-rose-50 text-rose-700'
                          }`}>
                            {rec.parseStatus}
                          </span>
                        )}
                      </td>

                      {/* 待解析的失败原因/日志 */}
                      {activeHomeDataView === 'pending_parse' && (
                        <td className="p-3.5 text-gray-400 text-[10px] font-mono font-medium max-w-[150px] truncate" title={rec.failureReason || '云猎同步入库，暂未解析'}>
                          {rec.parseStatus === '解析失败' ? (
                            <span className="text-rose-600 font-bold">{rec.failureReason || '解析异常'}</span>
                          ) : (
                            <span>暂未解析 (暂存区)</span>
                          )}
                        </td>
                      )}

                      {/* 操作区域 */}
                      <td className="p-3.5 text-right pr-6 space-x-1.5 whitespace-nowrap">
                        {activeHomeDataView === 'cloud_sync' && (
                          <>
                            <button
                              onClick={() => handleOpenCandidate(rec)}
                              className="text-[9.5px] bg-white border border-blue-200 hover:border-blue-600 hover:bg-blue-50/15 hover:text-blue-700 text-blue-600 font-bold px-2.5 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs"
                            >
                              查看详情
                            </button>
                            <button
                              onClick={() => handleOpenCandidate(rec)}
                              className="text-[9.5px] text-blue-600 hover:text-blue-800 font-black px-1"
                            >
                              原始简历
                            </button>
                            <button
                              onClick={() => handleReparse(rec.id)}
                              disabled={isParsingThis}
                              className="text-[9.5px] text-gray-400 hover:text-black font-black px-1"
                            >
                              重新解析
                            </button>
                            {rec.duplicateStatus === '疑似重复' && (
                              <button
                                onClick={() => handleOpenCandidate(rec, 'dup')}
                                className="text-[9.5px] text-rose-600 hover:text-rose-800 font-black px-1"
                              >
                                处理查重
                              </button>
                            )}
                          </>
                        )}

                        {activeHomeDataView === 'manual_bulk_import' && (
                          <>
                            <button
                              onClick={() => handleOpenCandidate(rec)}
                              className="text-[9.5px] bg-white border border-blue-200 hover:border-blue-600 hover:bg-blue-50/15 hover:text-blue-700 text-blue-600 font-bold px-2.5 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs"
                            >
                              查看详情
                            </button>
                            <button
                              onClick={() => handleOpenCandidate(rec)}
                              className="text-[9.5px] text-blue-600 hover:text-blue-800 font-black px-1"
                            >
                              原始简历
                            </button>
                            <button
                              onClick={() => handleReparse(rec.id)}
                              disabled={isParsingThis}
                              className="text-[9.5px] text-gray-400 hover:text-black font-black px-1"
                            >
                              重新解析
                            </button>
                            {rec.duplicateStatus === '疑似重复' && (
                              <button
                                onClick={() => handleOpenCandidate(rec, 'dup')}
                                className="text-[9.5px] text-rose-600 hover:text-rose-800 font-black px-1"
                              >
                                处理查重
                              </button>
                            )}
                          </>
                        )}

                        {activeHomeDataView === 'pending_parse' && (
                          <>
                            <button
                              onClick={() => handleReparse(rec.id)}
                              disabled={isParsingThis || rec.parseStatus === '解析中'}
                              className="text-[10px] bg-blue-600 hover:bg-blue-700 text-white font-extrabold px-3 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs inline-flex items-center gap-1"
                            >
                              <Sparkles className="h-3 w-3 text-amber-300" />
                              <span>AI解析</span>
                            </button>
                            <button
                              onClick={() => handleSingleDeleteRecord(rec)}
                              className="text-[10px] text-rose-600 hover:text-rose-800 hover:bg-rose-50 font-extrabold px-2 py-1.5 rounded-lg transition-all cursor-pointer inline-flex items-center gap-1"
                            >
                              <Trash2 className="h-3 w-3" />
                              <span>删除</span>
                            </button>
                            <button
                              onClick={() => handleOpenCandidate(rec)}
                              className="text-[10px] text-gray-500 hover:text-gray-900 font-extrabold px-2 py-1.5 rounded-lg transition-colors cursor-pointer"
                            >
                              查看详情
                            </button>
                          </>
                        )}

                      {activeHomeDataView === 'suspected_duplicate' && (
                        <>
                          <button
                            onClick={() => handleOpenCandidate(rec)}
                            className="text-[9.5px] bg-white border border-blue-200 hover:border-blue-600 hover:bg-blue-50/15 hover:text-blue-700 text-blue-600 font-bold px-2.5 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs"
                          >
                            查看详情
                          </button>
                          <button
                            onClick={() => handleOpenCandidate(rec, 'dup')}
                            className="text-[9.5px] text-blue-600 hover:text-blue-800 font-black px-2"
                          >
                            查看查重依据
                          </button>
                          <button
                            onClick={() => handleUpdateDuplicateStatus(rec.id, '低重复')}
                            className="text-[9.5px] text-emerald-600 hover:text-emerald-800 font-black px-1.5"
                          >
                            标记为非重复
                          </button>
                          <button
                            onClick={() => handleUpdateDuplicateStatus(rec.id, '待人工确认')}
                            className="text-[9.5px] text-amber-600 hover:text-amber-800 font-black px-1.5"
                          >
                            转人工确认
                          </button>
                          <button
                            onClick={() => {
                              onSetHomeResumeRecords(prev => prev.filter(r => r.id !== rec.id));
                              triggerSuccessMsg(`候选人【${rec.candidateName}】档案合并流程发起成功！已移除首页查重冲突列表并归并关联数据。`);
                            }}
                            className="text-[9.5px] bg-rose-50 text-rose-700 border border-rose-100 hover:bg-rose-100 font-bold px-2.5 py-1 rounded-lg transition-all cursor-pointer"
                          >
                            合并档案
                          </button>
                        </>
                      )}

                      {activeHomeDataView === 'high_match' && (
                        <>
                          <button
                            onClick={() => handleOpenCandidate(rec)}
                            className="text-[9.5px] bg-white border border-blue-200 hover:border-blue-600 hover:bg-blue-50/15 hover:text-blue-700 text-blue-600 font-bold px-2.5 py-1.5 rounded-lg transition-all cursor-pointer shadow-3xs"
                          >
                            查看详情
                          </button>
                          <button
                            onClick={() => handleOpenCandidate(rec, 'ai')}
                            className="text-[9.5px] text-blue-600 hover:text-blue-800 font-black px-2"
                          >
                            查看AI评分依据
                          </button>
                          <button
                            onClick={() => handleAdvancePipeline(rec.candidateName)}
                            className="text-[9.5px] text-emerald-600 hover:text-emerald-800 font-black px-1.5"
                          >
                            推进流程
                          </button>
                        </>
                      )}
                    </td>

                  </tr>
                );
              }))}
            </tbody>
          </table>
        </div>

        {/* Panel Footer with Pagination */}
        <div className="p-4 border-t border-gray-100 bg-gray-50/20 flex items-center justify-between">
          <div className="text-gray-400 text-[10px] font-bold">
            共 {totalItems} 份简历
          </div>

          <div className="flex items-center space-x-2">
            <button
              onClick={() => setCurrentPage(prev => Math.max(1, prev - 1))}
              disabled={currentPage === 1}
              className="p-1.5 bg-white border border-gray-200 hover:border-black rounded-lg text-gray-500 hover:text-black transition-all cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>

            <span className="text-[11px] font-bold text-gray-700">
              第 {currentPage} / {totalPages} 页
            </span>

            <button
              onClick={() => setCurrentPage(prev => Math.min(totalPages, prev + 1))}
              disabled={currentPage === totalPages}
              className="p-1.5 bg-white border border-gray-200 hover:border-black rounded-lg text-gray-500 hover:text-black transition-all cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>
        </div>

      </div>



    </div>
  );
}
