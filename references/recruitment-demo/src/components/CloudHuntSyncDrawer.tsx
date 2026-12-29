/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useState, useEffect } from 'react';
import {
  X,
  RefreshCw,
  Sliders,
  AlertTriangle,
  CheckCircle2,
  Clock,
  Play,
  Settings,
  ArrowRight,
  Database,
  Search,
  Filter,
  Eye,
  Check
} from 'lucide-react';
import { SyncRecord, Candidate } from '../types';

interface CloudHuntSyncDrawerProps {
  isOpen: boolean;
  onClose: () => void;
  syncRecords: SyncRecord[];
  candidates: Candidate[];
  onAddCandidate?: (cand: Candidate) => void;
  onSetCandidates?: React.Dispatch<React.SetStateAction<Candidate[]>>;
  initialTab?: 'all' | 'success' | 'parsing' | 'exceptions';
}

export default function CloudHuntSyncDrawer({
  isOpen,
  onClose,
  syncRecords: initialSyncRecords,
  candidates,
  onAddCandidate,
  onSetCandidates,
  initialTab = 'all'
}: CloudHuntSyncDrawerProps) {
  // Tabs: 全部同步记录, 同步成功, 解析中, 异常与重复
  const [activeTab, setActiveTab] = useState<'all' | 'success' | 'parsing' | 'exceptions'>(initialTab);

  useEffect(() => {
    if (isOpen) {
      setActiveTab(initialTab);
    }
  }, [initialTab, isOpen]);

  // Local states for search and filters
  const [searchTerm, setSearchTerm] = useState('');
  const [platformFilter, setPlatformFilter] = useState('all');
  const [positionFilter, setPositionFilter] = useState('all');
  const [syncStatusFilter, setSyncStatusFilter] = useState('all');
  const [parseStatusFilter, setParseStatusFilter] = useState('all');
  const [dedupStatusFilter, setDedupStatusFilter] = useState('all');
  const [aiStatusFilter, setAiStatusFilter] = useState('all');

  // Simulated records inside state
  const [records, setRecords] = useState<any[]>([
    {
      id: 'sync_1',
      candidateName: '样例08',
      sourcePlatform: '世纪云猎',
      position: '高级后端开发工程师 (Java/Go)',
      taskName: '北京后端中高端专项挖猎',
      resumeUpdateTime: '2026-06-24 18:30',
      syncTime: '2026-06-25 10:15',
      syncStatus: '同步成功',
      parseStatus: '解析成功',
      dedupStatus: '低重复',
      aiStatus: '已生成候选人档案',
      failReason: '—'
    },
    {
      id: 'sync_2',
      candidateName: '样例03',
      sourcePlatform: 'Boss直聘',
      position: '高级产品经理',
      taskName: '春季产品核心储备',
      resumeUpdateTime: '2026-06-25 09:20',
      syncTime: '2026-06-25 11:30',
      syncStatus: '疑似重复',
      parseStatus: '解析成功',
      dedupStatus: '疑似重复',
      aiStatus: '已挂起待确认',
      failReason: '与存量简历[样例01]重合率92%（电话一致）'
    },
    {
      id: 'sync_3',
      candidateName: '样例11',
      sourcePlatform: '智联招聘',
      position: '高级前端开发工程师',
      taskName: '前端TL骨干补强',
      resumeUpdateTime: '2026-06-23 15:45',
      syncTime: '2026-06-25 14:00',
      syncStatus: '同步失败',
      parseStatus: '解析失败',
      dedupStatus: '未验证',
      aiStatus: '数据缺失',
      failReason: '第三方简历接口响应超时，PDF下载失败'
    },
    {
      id: 'sync_4',
      candidateName: '样例12',
      sourcePlatform: '猎聘网',
      position: '大数据架构师',
      taskName: '数据中台专家挖猎',
      resumeUpdateTime: '2026-06-25 15:00',
      syncTime: '2026-06-25 15:10',
      syncStatus: '同步成功',
      parseStatus: '解析中',
      dedupStatus: '未验证',
      aiStatus: '解析中',
      failReason: '—'
    },
    {
      id: 'sync_5',
      candidateName: '样例13',
      sourcePlatform: '世纪云猎',
      position: 'Go语言研发专家',
      taskName: '北京后端中高端专项挖猎',
      resumeUpdateTime: '2026-06-24 20:00',
      syncTime: '2026-06-25 16:30',
      syncStatus: '待同步',
      parseStatus: '待解析',
      dedupStatus: '未验证',
      aiStatus: '待同步',
      failReason: '—'
    }
  ]);

  if (!isOpen) return null;

  // Handle actions
  const handleViewResume = (name: string) => {
    alert(`【查看简历】功能：展示候选人「${name}」的云端原始简历备份。`);
  };

  const handleRetrySync = (id: string, name: string) => {
    alert(`重新同步候选人「${name}」的招聘平台数据...`);
    setRecords(prev => prev.map(r => r.id === id ? {
      ...r,
      syncStatus: '同步成功',
      parseStatus: '解析中',
      aiStatus: '解析中',
      failReason: '—'
    } : r));
  };

  const handleRetryParse = (id: string, name: string) => {
    alert(`重新调用AI深度模型解析候选人「${name}」的简历附件...`);
    setRecords(prev => prev.map(r => r.id === id ? {
      ...r,
      parseStatus: '解析成功',
      dedupStatus: '低重复',
      aiStatus: '已生成候选人档案'
    } : r));
  };

  const handleResolveDuplicate = (id: string, name: string) => {
    alert(`处理候选人「${name}」的重复状态：同意合并，已融合档案！`);
    setRecords(prev => prev.map(r => r.id === id ? {
      ...r,
      dedupStatus: '低重复',
      syncStatus: '同步成功',
      aiStatus: '已生成候选人档案'
    } : r));
  };

  const handleShowFailReason = (reason: string) => {
    alert(`异常失败详情：\n${reason}`);
  };

  // Clickable stats
  const totalCount = records.length;
  const successCount = records.filter(r => r.syncStatus === '同步成功').length;
  const parsingCount = records.filter(r => r.parseStatus === '解析中').length;
  const duplicateCount = records.filter(r => r.dedupStatus === '疑似重复').length;
  const failedCount = records.filter(r => r.syncStatus === '同步失败').length;

  // Filter records
  const filteredRecords = records.filter(r => {
    // Search
    if (searchTerm && !r.candidateName.toLowerCase().includes(searchTerm.toLowerCase()) && !r.position.toLowerCase().includes(searchTerm.toLowerCase())) {
      return false;
    }
    // Tab filters
    if (activeTab === 'success' && r.syncStatus !== '同步成功') return false;
    if (activeTab === 'parsing' && r.parseStatus !== '解析中') return false;
    if (activeTab === 'exceptions' && r.syncStatus !== '同步失败' && r.syncStatus !== '疑似重复') return false;

    // Advanced filters
    if (platformFilter !== 'all' && r.sourcePlatform !== platformFilter) return false;
    if (positionFilter !== 'all' && !r.position.includes(positionFilter)) return false;
    if (syncStatusFilter !== 'all' && r.syncStatus !== syncStatusFilter) return false;
    if (parseStatusFilter !== 'all' && r.parseStatus !== parseStatusFilter) return false;
    if (dedupStatusFilter !== 'all' && r.dedupStatus !== dedupStatusFilter) return false;
    if (aiStatusFilter !== 'all' && r.aiStatus !== aiStatusFilter) return false;

    return true;
  });

  return (
    <div className="fixed inset-0 bg-black/40 backdrop-blur-xs flex items-center justify-center z-100 select-none animate-fade-in p-6">
      <div className="bg-white w-full max-w-6xl h-[90vh] rounded-3xl shadow-2xl flex flex-col border border-gray-150 animate-scale-in">

        {/* Header Block */}
        <div className="px-6 py-4.5 border-b border-gray-150 bg-gray-50/50 flex items-center justify-between">
          <div className="flex items-center space-x-3">
            <div className="h-10 w-10 bg-black text-white rounded-2xl flex items-center justify-center">
              <RefreshCw className="h-5 w-5" />
            </div>
            <div>
              <h3 className="font-black text-sm text-gray-900 tracking-tight">世纪云猎同步中心</h3>
              <p className="text-[10px] text-gray-400 mt-0.5">多渠道简历一键极速回流、智能结构化排重及全域流程溯源</p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 hover:bg-gray-200 rounded-xl text-gray-400 hover:text-black cursor-pointer transition-colors"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* Content Area */}
        <div className="flex-1 overflow-y-auto p-6 space-y-6">

          {/* 1. Clickable Statistics Cards */}
          <div className="grid grid-cols-5 gap-3.5">
            {[
              { id: 'all', label: '本次同步数量', value: totalCount, color: 'border-gray-200 text-gray-900' },
              { id: 'success', label: '同步成功', value: successCount, color: 'border-emerald-100 text-emerald-700 bg-emerald-50/10' },
              { id: 'parsing', label: '解析中', value: parsingCount, color: 'border-blue-100 text-blue-700 bg-blue-50/10' },
              { id: 'exceptions', label: '疑似重复', value: duplicateCount, color: 'border-amber-100 text-amber-700 bg-amber-50/10' },
              { id: 'failed', label: '同步失败', value: failedCount, color: 'border-rose-100 text-rose-700 bg-rose-50/10' }
            ].map((stat) => (
              <button
                key={stat.id}
                onClick={() => {
                  if (stat.id === 'all') setActiveTab('all');
                  else if (stat.id === 'success') setActiveTab('success');
                  else if (stat.id === 'parsing') setActiveTab('parsing');
                  else if (stat.id === 'exceptions') setActiveTab('exceptions');
                  else if (stat.id === 'failed') {
                    setActiveTab('exceptions');
                    setSyncStatusFilter('同步失败');
                  }
                }}
                className={`p-4 rounded-2xl border text-left transition-all hover:scale-102 cursor-pointer ${stat.color} ${
                  (activeTab === stat.id) ? 'ring-2 ring-black border-transparent' : ''
                }`}
              >
                <span className="text-[10px] text-gray-400 font-bold block">{stat.label}</span>
                <span className="text-2xl font-black block mt-1">{stat.value}</span>
              </button>
            ))}
          </div>

          {/* 2. Filter Area */}
          <div className="bg-gray-50/50 p-4 rounded-2xl border border-gray-150 space-y-3">
            <div className="flex items-center space-x-2 text-[10px] text-gray-400 font-bold uppercase tracking-wider mb-1">
              <Filter className="h-3.5 w-3.5" />
              <span>多维智能筛选检索</span>
            </div>
            <div className="grid grid-cols-4 gap-3">
              {/* Search */}
              <div className="relative">
                <Search className="absolute left-3.5 top-3 h-3.5 w-3.5 text-gray-400" />
                <input
                  type="text"
                  placeholder="搜索姓名 / 岗位"
                  value={searchTerm}
                  onChange={(e) => setSearchTerm(e.target.value)}
                  className="w-full bg-white border border-gray-200 rounded-xl pl-9 pr-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black"
                />
              </div>

              {/* Platform */}
              <select
                value={platformFilter}
                onChange={(e) => setPlatformFilter(e.target.value)}
                className="bg-white border border-gray-200 rounded-xl px-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black cursor-pointer"
              >
                <option value="all">来源平台 (全部)</option>
                <option value="世纪云猎">世纪云猎</option>
                <option value="Boss直聘">Boss直聘</option>
                <option value="猎聘网">猎聘网</option>
                <option value="智联招聘">智联招聘</option>
              </select>

              {/* Position */}
              <select
                value={positionFilter}
                onChange={(e) => setPositionFilter(e.target.value)}
                className="bg-white border border-gray-200 rounded-xl px-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black cursor-pointer"
              >
                <option value="all">关联岗位 (全部)</option>
                <option value="后端">高级后端开发工程师</option>
                <option value="产品">产品经理/高级产品</option>
                <option value="前端">高级前端开发工程师</option>
                <option value="数据">大数据架构师</option>
              </select>

              {/* Sync Status */}
              <select
                value={syncStatusFilter}
                onChange={(e) => setSyncStatusFilter(e.target.value)}
                className="bg-white border border-gray-200 rounded-xl px-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black cursor-pointer"
              >
                <option value="all">同步状态 (全部)</option>
                <option value="待同步">待同步</option>
                <option value="同步成功">同步成功</option>
                <option value="同步失败">同步失败</option>
                <option value="疑似重复">疑似重复</option>
              </select>
            </div>

            <div className="grid grid-cols-3 gap-3">
              {/* Parse Status */}
              <select
                value={parseStatusFilter}
                onChange={(e) => setParseStatusFilter(e.target.value)}
                className="bg-white border border-gray-200 rounded-xl px-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black cursor-pointer"
              >
                <option value="all">解析状态 (全部)</option>
                <option value="待解析">待解析</option>
                <option value="解析中">解析中</option>
                <option value="解析成功">解析成功</option>
                <option value="解析失败">解析失败</option>
              </select>

              {/* Dedup Status */}
              <select
                value={dedupStatusFilter}
                onChange={(e) => setDedupStatusFilter(e.target.value)}
                className="bg-white border border-gray-200 rounded-xl px-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black cursor-pointer"
              >
                <option value="all">查重状态 (全部)</option>
                <option value="未验证">未验证</option>
                <option value="低重复">低重复</option>
                <option value="疑似重复">疑似重复</option>
              </select>

              {/* AI Status */}
              <select
                value={aiStatusFilter}
                onChange={(e) => setAiStatusFilter(e.target.value)}
                className="bg-white border border-gray-200 rounded-xl px-3.5 py-2 text-xs font-bold text-gray-900 focus:outline-none focus:border-black cursor-pointer"
              >
                <option value="all">AI处理状态 (全部)</option>
                <option value="待同步">待同步</option>
                <option value="解析中">解析中</option>
                <option value="已挂起待确认">已挂起待确认</option>
                <option value="数据缺失">数据缺失</option>
                <option value="已生成候选人档案">已生成候选人档案</option>
              </select>
            </div>
          </div>

          {/* 3. Category Tabs */}
          <div className="border-b border-gray-150 flex space-x-5">
            {[
              { id: 'all', label: '全部同步记录' },
              { id: 'success', label: '同步成功' },
              { id: 'parsing', label: '解析中' },
              { id: 'exceptions', label: '异常与重复' }
            ].map((tab) => (
              <button
                key={tab.id}
                onClick={() => {
                  setActiveTab(tab.id as any);
                  setSyncStatusFilter('all'); // reset to show correct category
                }}
                className={`pb-3 text-xs font-black transition-all border-b-2 cursor-pointer ${
                  activeTab === tab.id
                    ? 'border-black text-black'
                    : 'border-transparent text-gray-400 hover:text-black'
                }`}
              >
                {tab.label}
              </button>
            ))}
          </div>

          {/* 4. Table view */}
          <div className="border border-gray-150 rounded-2xl overflow-hidden bg-white">
            <table className="w-full text-left border-collapse text-xs select-text">
              <thead>
                <tr className="bg-gray-50 border-b border-gray-100 font-bold text-gray-400 text-[10.5px]">
                  <th className="p-3.5 font-bold">候选人姓名</th>
                  <th className="p-3.5 font-bold">来源平台</th>
                  <th className="p-3.5 font-bold">关联岗位</th>
                  <th className="p-3.5 font-bold">云猎任务名称</th>
                  <th className="p-3.5 font-bold">简历更新时间</th>
                  <th className="p-3.5 font-bold">同步时间</th>
                  <th className="p-3.5 font-bold text-center">同步状态</th>
                  <th className="p-3.5 font-bold text-center">解析状态</th>
                  <th className="p-3.5 font-bold text-center">查重状态</th>
                  <th className="p-3.5 font-bold text-center">AI处理状态</th>
                  <th className="p-3.5 font-bold text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-gray-100 font-bold text-gray-700">
                {filteredRecords.map((rec) => (
                  <tr key={rec.id} className="hover:bg-gray-50/40 transition-colors">
                    <td className="p-3.5 font-black text-gray-900">{rec.candidateName}</td>
                    <td className="p-3.5 text-gray-500">{rec.sourcePlatform}</td>
                    <td className="p-3.5 text-gray-800 truncate max-w-44" title={rec.position}>{rec.position}</td>
                    <td className="p-3.5 text-gray-400 truncate max-w-44" title={rec.taskName}>{rec.taskName}</td>
                    <td className="p-3.5 font-mono text-gray-400 text-[10px]">{rec.resumeUpdateTime}</td>
                    <td className="p-3.5 font-mono text-gray-400 text-[10px]">{rec.syncTime}</td>
                    {/* Status types: 待同步, 同步中, 同步成功, 同步失败, 数据缺失, 疑似重复, 已生成候选人档案 */}
                    <td className="p-3.5 text-center">
                      <span className={`inline-block px-2.5 py-1 rounded-full text-[10px] font-bold ${
                        rec.syncStatus === '同步成功' ? 'bg-emerald-50 text-emerald-800' :
                        rec.syncStatus === '疑似重复' ? 'bg-amber-50 text-amber-800' :
                        rec.syncStatus === '同步失败' ? 'bg-rose-50 text-rose-800' :
                        'bg-gray-100 text-gray-500'
                      }`}>
                        {rec.syncStatus}
                      </span>
                    </td>
                    <td className="p-3.5 text-center">
                      <span className={`inline-block px-2.5 py-1 rounded-full text-[10px] font-bold ${
                        rec.parseStatus === '解析成功' ? 'bg-emerald-50 text-emerald-800' :
                        rec.parseStatus === '解析中' ? 'bg-blue-50 text-blue-800 animate-pulse' :
                        rec.parseStatus === '解析失败' ? 'bg-rose-50 text-rose-800' :
                        'bg-gray-100 text-gray-500'
                      }`}>
                        {rec.parseStatus}
                      </span>
                    </td>
                    <td className="p-3.5 text-center">
                      <span className={`inline-block px-2.5 py-1 rounded-full text-[10px] font-bold ${
                        rec.dedupStatus === '低重复' ? 'bg-emerald-50 text-emerald-800' :
                        rec.dedupStatus === '疑似重复' ? 'bg-rose-100/60 text-rose-800' :
                        'bg-gray-100 text-gray-500'
                      }`}>
                        {rec.dedupStatus}
                      </span>
                    </td>
                    <td className="p-3.5 text-center">
                      <span className={`inline-block px-2.5 py-1 rounded-full text-[10px] font-bold ${
                        rec.aiStatus === '已生成候选人档案' ? 'bg-emerald-50 text-emerald-800' :
                        rec.aiStatus === '解析中' ? 'bg-blue-50 text-blue-800' :
                        rec.aiStatus === '已挂起待确认' ? 'bg-amber-50 text-amber-800' :
                        rec.aiStatus === '数据缺失' ? 'bg-rose-50 text-rose-800' :
                        'bg-gray-100 text-gray-500'
                      }`}>
                        {rec.aiStatus}
                      </span>
                    </td>
                    <td className="p-3.5 text-right space-x-1 whitespace-nowrap">
                      <button
                        onClick={() => handleViewResume(rec.candidateName)}
                        className="text-[10.5px] text-gray-500 hover:text-black hover:bg-gray-100 px-2 py-1 rounded-lg font-bold cursor-pointer"
                      >
                        查看简历
                      </button>
                      {rec.syncStatus === '同步失败' && (
                        <button
                          onClick={() => handleShowFailReason(rec.failReason)}
                          className="text-[10.5px] text-rose-600 hover:bg-rose-50 px-2 py-1 rounded-lg font-bold cursor-pointer"
                        >
                          查看失败原因
                        </button>
                      )}
                      {rec.syncStatus === '同步失败' && (
                        <button
                          onClick={() => handleRetrySync(rec.id, rec.candidateName)}
                          className="text-[10.5px] text-blue-600 hover:bg-blue-50 px-2 py-1 rounded-lg font-bold cursor-pointer"
                        >
                          重新同步
                        </button>
                      )}
                      {rec.parseStatus === '解析失败' && (
                        <button
                          onClick={() => handleRetryParse(rec.id, rec.candidateName)}
                          className="text-[10.5px] text-blue-600 hover:bg-blue-50 px-2 py-1 rounded-lg font-bold cursor-pointer"
                        >
                          重新解析
                        </button>
                      )}
                      {rec.syncStatus === '疑似重复' && (
                        <button
                          onClick={() => handleResolveDuplicate(rec.id, rec.candidateName)}
                          className="text-[10.5px] text-amber-600 hover:bg-amber-50 px-2 py-1 rounded-lg font-bold cursor-pointer"
                        >
                          处理重复
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
                {filteredRecords.length === 0 && (
                  <tr>
                    <td colSpan={11} className="p-12 text-center text-gray-400 font-bold text-xs space-y-2">
                      <Database className="h-8 w-8 text-gray-200 mx-auto" />
                      <p>未查询到匹配该筛选维度的云猎同步记录</p>
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>

        </div>

        {/* Footer Actions */}
        <div className="px-6 py-4.5 border-t border-gray-150 bg-gray-50/50 flex justify-end space-x-2.5">
          <button
            onClick={onClose}
            className="px-5 py-2.5 bg-neutral-950 hover:bg-black text-white rounded-xl text-xs font-bold cursor-pointer shadow-3xs"
          >
            确定
          </button>
        </div>

      </div>
    </div>
  );
}
