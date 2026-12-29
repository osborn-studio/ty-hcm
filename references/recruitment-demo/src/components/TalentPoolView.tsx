/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useState, useEffect, useMemo } from 'react';
import {
  Folder,
  Search,
  Sparkles,
  ChevronRight,
  Filter,
  UserCheck,
  Tag,
  CheckCircle2,
  RefreshCw,
  FolderOpen,
  ArrowUpRight,
  Sliders,
  RotateCcw,
  User,
  Info,
  Layers,
  Sparkle,
  SlidersHorizontal,
  FolderHeart,
  ArrowDownAZ,
  X,
  Video,
  BriefcaseBusiness,
  Bell
} from 'lucide-react';
import { Candidate, JobPosition } from '../types';
import { advanceCandidatesToInterview, withdrawCandidatesLastProgress } from './ai-interview/batch-interview-utils';
import { expandRecruitingStagesForRuntime } from './ai-interview/recruiting-flow-template-utils';

function normalizePositionTitle(value: string) { return (value || '').replace(/[（(].*$/, '').trim(); }

interface TalentPoolViewProps {
  candidates: Candidate[];
  positions: JobPosition[];
  onSelectCandidate: (cand: Candidate, context?: any) => void;
  onUpdateCandidate?: (candidate: Candidate) => void;
  onSetCandidates?: React.Dispatch<React.SetStateAction<Candidate[]>>;
  lang?: 'zh' | 'en';
  savedFilterState?: any;
  onSaveFilterState?: (state: any) => void;
  onKeywordsChange?: (keywords: string[]) => void;
  onAddPosition?: (pos: JobPosition) => void;
  onOpenNotifications?: () => void;
  unreadNotificationCount?: number;
}

export default function TalentPoolView({
  candidates,
  positions = [],
  onSelectCandidate,
  onUpdateCandidate,
  onSetCandidates,
  lang = 'zh',
  savedFilterState,
  onSaveFilterState,
  onKeywordsChange,
  onAddPosition,
  onOpenNotifications,
  unreadNotificationCount = 0
}: TalentPoolViewProps) {

  // 1. Initial State Restoration
  const initial = savedFilterState || {};

  // Folder Navigation State
  const [activeFolderId, setActiveFolderId] = useState<string>(initial.activeFolderId || 'all');

  // Interactive Panel Collapsing States
  const [showBasicFilters, setShowBasicFilters] = useState<boolean>(
    initial.showBasicFilters !== undefined ? initial.showBasicFilters : true
  );
  const [showMoreFilters, setShowMoreFilters] = useState<boolean>(initial.showMoreFilters || false);
  const [filterWorkspaceExpanded, setFilterWorkspaceExpanded] = useState<boolean>(
    initial.filterWorkspaceExpanded !== undefined
      ? initial.filterWorkspaceExpanded
      : (typeof window === 'undefined' ? true : window.innerWidth >= 1280)
  );

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const handleResponsiveCollapse = () => {
      if (window.innerWidth < 1180) setFilterWorkspaceExpanded(false);
    };
    handleResponsiveCollapse();
    window.addEventListener('resize', handleResponsiveCollapse);
    return () => window.removeEventListener('resize', handleResponsiveCollapse);
  }, []);

  // Advanced Keyword Indexing Search
  const [keywordsQuery, setKeywordsQuery] = useState<string>(initial.keywordsQuery || '');
  const [keywordsMatchMode, setKeywordsMatchMode] = useState<'AND' | 'OR'>(initial.keywordsMatchMode || 'OR');

  // Basic Filter States (Multi-select arrays & single selects)
  const [channelFilter, setChannelFilter] = useState<string[]>(initial.channelFilter || []);
  const [jobSeekingStatusFilter, setJobSeekingStatusFilter] = useState<string[]>(initial.jobSeekingStatusFilter || []);
  const [recentActivityFilter, setRecentActivityFilter] = useState<string>(initial.recentActivityFilter || 'all');
  const [expectedCityFilter, setExpectedCityFilter] = useState<string[]>(initial.expectedCityFilter || []);
  const [currentCityFilter, setCurrentCityFilter] = useState<string[]>(initial.currentCityFilter || []);
  const [experienceFilter, setExperienceFilter] = useState<string[]>(initial.experienceFilter || []);
  const [positionQuery, setPositionQuery] = useState<string>(initial.positionQuery || '');
  const [recentUpdateFilter, setRecentUpdateFilter] = useState<string>(initial.recentUpdateFilter || 'all');

  // Advanced Filters
  const [lastCompanyQuery, setLastCompanyQuery] = useState<string>(initial.lastCompanyQuery || '');
  const [historyCompanyQuery, setHistoryCompanyQuery] = useState<string>(initial.historyCompanyQuery || '');
  const [positionLevelFilter, setPositionLevelFilter] = useState<string[]>(initial.positionLevelFilter || []);
  const [industryFilter, setIndustryFilter] = useState<string>(initial.industryFilter || '');
  const [managementExperienceFilter, setManagementExperienceFilter] = useState<boolean | null>(
    initial.managementExperienceFilter !== undefined ? initial.managementExperienceFilter : null
  );

  const [skillsQuery, setSkillsQuery] = useState<string>(initial.skillsQuery || '');
  const [projectQuery, setProjectQuery] = useState<string>(initial.projectQuery || '');
  const [certificatesQuery, setCertificatesQuery] = useState<string>(initial.certificatesQuery || '');
  const [languageQuery, setLanguageQuery] = useState<string>(initial.languageQuery || '');

  const [salaryMin, setSalaryMin] = useState<number | ''>(initial.salaryMin || '');
  const [salaryMax, setSalaryMax] = useState<number | ''>(initial.salaryMax || '');
  const [availabilityFilter, setAvailabilityFilter] = useState<string[]>(initial.availabilityFilter || []);
  const [jobTypeFilter, setJobTypeFilter] = useState<string[]>(initial.jobTypeFilter || []);

  // Talent Pool Management specific states
  const [statusFilter, setStatusFilter] = useState<string[]>(initial.statusFilter || []);
  const [dupCheckFilter, setDupCheckFilter] = useState<string[]>(initial.dupCheckFilter || []);
  const [isContactedFilter, setIsContactedFilter] = useState<boolean | null>(
    initial.isContactedFilter !== undefined ? initial.isContactedFilter : null
  );
  const [isRecommendedFilter, setIsRecommendedFilter] = useState<boolean | null>(
    initial.isRecommendedFilter !== undefined ? initial.isRecommendedFilter : null
  );
  const [hasInterviewHistoryFilter, setHasInterviewHistoryFilter] = useState<boolean | null>(
    initial.hasInterviewHistoryFilter !== undefined ? initial.hasInterviewHistoryFilter : null
  );

  // Additional BOSS-platform-inspired advanced filters
  const [ageFilter, setAgeFilter] = useState<string[]>(initial.ageFilter || []);
  const [genderFilter, setGenderFilter] = useState<string | null>(
    initial.genderFilter !== undefined ? initial.genderFilter : null
  );
  const [degreeFilter, setDegreeFilter] = useState<string[]>(initial.degreeFilter || []);
  const [schoolTagFilter, setSchoolTagFilter] = useState<string[]>(initial.schoolTagFilter || []);

  // AI Smart search intent & Alignment states
  const [aiSearchIntent, setAiSearchIntent] = useState<string>(initial.aiSearchIntent || '');
  const [activeQuickTag, setActiveQuickTag] = useState<string | null>(initial.activeQuickTag || null);
  const [selectedJobId, setSelectedJobId] = useState<string>(initial.selectedJobId || '');
  const [alignedJobTitle, setAlignedJobTitle] = useState<string>(initial.alignedJobTitle || '');
  const [isEvaluating, setIsEvaluating] = useState<boolean>(false);
  const [isAISorted, setIsAISorted] = useState<boolean>(false);
  const [hasEvaluated, setHasEvaluated] = useState<boolean>(initial.hasEvaluated || false);
  const [dynamicEvaluations, setDynamicEvaluations] = useState<Record<string, { score: number; conclusion: string }>>(
    initial.dynamicEvaluations || {}
  );

  // 人才库保留人工筛选与 AI 人才检索；该功能与岗位流程中的 AI 面试相互独立。
  const [talentMode, setTalentMode] = useState<'manual' | 'ai'>('manual');
  const [showAiFilterPanel, setShowAiFilterPanel] = useState<boolean>(true);
  const [aiAutomationPositionId, setAiAutomationPositionId] = useState<string>('');
  const [aiAutomationJd, setAiAutomationJd] = useState<string>('');
  const [aiAutomationProgress, setAiAutomationProgress] = useState<number>(0);
  const [aiAutomationStatus, setAiAutomationStatus] = useState<'idle' | 'analyzing' | 'screening' | 'completed' | 'error'>('idle');
  const [aiAutomationMessage, setAiAutomationMessage] = useState<string>('');
  const [aiAutomationResult, setAiAutomationResult] = useState<null | {
    positionTitle: string;
    matchedIds: string[];
    criteria: string[];
    createdPosition: boolean;
    matches: Array<{ id: string; name: string; score: number; reason: string }>;
  }>(null);

  // Parse keywords list for highlight indexing & notify parent
  const keywordsList = useMemo(() => {
    if (!keywordsQuery.trim()) return [];
    return keywordsQuery
      .split(/[\s,，]+/)
      .map(kw => kw.trim())
      .filter(kw => kw.length > 0);
  }, [keywordsQuery]);

  useEffect(() => {
    if (onKeywordsChange) {
      onKeywordsChange(keywordsList);
    }
  }, [keywordsList, onKeywordsChange]);

  // Persist State to parent whenever ANY filter changes
  useEffect(() => {
    if (onSaveFilterState) {
      onSaveFilterState({
        activeFolderId,
        showBasicFilters,
        showMoreFilters,
        filterWorkspaceExpanded,
        keywordsQuery,
        keywordsMatchMode,
        channelFilter,
        jobSeekingStatusFilter,
        recentActivityFilter,
        expectedCityFilter,
        currentCityFilter,
        experienceFilter,
        positionQuery,
        recentUpdateFilter,
        lastCompanyQuery,
        historyCompanyQuery,
        positionLevelFilter,
        industryFilter,
        managementExperienceFilter,
        skillsQuery,
        projectQuery,
        certificatesQuery,
        languageQuery,
        salaryMin,
        salaryMax,
        availabilityFilter,
        jobTypeFilter,
        statusFilter,
        dupCheckFilter,
        isContactedFilter,
        isRecommendedFilter,
        hasInterviewHistoryFilter,
        ageFilter,
        genderFilter,
        degreeFilter,
        schoolTagFilter,
        aiSearchIntent,
        activeQuickTag,
        selectedJobId,
        alignedJobTitle,
        hasEvaluated,
        dynamicEvaluations
      });
    }
  }, [
    activeFolderId,
    showBasicFilters,
    showMoreFilters,
    filterWorkspaceExpanded,
    keywordsQuery,
    keywordsMatchMode,
    channelFilter,
    jobSeekingStatusFilter,
    recentActivityFilter,
    expectedCityFilter,
    currentCityFilter,
    experienceFilter,
    positionQuery,
    recentUpdateFilter,
    lastCompanyQuery,
    historyCompanyQuery,
    positionLevelFilter,
    industryFilter,
    managementExperienceFilter,
    skillsQuery,
    projectQuery,
    certificatesQuery,
    languageQuery,
    salaryMin,
    salaryMax,
    availabilityFilter,
    jobTypeFilter,
    statusFilter,
    dupCheckFilter,
    isContactedFilter,
    isRecommendedFilter,
    hasInterviewHistoryFilter,
    ageFilter,
    genderFilter,
    degreeFilter,
    schoolTagFilter,
    aiSearchIntent,
    activeQuickTag,
    selectedJobId,
    alignedJobTitle,
    hasEvaluated,
    dynamicEvaluations,
    onSaveFilterState
  ]);

  // Collapsed & Custom folder states
  const [isCategoryCollapsed, setIsCategoryCollapsed] = useState<boolean>(true);
  const [isAddingFolder, setIsAddingFolder] = useState<boolean>(false);
  const [newFolderName, setNewFolderName] = useState<string>('');

  // Import/Create Job modal states
  const [showImportModal, setShowImportModal] = useState<boolean>(false);
  const [importTargetJobId, setImportTargetJobId] = useState<string>('');
  const [newImportJobTitle, setNewImportJobTitle] = useState<string>('');
  const [isCreatingNewJob, setIsCreatingNewJob] = useState<boolean>(false);
  const [importSelectedIds, setImportSelectedIds] = useState<string[]>([]);
  const [associatedPositionsCandidate, setAssociatedPositionsCandidate] = useState<Candidate | null>(null);

  // Helper to dynamically compile associated positions for a candidate
  const getCandidateRelations = (cand: Candidate) => {
    if (cand.positionRelations && cand.positionRelations.length > 0) {
      return cand.positionRelations;
    }
    const relations = [];
    const primaryPos = positions.find(p => p.title === cand.position || p.id === cand.position);
    relations.push({
      positionId: primaryPos?.id || 'pos_default',
      positionTitle: cand.position || '核心技术研发岗',
      department: primaryPos?.department || '研发中心',
      location: primaryPos?.location || cand.city || '北京/总部',
      aiScore: cand.matchScore || 75,
      matchRate: cand.matchScore || 75,
      stageStatus: cand.status === 'resume_review' ? '待筛选' : cand.status === 'interview' ? '已约面' : cand.status === 'offer' ? 'Offer' : cand.status === 'onboarded' ? 'Offer' : '已淘汰',
      owner: '演示成员01',
      updatedTime: cand.updateTime?.split(' ')[0] || '2026-06-29'
    });

    // Seed mock data for richer display
    if (cand.name === '样例07' || cand.id === 'cand_sample10' || cand.name.includes('群')) {
      relations.push({
        positionId: 'pos_other_1',
        positionTitle: 'AI算法研究院专家',
        department: '卓越研发中心',
        location: '上海',
        aiScore: 76,
        matchRate: 76,
        stageStatus: '待考量',
        owner: '演示成员01',
        updatedTime: '2026-06-29'
      });
      relations.push({
        positionId: 'pos_other_2',
        positionTitle: '资深前端开发工程师',
        department: 'HR SaaS终端研发中心',
        location: '上海',
        aiScore: 88,
        matchRate: 85,
        stageStatus: '推荐面试',
        owner: '演示成员03',
        updatedTime: '2026-06-28'
      });
    } else if (cand.id === 'cand_sample01' || cand.name === '样例01') {
      relations.push({
        positionId: 'pos_other_3',
        positionTitle: '高级产品经理 (千万级日活方向)',
        department: 'HR SaaS产品中心',
        location: '北京',
        aiScore: 82,
        matchRate: 82,
        stageStatus: '待筛选',
        owner: '演示成员02',
        updatedTime: '2026-06-29'
      });
      relations.push({
        positionId: 'pos_other_4',
        positionTitle: '技术负责人 (架构方向)',
        department: '核心架构演进部',
        location: '北京',
        aiScore: 88,
        matchRate: 88,
        stageStatus: '推荐面试',
        owner: '演示成员01',
        updatedTime: '2026-06-28'
      });
    } else if (cand.name.includes('张') || cand.name.includes('李') || cand.name.includes('赵')) {
      // Add a second relation
      relations.push({
        positionId: 'pos_other_5',
        positionTitle: '资深大数据架构师',
        department: '架构演进小组',
        location: '北京/总部',
        aiScore: Math.floor(Math.random() * 20) + 70,
        matchRate: Math.floor(Math.random() * 20) + 70,
        stageStatus: '待初筛',
        owner: '演示成员01',
        updatedTime: '2026-06-27'
      });
    }

    return relations;
  };

  const [customFolders, setCustomFolders] = useState<any[]>(() => {
    const saved = localStorage.getItem('talent_pool_folders');
    if (saved) {
      try {
        return JSON.parse(saved);
      } catch (e) {}
    }
    return [
      { id: 'all', name: '全部人才备存库', isSystem: true },
      { id: 'high_match', name: 'AI 高匹配核心人才', isSystem: true },
      { id: 'expert', name: '大厂架构专家储备', isSystem: true },
      { id: 'tech', name: '技术攻坚组 (Java/Go)', isSystem: true },
      { id: 'pm', name: 'C端产品增长经理', isSystem: true }
    ];
  });

  // Save customFolders to localStorage whenever changed
  useEffect(() => {
    localStorage.setItem('talent_pool_folders', JSON.stringify(customFolders));
  }, [customFolders]);

  // Folder definitions computed dynamically
  const folders = useMemo(() => {
    return customFolders.map(f => {
      let count = 0;
      if (f.id === 'all') {
        count = candidates.length + 850;
      } else if (f.id === 'tech') {
        count = candidates.filter(c => c.talentPoolFolderId === 'tech' || (!c.talentPoolFolderId && (c.position.includes('开发') || c.position.includes('后端')))).length + 320;
      } else if (f.id === 'pm') {
        count = candidates.filter(c => c.talentPoolFolderId === 'pm' || (!c.talentPoolFolderId && c.position.includes('产品'))).length + 140;
      } else if (f.id === 'expert') {
        count = candidates.filter(c => c.talentPoolFolderId === 'expert' || (!c.talentPoolFolderId && (c.position.includes('专家') || c.matchScore >= 90))).length + 85;
      } else if (f.id === 'high_match') {
        count = candidates.filter(c => c.talentPoolFolderId === 'high_match' || (!c.talentPoolFolderId && c.matchScore >= 80)).length + 54;
      } else {
        const q = (f.name || '').toLowerCase();
        count = candidates.filter(c =>
          c.talentPoolFolderId === f.id ||
          (!c.talentPoolFolderId && (
            c.position.toLowerCase().includes(q) ||
            c.skills.some(s => s.toLowerCase().includes(q))
          ))
        ).length;
      }
      return { ...f, count };
    });
  }, [customFolders, candidates]);

  const handleAddFolder = () => {
    if (!newFolderName.trim()) return;
    const newId = 'folder_' + Date.now();
    setCustomFolders(prev => [...prev, { id: newId, name: newFolderName.trim(), isSystem: false }]);
    setNewFolderName('');
    setIsAddingFolder(false);
  };

  const handleDeleteFolder = (idToDelete: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (confirm('确认删除该人才库分组吗？删除后此人才库不影响原始人才储备。')) {
      setCustomFolders(prev => prev.filter(f => f.id !== idToDelete));
      if (activeFolderId === idToDelete) {
        setActiveFolderId('all');
      }
    }
  };

  // AI Intent Handlers
  const [selectedPoolCandidateIds, setSelectedPoolCandidateIds] = useState<string[]>([]);
  const [showBatchScoreModal, setShowBatchScoreModal] = useState(false);
  const [showBatchClassifyModal, setShowBatchClassifyModal] = useState(false);
  const [showBatchInterviewModal, setShowBatchInterviewModal] = useState(false);
  const [batchTargetJobId, setBatchTargetJobId] = useState<string>('');
  const [selectedClassifyFolder, setSelectedClassifyFolder] = useState(positions[0]?.title || '高级算法工程师 (北京)');

  const openBatchInterview = () => {
    const selectedJob = positions.find((position) => position.id === selectedJobId);
    if (selectedJob) {
      setBatchTargetJobId(selectedJob.id);
    } else {
      const selectedCandidates = candidates.filter((candidate) => selectedPoolCandidateIds.includes(candidate.id));
      const boundIds = Array.from(new Set(selectedCandidates.map((candidate) => positions.find((position) => position.title === candidate.position)?.id).filter(Boolean) as string[]));
      setBatchTargetJobId(boundIds.length === 1 ? boundIds[0] : '');
    }
    setShowBatchInterviewModal(true);
  };

  const confirmBatchInterview = () => {
    const targetPosition = positions.find((position) => position.id === batchTargetJobId);
    if (!targetPosition) {
      alert('请先选择要绑定并推进的招聘岗位。人才库中的候选人必须先绑定岗位，系统才知道使用哪一套招聘流程。');
      return;
    }
    const selectedCandidates = candidates.filter((candidate) => selectedPoolCandidateIds.includes(candidate.id));
    if (!selectedCandidates.length) return;
    const result = advanceCandidatesToInterview(selectedCandidates, targetPosition, selectedJobId ? '人才库岗位筛选' : '企业人才库');
    if (onSetCandidates) {
      const updates = new Map(result.updatedCandidates.map((candidate) => [candidate.id, candidate]));
      onSetCandidates((previous) => previous.map((candidate) => updates.get(candidate.id) || candidate));
    } else if (onUpdateCandidate) {
      result.updatedCandidates.forEach(onUpdateCandidate);
    }
    alert(`已将 ${result.updatedCandidates.length} 位候选人绑定岗位【${targetPosition.title}】并统一推进到【${result.targetStage}】。每位候选人保留独立面试链接，可在“AI面试 → 面试流程”继续操作或撤回。`);
    setShowBatchInterviewModal(false);
    setSelectedPoolCandidateIds([]);
  };

  const withdrawBatchInterview = () => {
    const selectedCandidates = candidates.filter((candidate) => selectedPoolCandidateIds.includes(candidate.id));
    if (!selectedCandidates.length) return;
    const result = withdrawCandidatesLastProgress(selectedCandidates);
    const updates = new Map(result.updatedCandidates.map((candidate) => [candidate.id, candidate]));
    if (onSetCandidates) onSetCandidates((previous) => previous.map((candidate) => updates.get(candidate.id) || candidate));
    else if (onUpdateCandidate) result.updatedCandidates.forEach(onUpdateCandidate);
    alert(result.withdrawn ? `已撤回 ${result.withdrawn} 位候选人的最近一次推进。` : '所选候选人暂无可撤回的推进记录。');
    setSelectedPoolCandidateIds([]);
  };


  const handleIntentInput = (val: string) => {
    setAiSearchIntent(val);
    setActiveQuickTag(null);
  };

  const handleQuickTagClick = (tag: string) => {
    if (activeQuickTag === tag) {
      setActiveQuickTag(null);
      setAiSearchIntent('');
    } else {
      setActiveQuickTag(tag);
      switch (tag) {
        case '高并发专家':
          setAiSearchIntent('5年以上资深高并发分布式研发，且有高吞吐实战亮点');
          break;
        case '出海业务能手':
          setAiSearchIntent('具备出海、跨境或海外项目背景，英语口语流利的复合英才');
          break;
        case '大厂架构师':
          setAiSearchIntent('知名头部大厂背景，主导过大型中台或微服务架构重构专家');
          break;
        case '极客精神':
          setAiSearchIntent('热衷开源建设、工程效能提升，精通Vite、React底座搭建');
          break;
        default:
          setAiSearchIntent('');
      }
    }
  };

  // One-click AI evaluation pipeline
  const handleOneClickAIEvaluate = () => {
    if (!selectedJobId) return;
    const targetJob = positions.find(p => p.id === selectedJobId);
    if (!targetJob) return;

    setIsEvaluating(true);
    setHasEvaluated(false);
    setIsAISorted(false);

    setTimeout(() => {
      const evals: Record<string, { score: number; conclusion: string }> = {};
      const title = targetJob.title;

      candidates.forEach(cand => {
        const isBackendJob = title.includes('后端') || title.includes('Java') || title.includes('Go');
        const isFrontendJob = title.includes('前端') || title.includes('Web') || title.includes('React');
        const isPmJob = title.includes('产品') || title.includes('PM') || title.includes('运营');

        const isCandBackend = cand.position.includes('后端') || cand.position.includes('Java') || cand.position.includes('Go');
        const isCandFrontend = cand.position.includes('前端') || cand.position.includes('Web') || cand.position.includes('React');
        const isCandPm = cand.position.includes('产品') || cand.position.includes('经理');

        let baseScore = cand.matchScore || 75;
        if ((isBackendJob && isCandBackend) || (isFrontendJob && isCandFrontend) || (isPmJob && isCandPm)) {
          baseScore = Math.min(96, baseScore + 6);
        } else {
          baseScore = Math.max(38, baseScore - 22);
        }

        const hash = cand.name.charCodeAt(0) % 5;
        baseScore = Math.min(100, Math.max(0, baseScore + hash - 2));

        const conclusion = baseScore >= 85 ? '强烈推荐' : (baseScore >= 75 ? '推荐面试' : (baseScore >= 60 ? '待人工确认' : '不推荐'));

        evals[cand.id] = {
          score: baseScore,
          conclusion
        };
      });

      setDynamicEvaluations(evals);
      setAlignedJobTitle(title);
      setIsEvaluating(false);
      setHasEvaluated(true);
    }, 1000);
  };

  // Reset all filters
  const handleClearAllFilters = () => {
    setActiveFolderId('all');
    setKeywordsQuery('');
    setKeywordsMatchMode('OR');
    setChannelFilter([]);
    setJobSeekingStatusFilter([]);
    setRecentActivityFilter('all');
    setExpectedCityFilter([]);
    setCurrentCityFilter([]);
    setExperienceFilter([]);
    setPositionQuery('');
    setRecentUpdateFilter('all');

    setLastCompanyQuery('');
    setHistoryCompanyQuery('');
    setPositionLevelFilter([]);
    setIndustryFilter('');
    setManagementExperienceFilter(null);
    setSkillsQuery('');
    setProjectQuery('');
    setCertificatesQuery('');
    setLanguageQuery('');
    setSalaryMin('');
    setSalaryMax('');
    setAvailabilityFilter([]);
    setJobTypeFilter([]);

    setStatusFilter([]);
    setDupCheckFilter([]);
    setIsContactedFilter(null);
    setIsRecommendedFilter(null);
    setHasInterviewHistoryFilter(null);

    // New filters
    setAgeFilter([]);
    setGenderFilter(null);
    setDegreeFilter([]);
    setSchoolTagFilter([]);

    setAiSearchIntent('');
    setActiveQuickTag(null);
    setHasEvaluated(false);
    setDynamicEvaluations({});
    setSelectedJobId('');
    setAlignedJobTitle('');
  };

  // Filter conditions counters
  const activeBasicFilterCount = useMemo(() => {
    let count = 0;
    if (channelFilter.length > 0) count++;
    if (jobSeekingStatusFilter.length > 0) count++;
    if (recentActivityFilter !== 'all') count++;
    if (expectedCityFilter.length > 0) count++;
    if (currentCityFilter.length > 0) count++;
    if (experienceFilter.length > 0) count++;
    if (positionQuery !== '') count++;
    if (recentUpdateFilter !== 'all') count++;
    return count;
  }, [channelFilter, jobSeekingStatusFilter, recentActivityFilter, expectedCityFilter, currentCityFilter, experienceFilter, positionQuery, recentUpdateFilter]);

  const activeAdvancedFilterCount = useMemo(() => {
    let count = 0;
    if (lastCompanyQuery !== '') count++;
    if (historyCompanyQuery !== '') count++;
    if (positionLevelFilter.length > 0) count++;
    if (industryFilter !== '') count++;
    if (managementExperienceFilter !== null) count++;
    if (skillsQuery !== '') count++;
    if (projectQuery !== '') count++;
    if (certificatesQuery !== '') count++;
    if (languageQuery !== '') count++;
    if (salaryMin !== '' || salaryMax !== '') count++;
    if (availabilityFilter.length > 0) count++;
    if (statusFilter.length > 0) count++;
    if (dupCheckFilter.length > 0) count++;
    if (isContactedFilter !== null) count++;
    if (isRecommendedFilter !== null) count++;
    if (hasInterviewHistoryFilter !== null) count++;

    // Additional filters count
    if (ageFilter.length > 0) count++;
    if (genderFilter !== null) count++;
    if (degreeFilter.length > 0) count++;
    if (schoolTagFilter.length > 0) count++;
    return count;
  }, [
    lastCompanyQuery, historyCompanyQuery, positionLevelFilter, industryFilter,
    managementExperienceFilter, skillsQuery, projectQuery, certificatesQuery,
    languageQuery, salaryMin, salaryMax, availabilityFilter, statusFilter,
    dupCheckFilter, isContactedFilter, isRecommendedFilter, hasInterviewHistoryFilter,
    ageFilter, genderFilter, degreeFilter, schoolTagFilter
  ]);

  // Retrieve selected filters list for tag-rendering
  const selectedFilterTags = useMemo(() => {
    const tags: { category: string; label: string; onClear: () => void }[] = [];

    channelFilter.forEach(v => tags.push({ category: '渠道', label: v, onClear: () => setChannelFilter(prev => prev.filter(x => x !== v)) }));
    jobSeekingStatusFilter.forEach(v => tags.push({ category: '求职状态', label: v, onClear: () => setJobSeekingStatusFilter(prev => prev.filter(x => x !== v)) }));
    if (recentActivityFilter !== 'all') {
      const labelMap: Record<string, string> = { today: '今天在线', '3days': '3天内活跃', '1week': '1周内活跃', '1month': '1个月内活跃' };
      tags.push({ category: '活跃时间', label: labelMap[recentActivityFilter] || recentActivityFilter, onClear: () => setRecentActivityFilter('all') });
    }
    expectedCityFilter.forEach(v => tags.push({ category: '期望城市', label: v, onClear: () => setExpectedCityFilter(prev => prev.filter(x => x !== v)) }));
    currentCityFilter.forEach(v => tags.push({ category: '现居城市', label: v, onClear: () => setCurrentCityFilter(prev => prev.filter(x => x !== v)) }));
    experienceFilter.forEach(v => {
      const labelMap: Record<string, string> = { 'less-1': '1年以下', '1-3': '1-3年', '3-5': '3-5年', '5+': '5年以上' };
      tags.push({ category: '工作年限', label: labelMap[v] || v, onClear: () => setExperienceFilter(prev => prev.filter(x => x !== v)) });
    });
    if (positionQuery) tags.push({ category: '期望岗位', label: positionQuery, onClear: () => setPositionQuery('') });
    if (recentUpdateFilter !== 'all') {
      const labelMap: Record<string, string> = { today: '今天更新', '3days': '3天内更新', '1week': '1周内更新', '1month': '1个月内更新' };
      tags.push({ category: '更新时间', label: labelMap[recentUpdateFilter] || recentUpdateFilter, onClear: () => setRecentUpdateFilter('all') });
    }
    if (lastCompanyQuery) tags.push({ category: '最近雇主', label: lastCompanyQuery, onClear: () => setLastCompanyQuery('') });
    if (historyCompanyQuery) tags.push({ category: '曾就职', label: historyCompanyQuery, onClear: () => setHistoryCompanyQuery('') });
    positionLevelFilter.forEach(v => {
      const labelMap: Record<string, string> = { middle: '中级骨干', senior: '资深专家', director: '管理总监' };
      tags.push({ category: '目标职级', label: labelMap[v] || v, onClear: () => setPositionLevelFilter(prev => prev.filter(x => x !== v)) });
    });
    if (industryFilter) tags.push({ category: '行业', label: industryFilter, onClear: () => setIndustryFilter('') });
    if (managementExperienceFilter !== null) {
      tags.push({ category: '管理经验', label: managementExperienceFilter ? '有经验' : '无经验', onClear: () => setManagementExperienceFilter(null) });
    }
    if (skillsQuery) tags.push({ category: '技能专长', label: skillsQuery, onClear: () => setSkillsQuery('') });
    if (projectQuery) tags.push({ category: '项目经历', label: projectQuery, onClear: () => setProjectQuery('') });
    if (certificatesQuery) tags.push({ category: '荣誉证书', label: certificatesQuery, onClear: () => setCertificatesQuery('') });
    if (languageQuery) tags.push({ category: '外语能力', label: languageQuery, onClear: () => setLanguageQuery('') });
    if (salaryMin !== '' || salaryMax !== '') {
      tags.push({ category: '薪资', label: `${salaryMin || 0}k - ${salaryMax || '不限'}k`, onClear: () => { setSalaryMin(''); setSalaryMax(''); } });
    }
    availabilityFilter.forEach(v => tags.push({ category: '到岗时间', label: v, onClear: () => setAvailabilityFilter(prev => prev.filter(x => x !== v)) }));
    statusFilter.forEach(v => {
      const labelMap: Record<string, string> = { active: '激活状态', archived: '沉淀归档' };
      tags.push({ category: '归档状态', label: labelMap[v] || v, onClear: () => setStatusFilter(prev => prev.filter(x => x !== v)) });
    });
    dupCheckFilter.forEach(v => {
      const labelMap: Record<string, string> = { clean: '安全无重复', suspected: '疑似重复', duplicate: '已合并去重' };
      tags.push({ category: '排重状态', label: labelMap[v] || v, onClear: () => setDupCheckFilter(prev => prev.filter(x => x !== v)) });
    });
    if (isContactedFilter !== null) {
      tags.push({ category: '建联状态', label: isContactedFilter ? '已建联' : '未沟通', onClear: () => setIsContactedFilter(null) });
    }
    if (isRecommendedFilter !== null) {
      tags.push({ category: '推荐就职', label: isRecommendedFilter ? '已推荐' : '未推荐', onClear: () => setIsRecommendedFilter(null) });
    }
    if (hasInterviewHistoryFilter !== null) {
      tags.push({ category: '历史面试', label: hasInterviewHistoryFilter ? '有面试记录' : '无面试记录', onClear: () => setHasInterviewHistoryFilter(null) });
    }
    ageFilter.forEach(v => {
      const labelMap: Record<string, string> = { 'lt-25': '25岁以下', '25-30': '25-30岁', '30-35': '30-35岁', 'gt-35': '35岁以上' };
      tags.push({ category: '年龄', label: labelMap[v] || v, onClear: () => setAgeFilter(prev => prev.filter(x => x !== v)) });
    });
    if (genderFilter !== null) {
      tags.push({ category: '性别', label: genderFilter === 'male' ? '男' : '女', onClear: () => setGenderFilter(null) });
    }
    degreeFilter.forEach(v => tags.push({ category: '学历', label: v, onClear: () => setDegreeFilter(prev => prev.filter(x => x !== v)) }));
    schoolTagFilter.forEach(v => tags.push({ category: '院校标签', label: v, onClear: () => setSchoolTagFilter(prev => prev.filter(x => x !== v)) }));

    return tags;
  }, [
    channelFilter, jobSeekingStatusFilter, recentActivityFilter, expectedCityFilter,
    currentCityFilter, experienceFilter, positionQuery, recentUpdateFilter,
    lastCompanyQuery, historyCompanyQuery, positionLevelFilter, industryFilter,
    managementExperienceFilter, skillsQuery, projectQuery, certificatesQuery,
    languageQuery, salaryMin, salaryMax, availabilityFilter, statusFilter,
    dupCheckFilter, isContactedFilter, isRecommendedFilter, hasInterviewHistoryFilter,
    ageFilter, genderFilter, degreeFilter, schoolTagFilter
  ]);

  // Generate dynamic evaluation payload
  const generateEvaluationContext = (cand: Candidate, jobTitle: string, score: number, conclusion: string) => {
    return {
      candidateId: cand.id,
      targetJobTitle: jobTitle,
      matchScore: score,
      aiScore: score,
      conclusion: conclusion,
      riskTags: cand.aiRisks && cand.aiRisks.length > 0 ? cand.aiRisks : ['目标岗位契合度一般'],
      recommendationReasons: cand.aiHighlights && cand.aiHighlights.length > 0 ? cand.aiHighlights : [
        `候选人在其前司沉淀 ${cand.workYears || 4} 年，核心专业栈 ${cand.skills.slice(0, 3).join('/')} 技术沉淀深厚。`,
        `符合目标岗位【${jobTitle}】的工作经验要求，经历真实、背景安全良好。`
      ],
      riskWarnings: cand.aiRisks && cand.aiRisks.length > 0 ? cand.aiRisks : ['经历部分模块广度尚可，面试需细核技术底盘深度。'],
      suggestedQuestions: [
        `请简述您在前任雇主期间遇到的最具工程化挑战的项目难点，以及在此目标岗位【${jobTitle}】下如何复用该经验？`,
        `针对您熟练的 ${cand.skills?.[0] || '核心技术'}，请谈谈如何在大规模分布式应用中预防高并发吞吐瓶颈？`
      ],
      generatedAt: new Date().toLocaleDateString() + ' ' + new Date().toLocaleTimeString(),
      modelVersion: '本地模拟评分'
    };
  };

  const handleSelectCandidate = (cand: Candidate, viewOption?: 'ai') => {
    if (hasEvaluated && alignedJobTitle) {
      const dynamicEval = dynamicEvaluations[cand.id];
      if (dynamicEval) {
        const evalContext = generateEvaluationContext(cand, alignedJobTitle, dynamicEval.score, dynamicEval.conclusion);
        onSelectCandidate(cand, {
          view: viewOption || null,
          evaluation: evalContext
        });
        return;
      }
    }
    onSelectCandidate(cand);
  };

  // Core Filtering Pipeline
  const filteredPool = useMemo(() => {
    return candidates.filter(cand => {

      // 1. Folder constraint
      if (activeFolderId !== 'all') {
        if (cand.talentPoolFolderId) {
          if (cand.talentPoolFolderId !== activeFolderId) {
            return false;
          }
        } else {
          // Fallback to dynamic implicit matching rules
          if (activeFolderId === 'tech' && !(cand.position.includes('开发') || cand.position.includes('后端'))) return false;
          if (activeFolderId === 'pm' && !cand.position.includes('产品')) return false;
          if (activeFolderId === 'expert' && !(cand.position.includes('专家') || cand.matchScore >= 90)) return false;
          if (activeFolderId === 'high_match' && cand.matchScore < 80) return false;
          if (activeFolderId !== 'tech' && activeFolderId !== 'pm' && activeFolderId !== 'expert' && activeFolderId !== 'high_match') {
            const activeF = customFolders.find(f => f.id === activeFolderId);
            if (activeF) {
              const q = activeF.name.toLowerCase();
              const matchPosition = cand.position.toLowerCase().includes(q);
              const matchSkill = cand.skills.some(s => s.toLowerCase().includes(q));
              if (!matchPosition && !matchSkill) return false;
            }
          }
        }
      }

      const expStr = Array.isArray(cand.experience) ? cand.experience.join(' ') : (cand.experience || '');

      // 2. Keyword Indexing Search (AND / OR)
      if (keywordsList.length > 0) {
        // Collect all fields into searchable tokens
        const searchableTextChunks = [
          String(cand.name || ''),
          String(cand.phone || ''),
          String(cand.email || ''),
          String(cand.education || ''),
          String(cand.major || ''),
          String(cand.lastCompany || ''),
          String(cand.currentPosition || ''),
          Array.isArray(cand.position) ? cand.position.join(' ') : String(cand.position || ''),
          String(cand.city || ''),
          String(cand.expectedCity || ''),
          String(cand.jobSeekingStatus || ''),
          String(cand.resumeText || ''),
          String(cand.standardResumeText || ''),
          cand.skills ? cand.skills.join(' ') : '',
          cand.certificates ? cand.certificates.join(' ') : '',
          cand.languageSkills ? cand.languageSkills.join(' ') : '',
          expStr,
          String(cand.aiSummary || ''),
          cand.industryTags ? cand.industryTags.join(' ') : '',
          cand.talentTags ? cand.talentTags.join(' ') : '',
          cand.workHistory ? cand.workHistory.map(w => `${w.company} ${w.position} ${w.desc} ${w.achievements || ''}`).join(' ') : '',
          cand.projectHistory ? cand.projectHistory.map(p => `${p.name} ${p.role} ${p.desc} ${p.tech || ''}`).join(' ') : ''
        ].map(text => text.toLowerCase());

        const matchesKeyword = (kw: string) => {
          const lowerKw = kw.toLowerCase();
          return searchableTextChunks.some(chunk => chunk.includes(lowerKw));
        };

        if (keywordsMatchMode === 'AND') {
          const allMatch = keywordsList.every(kw => matchesKeyword(kw));
          if (!allMatch) return false;
        } else {
          const anyMatch = keywordsList.some(kw => matchesKeyword(kw));
          if (!anyMatch) return false;
        }
      }

      // 3. Channel Filter (Multi-select)
      if (channelFilter.length > 0) {
        if (!channelFilter.includes(cand.channel)) return false;
      }

      // 4. Job Seeking Status Filter (Multi-select)
      if (jobSeekingStatusFilter.length > 0) {
        const currentStatus = cand.jobSeekingStatus || '在职-考虑机会 (2周内到岗)';
        const matchesStatus = jobSeekingStatusFilter.some(val => currentStatus.includes(val));
        if (!matchesStatus) return false;
      }

      // 5. Recent Activity Filter
      if (recentActivityFilter !== 'all') {
        const activeAt = cand.lastActiveAt ? new Date(cand.lastActiveAt) : new Date();
        const diffDays = (Date.now() - activeAt.getTime()) / (1000 * 3600 * 24);
        if (recentActivityFilter === 'today' && diffDays > 1) return false;
        if (recentActivityFilter === '3days' && diffDays > 3) return false;
        if (recentActivityFilter === '1week' && diffDays > 7) return false;
        if (recentActivityFilter === '1month' && diffDays > 30) return false;
      }

      // 6. Recent Update Filter
      if (recentUpdateFilter !== 'all') {
        const activeAt = cand.lastActiveAt ? new Date(cand.lastActiveAt) : new Date();
        const diffDays = (Date.now() - activeAt.getTime()) / (1000 * 3600 * 24);
        if (recentUpdateFilter === 'today' && diffDays > 1) return false;
        if (recentUpdateFilter === '3days' && diffDays > 3) return false;
        if (recentUpdateFilter === '1week' && diffDays > 7) return false;
        if (recentUpdateFilter === '1month' && diffDays > 30) return false;
      }

      // 7. Expected City (Multi-select)
      if (expectedCityFilter.length > 0) {
        const expCity = cand.expectedCity || cand.city || '北京';
        const matches = expectedCityFilter.some(val => expCity.includes(val));
        if (!matches) return false;
      }

      // 8. Current City (Multi-select)
      if (currentCityFilter.length > 0) {
        const city = cand.city || '北京';
        const matches = currentCityFilter.some(val => city.includes(val));
        if (!matches) return false;
      }

      // 9. Work Experience Years Range (Multi-select)
      if (experienceFilter.length > 0) {
        const years = cand.workYears || 0;
        const matches = experienceFilter.some(range => {
          if (range === 'less-1') return years < 1;
          if (range === '1-3') return years >= 1 && years <= 3;
          if (range === '3-5') return years >= 3 && years <= 5;
          if (range === '5+') return years >= 5;
          return true;
        });
        if (!matches) return false;
      }

      // 10. Position Level (Multi-select)
      if (positionLevelFilter.length > 0) {
        const level = cand.positionLevel || 'senior';
        if (!positionLevelFilter.includes(level)) return false;
      }

      // 11. Position Query (Fuzzy keyword match)
      if (positionQuery) {
        const pq = positionQuery.toLowerCase();
        const currentP = (cand.currentPosition || '').toLowerCase();
        const expectedP = (cand.position || '').toLowerCase();
        if (!currentP.includes(pq) && !expectedP.includes(pq)) return false;
      }

      // 12. Last Company Query
      if (lastCompanyQuery) {
        const lcq = lastCompanyQuery.toLowerCase();
        if (!cand.lastCompany || !cand.lastCompany.toLowerCase().includes(lcq)) return false;
      }

      // 13. History Company Query
      if (historyCompanyQuery) {
        const hcq = historyCompanyQuery.toLowerCase();
        const matchLast = cand.lastCompany && cand.lastCompany.toLowerCase().includes(hcq);
        const matchPast = cand.workHistory?.some(w => w.company.toLowerCase().includes(hcq));
        if (!matchLast && !matchPast) return false;
      }

      // 14. Industry tags Filter
      if (industryFilter) {
        const ind = industryFilter.toLowerCase();
        const matches = cand.industryTags?.some(tag => tag.toLowerCase().includes(ind));
        if (!matches) return false;
      }

      // 15. Management Experience Filter (tri-state)
      if (managementExperienceFilter !== null) {
        const hasMgmt = cand.hasManagementExperience || false;
        if (hasMgmt !== managementExperienceFilter) return false;
      }

      // 16. Skills Keyword Filter
      if (skillsQuery) {
        const sq = skillsQuery.toLowerCase();
        const matches = cand.skills?.some(s => s.toLowerCase().includes(sq));
        if (!matches) return false;
      }

      // 17. Project Keyword Filter
      if (projectQuery) {
        const projq = projectQuery.toLowerCase();
        const matches = cand.projectHistory?.some(p =>
          p.name.toLowerCase().includes(projq) ||
          p.desc.toLowerCase().includes(projq) ||
          (p.role && p.role.toLowerCase().includes(projq))
        );
        if (!matches) return false;
      }

      // 18. Certificates Keyword Filter
      if (certificatesQuery) {
        const certq = certificatesQuery.toLowerCase();
        const matches = cand.certificates?.some(c => c.toLowerCase().includes(certq));
        if (!matches) return false;
      }

      // 19. Language skills Keyword Filter
      if (languageQuery) {
        const lq = languageQuery.toLowerCase();
        const matches = cand.languageSkills?.some(l => l.toLowerCase().includes(lq));
        if (!matches) return false;
      }

      // 20. Expected Salary Range Filter
      if (salaryMin !== '') {
        const minVal = cand.expectedSalaryMin || 0;
        if (minVal < salaryMin) return false;
      }
      if (salaryMax !== '') {
        const maxVal = cand.expectedSalaryMax || cand.expectedSalaryMin || 9999;
        if (maxVal > salaryMax) return false;
      }

      // 21. Availability Filter (Multi-select)
      if (availabilityFilter.length > 0) {
        const avail = cand.availability || '2周内';
        const matches = availabilityFilter.some(v => avail.includes(v));
        if (!matches) return false;
      }

      // 22. Talent Pool Status (Multi-select)
      if (statusFilter.length > 0) {
        const stat = cand.talentPoolStatus || 'active';
        if (!statusFilter.includes(stat)) return false;
      }

      // 23. Duplication check (Multi-select)
      if (dupCheckFilter.length > 0) {
        const status = cand.dedupStatus || 'clean';
        if (!dupCheckFilter.includes(status)) return false;
      }

      // 24. Tri-state Status Flags
      if (isContactedFilter !== null) {
        const contacted = !!(cand.lastContactAt);
        if (contacted !== isContactedFilter) return false;
      }
      if (isRecommendedFilter !== null) {
        const recommended = cand.channel === '世纪云猎' || (cand.matchScore || 0) >= 85;
        if (recommended !== isRecommendedFilter) return false;
      }
      if (hasInterviewHistoryFilter !== null) {
        const interviewHistory = cand.hasInterviewHistory || false;
        if (interviewHistory !== hasInterviewHistoryFilter) return false;
      }

      // 25. Academic degree (Multi-select)
      if (degreeFilter.length > 0) {
        const edu = cand.education || '';
        const matches = degreeFilter.some(d => edu.includes(d));
        if (!matches) return false;
      }

      // 26. School Tags (Multi-select)
      if (schoolTagFilter.length > 0) {
        const school = ((cand.education || '') + ' ' + (cand.major || '') + ' ' + (cand.standardResumeText || '')).toLowerCase();
        const matches = schoolTagFilter.some(tag => {
          if (tag === '985' || tag === '211' || tag === '双一流') {
            return school.includes('示例院校05') || school.includes('示例院校07') || school.includes('示例院校06') || school.includes('示例院校08') || school.includes('示例院校11') || school.includes('示例院校13') || school.includes('西安交通') || school.includes('哈尔滨工业') || school.includes('上海交通') || school.includes('985') || school.includes('211');
          }
          if (tag === '海外院校') {
            return school.includes('stanford') || school.includes('mit') || school.includes('berkeley') || school.includes('cmu') || school.includes('nus') || school.includes('columbia') || school.includes('university') || school.includes('college') || school.includes('海外') || school.includes('新加坡') || school.includes('南洋理工');
          }
          return false;
        });
        if (!matches) return false;
      }

      // 27. Age range filter
      if (ageFilter.length > 0) {
        const computedAge = 22 + (cand.workYears || 4) + (cand.education.includes('硕士') ? 2 : cand.education.includes('博士') ? 5 : 0);
        const matches = ageFilter.some(range => {
          if (range === 'lt-25') return computedAge < 25;
          if (range === '25-30') return computedAge >= 25 && computedAge <= 30;
          if (range === '30-35') return computedAge >= 30 && computedAge <= 35;
          if (range === 'gt-35') return computedAge > 35;
          return true;
        });
        if (!matches) return false;
      }

      // 28. Gender filter
      if (genderFilter !== null) {
        const isMale = !cand.name.includes('丽') && !cand.name.includes('婷') && !cand.name.includes('娟') && !cand.name.includes('雅');
        if (genderFilter === 'male' && !isMale) return false;
        if (genderFilter === 'female' && isMale) return false;
      }

      return true;
    });
  }, [
    candidates, activeFolderId, keywordsList, keywordsMatchMode, channelFilter,
    jobSeekingStatusFilter, recentActivityFilter, recentUpdateFilter, expectedCityFilter,
    currentCityFilter, experienceFilter, positionLevelFilter, positionQuery, lastCompanyQuery,
    historyCompanyQuery, industryFilter, managementExperienceFilter, skillsQuery, projectQuery,
    certificatesQuery, languageQuery, salaryMin, salaryMax, availabilityFilter, statusFilter,
    dupCheckFilter, isContactedFilter, isRecommendedFilter, hasInterviewHistoryFilter,
    ageFilter, genderFilter, degreeFilter, schoolTagFilter
  ]);

  // Sort candidates by matchScore or aligned AI scores
  const sortedFilteredPool = useMemo(() => {
    const list = [...filteredPool];
    return list.sort((a, b) => {
      const scoreA = (hasEvaluated && isAISorted && dynamicEvaluations[a.id]) ? (dynamicEvaluations[a.id]?.score ?? 0) : (a.matchScore ?? 0);
      const scoreB = (hasEvaluated && isAISorted && dynamicEvaluations[b.id]) ? (dynamicEvaluations[b.id]?.score ?? 0) : (b.matchScore ?? 0);
      return scoreB - scoreA;
    });
  }, [filteredPool, hasEvaluated, isAISorted, dynamicEvaluations]);

  // Rainbow label utilities for recommendations
  const getRainbowLabelClass = (conclusion: string) => {
    switch (conclusion) {
      case '强烈推荐':
        return 'bg-emerald-50 text-emerald-700 border border-emerald-100';
      case '推荐面试':
        return 'bg-[#E6F4FF] text-[#1677FF] border border-[#BAE0FF]';
      case '待人工确认':
        return 'bg-amber-50 text-amber-700 border border-amber-100';
      default:
        return 'bg-rose-50 text-rose-700 border border-rose-100';
    }
  };

  // Keyword highlighting helper
  const highlightText = (text: string) => {
    if (!text) return '';
    if (keywordsList.length === 0) return text;

    const escapedKeywords = keywordsList
      .map(kw => kw.replace(/[-\/\\^$*+?.()|[\]{}]/g, '\\$&'))
      .filter(Boolean);
    if (escapedKeywords.length === 0) return text;

    const regex = new RegExp(`(${escapedKeywords.join('|')})`, 'gi');
    const parts = text.split(regex);

    return (
      <>
        {parts.map((part, index) =>
          escapedKeywords.some(kw => part.toLowerCase() === kw.toLowerCase()) ? (
            <mark key={index} className="bg-yellow-100 text-yellow-900 px-0.5 rounded font-bold">
              {part}
            </mark>
          ) : (
            part
          )
        )}
      </>
    );
  };

  const inferAiCriteria = (position: JobPosition | undefined, jd: string) => {
    const source = `${position?.title || ''} ${position?.jdText || ''} ${(position?.requirements || []).join(' ')} ${(position?.talentPortrait?.skills || []).join(' ')} ${jd}`.toLowerCase();
    const skillDictionary = ['Java', 'Go', 'React', 'TypeScript', 'Python', '算法', 'LLM', 'RAG', 'Spring Cloud', 'Redis', 'Kafka', '产品增长', 'A/B测试', '微前端', '数据分析'];
    const skills = skillDictionary.filter(skill => source.includes(skill.toLowerCase())).slice(0, 5);
    const criteria = [...skills];
    if (/5年|五年|资深|高级|专家/.test(source)) criteria.push('3年以上相关经验');
    if (/本科|硕士|博士|985|211/.test(source)) criteria.push('本科及以上优先');
    if (/北京/.test(source)) criteria.push('北京/可到岗');
    if (/上海/.test(source)) criteria.push('上海/可到岗');
    return Array.from(new Set(criteria.length ? criteria : ['岗位核心技能匹配', '相关项目证据', '职业稳定性', '到岗与薪资适配'])).slice(0, 6);
  };

  const inferPositionTitleFromJd = (jd: string) => {
    const firstLine = jd.split(/\n/).map(line => line.trim()).find(Boolean) || '';
    const cleaned = firstLine.replace(/^(岗位|职位|JD|招聘)[:：\s-]*/i, '').slice(0, 28);
    if (cleaned.length >= 4 && cleaned.length <= 28) return cleaned;
    if (/LLM|RAG|大模型|算法/.test(jd)) return 'AI算法工程师（大模型方向）';
    if (/Java|Spring|Go/.test(jd)) return '高级后端开发工程师';
    if (/React|TypeScript|前端/.test(jd)) return '高级前端开发工程师';
    if (/产品|增长|用户/.test(jd)) return '高级产品经理';
    return 'AI智能新建岗位';
  };

  const runAiTalentAutomation = () => {
    const existingPosition = positions.find(position => position.id === aiAutomationPositionId);
    if (!existingPosition && !aiAutomationJd.trim()) {
      setAiAutomationStatus('error');
      setAiAutomationMessage('请选择一个在招岗位，或直接粘贴 JD。两者任选其一即可开始筛选。');
      return;
    }

    setAiAutomationResult(null);
    setAiAutomationStatus('analyzing');
    setAiAutomationProgress(18);
    setAiAutomationMessage(existingPosition ? 'AI 正在读取岗位 JD 与招聘要求，并拆解筛选条件…' : 'AI 正在读取 JD，并自动识别岗位信息与筛选条件…');

    window.setTimeout(() => {
      setAiAutomationProgress(52);
      setAiAutomationStatus('screening');
      setAiAutomationMessage('筛选条件已生成，正在对企业人才库进行批量匹配、排重和排序…');
    }, 420);

    window.setTimeout(() => {
      let targetPosition = existingPosition;
      let createdPosition = false;
      if (!targetPosition) {
        const title = inferPositionTitleFromJd(aiAutomationJd);
        const newPosition: JobPosition = {
          id: `pos_ai_${Date.now()}`,
          title,
          department: /产品/.test(aiAutomationJd) ? '产品部' : /销售|市场/.test(aiAutomationJd) ? '业务部' : '技术部',
          location: /上海/.test(aiAutomationJd) ? '上海' : /深圳/.test(aiAutomationJd) ? '深圳' : '北京',
          type: '全职',
          salary: '面议',
          status: '招募中',
          applicantsCount: 0,
          publishDate: new Date().toISOString().slice(0, 10),
          headcount: 1,
          jdText: aiAutomationJd.trim(),
          recruitingStages: ['HR简历筛选', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职']
        };
        targetPosition = newPosition;
        createdPosition = true;
      }
      if (!targetPosition) return;

      const criteria = inferAiCriteria(targetPosition, aiAutomationJd);
      const sourceText = `${targetPosition.title} ${targetPosition.jdText || ''} ${(targetPosition.requirements || []).join(' ')} ${aiAutomationJd}`.toLowerCase();
      const scored = candidates.map(candidate => {
        const candidateText = `${candidate.name} ${candidate.skills.join(' ')} ${candidate.experience || ''} ${candidate.lastCompany || ''} ${candidate.education || ''} ${candidate.projectExperience?.join(' ') || ''}`.toLowerCase();
        const skillTerms = criteria.filter(item => !['3年以上相关经验', '本科及以上优先', '北京/可到岗', '上海/可到岗', '岗位核心技能匹配', '相关项目证据', '职业稳定性', '到岗与薪资适配'].includes(item));
        const hitTerms = skillTerms.filter(item => candidateText.includes(item.toLowerCase()));
        const titleHint = candidate.position && (sourceText.includes(normalizePositionTitle(candidate.position).toLowerCase()) || normalizePositionTitle(candidate.position).toLowerCase().includes(normalizePositionTitle(targetPosition!.title).toLowerCase()));
        const locationHit = !targetPosition!.location || !candidate.city || candidate.city.includes(targetPosition!.location) || targetPosition!.location.includes(candidate.city);
        const score = Math.max(0, Math.min(99, Math.round((candidate.matchScore || 70) * 0.72 + hitTerms.length * 5 + (titleHint ? 7 : 0) + (locationHit ? 3 : 0))));
        const reasonParts = [
          hitTerms.length ? `命中 ${hitTerms.slice(0, 2).join('、')}` : '核心经历与岗位方向相近',
          titleHint ? '岗位方向匹配' : '',
          locationHit ? '地点适配' : ''
        ].filter(Boolean);
        return { candidate, score, reason: reasonParts.join(' · ') };
      }).sort((a, b) => b.score - a.score);
      const threshold = Math.max(72, scored[Math.min(7, Math.max(0, scored.length - 1))]?.score || 72);
      const matched = scored.filter(item => item.score >= threshold).slice(0, Math.min(8, Math.max(3, candidates.length)));
      const matchedMap = new Map(matched.map(item => [item.candidate.id, item.score]));
      if (createdPosition) {
        onAddPosition?.({ ...targetPosition, applicantsCount: matched.length, aiRecommendedCount: matched.length, pendingScreenCount: matched.length });
      }

      if (onSetCandidates) {
        onSetCandidates(prev => prev.map(candidate => {
          const score = matchedMap.get(candidate.id);
          if (score == null) return candidate;
          const relation = {
            positionId: targetPosition!.id,
            positionTitle: targetPosition!.title,
            department: targetPosition!.department,
            location: targetPosition!.location,
            aiScore: score,
            matchRate: score,
            stageStatus: 'HR简历筛选',
            owner: '演示成员01',
            updatedTime: new Date().toISOString().slice(0, 10)
          };
          const relations = [relation, ...(candidate.positionRelations || []).filter(item => item.positionId !== targetPosition!.id)];
          return {
            ...candidate,
            position: targetPosition!.title,
            status: 'resume_review' as const,
            matchScore: score,
            aiSummary: `AI人才库自动筛选：与「${targetPosition!.title}」匹配度 ${score} 分，已自动归入岗位候选人。`,
            positionRelations: relations
          };
        }));
      } else {
        matched.forEach(({ candidate, score }) => onUpdateCandidate?.({ ...candidate, position: targetPosition!.title, status: 'resume_review', matchScore: score }));
      }

      setAiAutomationProgress(100);
      setAiAutomationStatus('completed');
      setAiAutomationMessage(`筛选完成：${matched.length} 位候选人已匹配「${targetPosition.title}」并进入 HR 简历筛选。`);
      setAiAutomationResult({
        positionTitle: targetPosition.title,
        matchedIds: matched.map(item => item.candidate.id),
        criteria,
        createdPosition,
        matches: matched.map(item => ({ id: item.candidate.id, name: item.candidate.name, score: item.score, reason: item.reason }))
      });
      window.dispatchEvent(new CustomEvent('s-dashboard:add-notification', { detail: {
        id: `notif_talent_ai_${Date.now()}`,
        type: 'talent_ai',
        title: 'AI人才库筛选完成',
        description: `${matched.length} 位候选人已自动归入「${targetPosition.title}」，可直接在岗位管理继续推进。`,
        time: '刚刚',
        isRead: false,
        payload: { route: 'resume_center', positionId: targetPosition.id, actionLabel: '前往岗位管理', progress: 100, statusLabel: '筛选完成', detailRows: [
          { label: '目标岗位', value: targetPosition.title }, { label: '命中候选人', value: `${matched.length} 人` }, { label: '岗位来源', value: createdPosition ? 'AI根据JD自动创建' : '已有岗位' }, { label: '下一节点', value: 'HR简历筛选' }
        ] }
      }}));
    }, 1050);
  };

  return (
    <div className="space-y-6 animate-fade-in select-none">

      {/* 1. TOP BANNER CONTROL PANEL */}
      <div className="flex flex-col md:flex-row justify-between items-start md:items-center bg-white border border-slate-200 p-5 rounded-2xl shadow-xs gap-4">
        <div>
          <h2 className="text-base font-bold text-slate-900 tracking-tight font-sans">企业人才库</h2>
          <p className="text-xs text-slate-500 mt-1 font-medium leading-relaxed">人工精筛，AI自动归岗。</p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <div className="flex rounded-xl border border-slate-200 bg-slate-50 p-1">
            <button type="button" onClick={() => setTalentMode('manual')} className={`h-8 rounded-lg px-3 text-xs font-black transition ${talentMode === 'manual' ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-500 hover:text-slate-800'}`}>人工</button>
            <button type="button" onClick={() => { setTalentMode('ai'); setShowAiFilterPanel(true); }} className={`h-8 rounded-lg px-3 text-xs font-black transition ${talentMode === 'ai' ? 'bg-violet-600 text-white shadow-sm' : 'text-slate-500 hover:text-violet-700'}`}>AI</button>
          </div>
          <button type="button" onClick={() => { setTalentMode('ai'); setShowAiFilterPanel(true); }} className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-violet-100 bg-violet-50 px-3.5 text-xs font-black text-violet-700 transition hover:bg-violet-100"><Sparkles className="h-3.5 w-3.5"/>AI筛选</button>
          <button type="button" onClick={onOpenNotifications} className="relative flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-600 transition hover:border-blue-200 hover:bg-blue-50 hover:text-blue-700" title="提醒" aria-label="提醒">
            <Bell className="h-4 w-4"/>{unreadNotificationCount > 0 && <span className="absolute -right-1.5 -top-1.5 min-w-5 rounded-full bg-rose-500 px-1 text-center text-[10px] font-black leading-5 text-white ring-2 ring-white">{unreadNotificationCount > 99 ? '99+' : unreadNotificationCount}</span>}
          </button>
        </div>
      </div>

      {talentMode === 'ai' && showAiFilterPanel && (
        <section className="ai-workspace-panel overflow-hidden rounded-2xl border border-violet-100 bg-white shadow-sm">
          <div className="border-b border-slate-100 px-5 py-4">
            <div className="flex items-center gap-2"><Sparkles className="h-4 w-4 text-blue-600"/><h3 className="text-sm font-black text-slate-950">AI筛选</h3></div>
            <p className="mt-1 text-xs text-slate-500">选岗位或贴 JD，AI自动筛选并归岗。</p><div className="ai-workflow-line mt-3"><span>读JD</span><b className="text-slate-300">→</b><span>定条件</span><b className="text-slate-300">→</b><span>筛人才</span><b className="text-slate-300">→</b><span>自动归岗</span></div>
          </div>
          <div className="grid gap-5 p-5 xl:grid-cols-[0.82fr_1.18fr]">
            <div className="space-y-3">
              <label className="block text-xs font-black text-slate-700">目标岗位
                <select value={aiAutomationPositionId} onChange={e => { setAiAutomationPositionId(e.target.value); setAiAutomationStatus('idle'); setAiAutomationProgress(0); }} className="mt-2 h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-sm font-bold text-slate-800 outline-none focus:border-blue-400">
                  <option value="">不选岗位：根据下方 JD 自动建岗</option>
                  {positions.filter(position => position.status === '招募中').map(position => <option key={position.id} value={position.id}>{position.title} · {position.department}</option>)}
                </select>
              </label>
              <label className="block text-xs font-black text-slate-700">岗位 JD
                <textarea value={aiAutomationJd} onChange={e => { setAiAutomationJd(e.target.value); setAiAutomationStatus('idle'); setAiAutomationProgress(0); }} rows={6} placeholder="选择已有岗位时可留空；未选择岗位时粘贴 JD，AI 会自动创建岗位。" className="mt-2 w-full resize-none rounded-xl border border-slate-200 bg-white p-3 text-sm leading-6 text-slate-700 outline-none focus:border-blue-400" />
              </label>
              <button type="button" disabled={aiAutomationStatus === 'analyzing' || aiAutomationStatus === 'screening'} onClick={runAiTalentAutomation} className="inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-blue-600 text-sm font-black text-white shadow-sm transition hover:bg-blue-700 disabled:bg-slate-300"><Sparkles className={`h-4 w-4 ${aiAutomationStatus === 'analyzing' || aiAutomationStatus === 'screening' ? 'animate-pulse' : ''}`}/>{aiAutomationStatus === 'analyzing' || aiAutomationStatus === 'screening' ? '筛选中…' : '开始筛选'}</button>
              <p className="text-[11px] leading-5 text-slate-400">仅推进命中者，未命中保留。</p>
            </div>
            <div className="rounded-2xl border border-slate-200 bg-slate-50/60 p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div><p className="text-sm font-black text-slate-900">匹配结果</p><p className="mt-1 text-[11px] text-slate-400">命中后自动进入岗位候选人。</p></div>
                {aiAutomationResult && <div className="flex flex-wrap gap-1">{aiAutomationResult.criteria.slice(0,4).map(item => <span key={item} className="rounded-lg border border-blue-100 bg-blue-50 px-2 py-1 text-[10px] font-bold text-blue-700">{item}</span>)}</div>}
              </div>
              <div className="mt-3 overflow-hidden rounded-xl border border-slate-200 bg-white">
                <table className="w-full text-left text-xs">
                  <thead className="bg-slate-50 text-[10px] font-black text-slate-500"><tr><th className="px-3 py-2.5">候选人</th><th className="px-3 py-2.5 text-center">AI分</th><th className="px-3 py-2.5">命中点</th><th className="px-3 py-2.5 text-right">操作</th></tr></thead>
                  <tbody className="divide-y divide-slate-100">
                    {(aiAutomationResult?.matches || candidates.slice(0, 6).map(candidate => ({ id: candidate.id, name: candidate.name, score: 0, reason: '等待 AI 分析岗位与候选人匹配关系' }))).map(match => { const candidate = candidates.find(item => item.id === match.id); return <tr key={match.id} className="hover:bg-blue-50/30"><td className="px-3 py-3"><button type="button" disabled={!candidate} onClick={() => candidate && onSelectCandidate(candidate, { source: 'ai_talent_filter', positionTitle: aiAutomationResult?.positionTitle })} className="text-left"><b className="text-slate-900 hover:text-blue-700">{match.name}</b><p className="mt-0.5 max-w-[190px] truncate text-[10px] text-slate-400">{candidate?.experience || candidate?.position || '人才库候选人'}</p></button></td><td className="px-3 py-3 text-center">{match.score ? <span className="rounded-lg bg-blue-50 px-2 py-1 font-black text-blue-700">{match.score}</span> : <span className="text-slate-300">待分析</span>}</td><td className="px-3 py-3 text-[11px] text-slate-500">{match.reason}</td><td className="px-3 py-3 text-right">{candidate && <button type="button" onClick={() => onSelectCandidate(candidate, { source: 'ai_talent_filter', positionTitle: aiAutomationResult?.positionTitle })} className="whitespace-nowrap rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-bold text-slate-700 hover:border-blue-200 hover:text-blue-700">档案</button>}</td></tr>; })}
                  </tbody>
                </table>
              </div>
              {aiAutomationResult && <p className="mt-2 text-[11px] font-semibold text-emerald-700">已自动归入「{aiAutomationResult.positionTitle}」：{aiAutomationResult.matches.length} 人{aiAutomationResult.createdPosition ? ' · 岗位已由 AI 自动创建' : ''}</p>}
            </div>
          </div>
          <div className="border-t border-slate-100 bg-slate-50/70 px-5 py-4">
            <div className="flex items-center justify-between"><b className="text-xs text-slate-700">执行进度</b><span className="text-xs font-black text-blue-700">{aiAutomationProgress}%</span></div>
            <div className="mt-2 h-2 overflow-hidden rounded-full bg-white ring-1 ring-slate-200"><div className="h-full rounded-full bg-blue-600 transition-all duration-500" style={{ width: `${aiAutomationProgress}%` }}/></div>
            <div className={`mt-2 text-[11px] leading-5 ${aiAutomationStatus === 'error' ? 'text-rose-700' : aiAutomationStatus === 'completed' ? 'text-emerald-700' : 'text-slate-500'}`}>{aiAutomationMessage || '等待开始。执行后会依次完成岗位理解、筛选条件生成、人才匹配与自动归入岗位。'}</div>
          </div>
        </section>
      )}

      {/* 2. MAIN GRID LAYOUT */}
      {talentMode === 'manual' && (
      <div className="space-y-5">

        {/* STEP 1: KEYWORDS SEARCH & ADVANCED FILTERS (模块3 + 模块4) */}
        <div className="bg-[#FFFFFF] border border-[#E5E7EB] p-5 rounded-3xl shadow-xs space-y-4">

            <div className="flex items-center justify-between border-b border-[#E5E7EB] pb-2.5">
              <div className="flex items-center space-x-2">
                <span className="h-5 w-5 rounded-full bg-[#1677FF] text-white flex items-center justify-center font-bold text-xs">1</span>
                <h3 className="font-bold text-xs text-[#1F2937]">检索筛选</h3>
              </div>
              <div className="flex items-center gap-2">
                <span className="text-xs text-[#6B7280] font-bold hidden sm:inline">
                  满足条件结果数：<span className="text-[#1677FF] text-xs font-black">{filteredPool.length}</span> / {candidates.length} 人
                </span>
                <button
                  type="button"
                  onClick={() => setFilterWorkspaceExpanded(prev => !prev)}
                  className="px-2.5 py-1.5 rounded-lg border border-[#D8E2F0] bg-white text-xs font-bold text-[#52627A] hover:border-[#1677FF] hover:text-[#1677FF] transition-colors"
                >
                  {filterWorkspaceExpanded ? '收起' : '展开'}
                </button>
              </div>
            </div>

            {!filterWorkspaceExpanded && (
              <div className="rounded-xl border border-dashed border-[#D8E2F0] bg-[#F8FAFD] px-3 py-2 text-xs text-[#718096]">
                提示：第一步用于关键词、基础条件和高级条件缩小候选人范围；当前已收起，筛选条件仍保留。
              </div>
            )}

            <div className={filterWorkspaceExpanded ? 'contents' : 'hidden'}>
            {/* Keyword Input & Match Toggle */}
            <div className="flex flex-col md:flex-row gap-3 items-stretch md:items-center">

              {/* Keywords Input */}
              <div className="flex-1 relative">
                <Search className="absolute left-3.5 top-3 h-3.5 w-3.5 text-[#6B7280]" />
                <input
                  type="text"
                  placeholder="检索姓名/手机/邮箱/学校/经历/原始简历文本等 (空格/逗号分隔多个词)..."
                  value={keywordsQuery}
                  onChange={(e) => setKeywordsQuery(e.target.value)}
                  className="w-full bg-[#F8FAFC] border border-[#E5E7EB] focus:border-[#1677FF] rounded-xl pl-9.5 pr-14 py-2.5 text-xs font-semibold focus:outline-none transition-all placeholder:text-[#6B7280] text-[#1F2937]"
                />

                {keywordsQuery && (
                  <button
                    onClick={() => setKeywordsQuery('')}
                    className="absolute right-3.5 top-2.5 text-xs text-[#6B7280] hover:text-red-500 font-bold bg-[#E5E7EB] rounded-full h-5 w-5 flex items-center justify-center cursor-pointer"
                  >
                    ×
                  </button>
                )}
              </div>

              {/* Match Mode Selector (AND / OR) */}
              <div className="flex items-center space-x-1 bg-[#F8FAFC] border border-[#E5E7EB] p-1 rounded-xl shrink-0 self-start md:self-auto text-xs font-bold">
                <button
                  type="button"
                  onClick={() => setKeywordsMatchMode('AND')}
                  className={`px-3 py-1.5 rounded-lg cursor-pointer transition-all ${
                    keywordsMatchMode === 'AND'
                      ? 'bg-[#1677FF] text-white shadow-3xs font-black'
                      : 'text-[#6B7280] hover:text-[#1677FF] hover:bg-[#E6F4FF]'
                  }`}
                >
                  AND (且)
                </button>
                <button
                  type="button"
                  onClick={() => setKeywordsMatchMode('OR')}
                  className={`px-3 py-1.5 rounded-lg cursor-pointer transition-all ${
                    keywordsMatchMode === 'OR'
                      ? 'bg-[#1677FF] text-white shadow-3xs font-black'
                      : 'text-[#6B7280] hover:text-[#1677FF] hover:bg-[#E6F4FF]'
                  }`}
                >
                  OR (或)
                </button>
              </div>

              {/* Toggle Controls */}
              <div className="flex items-center gap-2 shrink-0">
                <button
                  onClick={() => setShowBasicFilters(!showBasicFilters)}
                  className={`px-3 py-2 border rounded-xl text-xs font-bold flex items-center space-x-1 cursor-pointer transition-all ${
                    showBasicFilters || activeBasicFilterCount > 0
                      ? 'border-[#1677FF] text-[#1677FF] bg-[#E6F4FF]'
                      : 'border-[#E5E7EB] text-[#6B7280] hover:border-[#1677FF] hover:text-[#1677FF]'
                  }`}
                >
                  <Filter className="h-3 w-3" />
                  <span>基本筛选</span>
                  {activeBasicFilterCount > 0 && (
                    <span className="bg-[#1677FF] text-white rounded-full text-xs h-4.5 w-4.5 flex items-center justify-center font-bold">
                      {activeBasicFilterCount}
                    </span>
                  )}
                </button>

                <button
                  onClick={() => setShowMoreFilters(!showMoreFilters)}
                  className={`px-3 py-2 border rounded-xl text-xs font-bold flex items-center space-x-1 cursor-pointer transition-all ${
                    showMoreFilters || activeAdvancedFilterCount > 0
                      ? 'border-[#1677FF] text-[#1677FF] bg-[#E6F4FF]'
                      : 'border-[#E5E7EB] text-[#6B7280] hover:border-[#1677FF] hover:text-[#1677FF]'
                  }`}
                >
                  <SlidersHorizontal className="h-3 w-3" />
                  <span>高级筛选</span>
                  {activeAdvancedFilterCount > 0 && (
                    <span className="bg-[#1677FF] text-white rounded-full text-xs h-4.5 w-4.5 flex items-center justify-center font-bold">
                      {activeAdvancedFilterCount}
                    </span>
                  )}
                </button>
              </div>

            </div>

            {/* Selected Filters Tags Row (Clearable) */}
            {selectedFilterTags.length > 0 && (
              <div className="bg-[#F8FAFC] border border-[#E5E7EB] rounded-xl p-2.5 space-y-1.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs text-[#6B7280] font-bold">已开启的过滤限制项：</span>
                  <button
                    onClick={handleClearAllFilters}
                    className="text-[9.5px] text-[#1677FF] hover:text-red-500 font-bold flex items-center gap-0.5"
                  >
                    <span>清除全部条件</span>
                  </button>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {selectedFilterTags.map((t, idx) => (
                    <span
                      key={idx}
                      className="inline-flex items-center space-x-1 text-[9.5px] bg-[#E6F4FF] text-[#1677FF] border border-[#BAE0FF] px-2 py-0.8 rounded-lg font-bold"
                    >
                      <span className="opacity-60">{t.category}:</span>
                      <span>{t.label}</span>
                      <button
                        onClick={t.onClear}
                        className="hover:bg-red-100 hover:text-red-600 rounded-full p-0.5"
                      >
                        <X className="h-2.5 w-2.5" />
                      </button>
                    </span>
                  ))}
                </div>
              </div>
            )}

            {/* BASIC FILTERS PANEL */}
            {showBasicFilters && (
              <div className="p-4 bg-[#F8FAFC] border border-[#E5E7EB] rounded-2xl grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-4 text-[10.5px] transition-all">

                {/* Channel */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">来源渠道</span>
                  <div className="flex flex-wrap gap-1">
                    {['世纪云猎', '手动录入', '批量导入'].map(ch => {
                      const isSel = channelFilter.includes(ch);
                      return (
                        <button
                          key={ch}
                          type="button"
                          onClick={() => setChannelFilter(prev => prev.includes(ch) ? prev.filter(v => v !== ch) : [...prev, ch])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {ch === '世纪云猎' ? '云猎回流' : ch}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Seeking status */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">求职意向状态</span>
                  <div className="flex flex-wrap gap-1">
                    {['积极找工作', '在职-考虑机会', '暂无跳槽打算'].map(st => {
                      const isSel = jobSeekingStatusFilter.includes(st);
                      return (
                        <button
                          key={st}
                          type="button"
                          onClick={() => setJobSeekingStatusFilter(prev => prev.includes(st) ? prev.filter(v => v !== st) : [...prev, st])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {st.replace('在职-考虑机会', '在职看机会')}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Experience years */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">工作年限</span>
                  <div className="flex flex-wrap gap-1">
                    {[
                      { id: 'less-1', label: '1年以下' },
                      { id: '1-3', label: '1-3年' },
                      { id: '3-5', label: '3-5年' },
                      { id: '5+', label: '5年以上' }
                    ].map(item => {
                      const isSel = experienceFilter.includes(item.id);
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setExperienceFilter(prev => prev.includes(item.id) ? prev.filter(i => i !== item.id) : [...prev, item.id])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Expected City */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">期望工作城市</span>
                  <div className="flex flex-wrap gap-1">
                    {['北京', '上海', '深圳', '杭州', '广州'].map(city => {
                      const isSel = expectedCityFilter.includes(city);
                      return (
                        <button
                          key={city}
                          type="button"
                          onClick={() => setExpectedCityFilter(prev => prev.includes(city) ? prev.filter(c => c !== city) : [...prev, city])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {city}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Current living City */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">当前现居城市</span>
                  <div className="flex flex-wrap gap-1">
                    {['北京', '上海', '深圳', '广州', '成都'].map(city => {
                      const isSel = currentCityFilter.includes(city);
                      return (
                        <button
                          key={city}
                          type="button"
                          onClick={() => setCurrentCityFilter(prev => prev.includes(city) ? prev.filter(c => c !== city) : [...prev, city])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {city}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Target Position keyword query */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">目标岗位关键词</span>
                  <input
                    type="text"
                    placeholder="输入目标岗位模糊匹配..."
                    value={positionQuery}
                    onChange={(e) => setPositionQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-[#E5E7EB] focus:border-[#1677FF] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none"
                  />
                </div>

                {/* Recent active time */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">最近活跃时间</span>
                  <select
                    value={recentActivityFilter}
                    onChange={(e) => setRecentActivityFilter(e.target.value)}
                    className="w-full px-2 py-1.8 bg-white border border-[#E5E7EB] focus:border-[#1677FF] rounded-lg text-[10.5px] font-bold text-[#1F2937] outline-none cursor-pointer"
                  >
                    <option value="all">不限活跃时间</option>
                    <option value="today">今天在线</option>
                    <option value="3days">3天内活跃</option>
                    <option value="1week">1周内活跃</option>
                    <option value="1month">1个月内活跃</option>
                  </select>
                </div>

                {/* Resume update time */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">简历更新时间</span>
                  <select
                    value={recentUpdateFilter}
                    onChange={(e) => setRecentUpdateFilter(e.target.value)}
                    className="w-full px-2 py-1.8 bg-white border border-[#E5E7EB] focus:border-[#1677FF] rounded-lg text-[10.5px] font-bold text-[#1F2937] outline-none cursor-pointer"
                  >
                    <option value="all">不限更新时间</option>
                    <option value="today">今天更新</option>
                    <option value="3days">3天内更新</option>
                    <option value="1week">1周内更新</option>
                    <option value="1month">1个月内更新</option>
                  </select>
                </div>

              </div>
            )}

            {/* ADVANCED FILTERS PANEL (RICH PLATFORM COMPATIBILITY) */}
            {showMoreFilters && (
              <div className="p-4 bg-[#E6F4FF]/10 border border-[#BAE0FF]/20 rounded-2xl grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-4 text-[10.5px] transition-all">

                {/* 4.2: 学历 Backgrounds (本科 / 硕士 / 博士 / 大专) */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">学历等级</span>
                  <div className="flex flex-wrap gap-1">
                    {['大专', '本科', '硕士', '博士'].map(deg => {
                      const isSel = degreeFilter.includes(deg);
                      return (
                        <button
                          key={deg}
                          type="button"
                          onClick={() => setDegreeFilter(prev => prev.includes(deg) ? prev.filter(d => d !== deg) : [...prev, deg])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {deg}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* 4.2: 院校标签 (985 / 211 / 双一流 / 海外名校) */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">院校资质标签</span>
                  <div className="flex flex-wrap gap-1">
                    {['985', '211', '双一流', '海外院校'].map(tag => {
                      const isSel = schoolTagFilter.includes(tag);
                      return (
                        <button
                          key={tag}
                          type="button"
                          onClick={() => setSchoolTagFilter(prev => prev.includes(tag) ? prev.filter(t => t !== tag) : [...prev, tag])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {tag}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* 4.2: 年龄 (25岁以下 / 25-30 / 30-35 / 35以上) */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">年龄区间</span>
                  <div className="flex flex-wrap gap-1">
                    {[
                      { id: 'lt-25', label: '25岁以下' },
                      { id: '25-30', label: '25-30岁' },
                      { id: '30-35', label: '30-35岁' },
                      { id: 'gt-35', label: '35岁以上' }
                    ].map(item => {
                      const isSel = ageFilter.includes(item.id);
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setAgeFilter(prev => prev.includes(item.id) ? prev.filter(i => i !== item.id) : [...prev, item.id])}
                          className={`text-[9.5px] px-1.8 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* 4.2: 性别 */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">性别倾向</span>
                  <div className="flex items-center space-x-0.5 bg-[#F8FAFC] border border-[#E5E7EB] p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setGenderFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${genderFilter === null ? 'bg-white text-[#1F2937] shadow-3xs' : 'text-[#6B7280]'}`}
                    >
                      不限
                    </button>
                    <button
                      type="button"
                      onClick={() => setGenderFilter('male')}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${genderFilter === 'male' ? 'bg-[#1677FF] text-white shadow-3xs' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      男
                    </button>
                    <button
                      type="button"
                      onClick={() => setGenderFilter('female')}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${genderFilter === 'female' ? 'bg-[#1677FF] text-white shadow-3xs' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      女
                    </button>
                  </div>
                </div>

                {/* Last Company */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">最近上家公司名称</span>
                  <input
                    type="text"
                    placeholder="例如: 示例企业15/示例企业01..."
                    value={lastCompanyQuery}
                    onChange={(e) => setLastCompanyQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-[#E5E7EB] focus:border-[#1677FF] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none"
                  />
                </div>

                {/* Past Companies History */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">曾服务过的企业</span>
                  <input
                    type="text"
                    placeholder="履历含有的历史企业..."
                    value={historyCompanyQuery}
                    onChange={(e) => setHistoryCompanyQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-[#E5E7EB] focus:border-[#1677FF] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none"
                  />
                </div>

                {/* Target Employee Level */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">目标职级</span>
                  <div className="flex flex-wrap gap-1">
                    {[
                      { id: 'middle', label: '中级骨干' },
                      { id: 'senior', label: '资深专家' },
                      { id: 'director', label: '管理总监' }
                    ].map(item => {
                      const isSel = positionLevelFilter.includes(item.id);
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setPositionLevelFilter(prev => prev.includes(item.id) ? prev.filter(i => i !== item.id) : [...prev, item.id])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Industry focus */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">行业领域</span>
                  <input
                    type="text"
                    placeholder="电商 / 金融 / 新能源..."
                    value={industryFilter}
                    onChange={(e) => setIndustryFilter(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-[#E5E7EB] focus:border-[#1677FF] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none"
                  />
                </div>

                {/* Management experience */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">管理工作经历</span>
                  <div className="flex items-center space-x-0.5 bg-[#F8FAFC] border border-[#E5E7EB] p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setManagementExperienceFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${managementExperienceFilter === null ? 'bg-white text-[#1F2937] shadow-3xs' : 'text-[#6B7280]'}`}
                    >
                      全部
                    </button>
                    <button
                      type="button"
                      onClick={() => setManagementExperienceFilter(true)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${managementExperienceFilter === true ? 'bg-[#1677FF] text-white shadow-3xs' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      有管理经验
                    </button>
                    <button
                      type="button"
                      onClick={() => setManagementExperienceFilter(false)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${managementExperienceFilter === false ? 'bg-[#1677FF] text-white shadow-3xs' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      纯技术路线
                    </button>
                  </div>
                </div>

                {/* Specific skill keyword */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">专业技术栈要点</span>
                  <input
                    type="text"
                    placeholder="K8s / React / SpringBoot..."
                    value={skillsQuery}
                    onChange={(e) => setSkillsQuery(e.target.value)}
                    className="w-full px-2 py-1.5 bg-white border border-[#E5E7EB] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none focus:border-[#1677FF]"
                  />
                </div>

                {/* Project keyword */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">项目背景包含</span>
                  <input
                    type="text"
                    placeholder="高并发 / 重构 / 架构..."
                    value={projectQuery}
                    onChange={(e) => setProjectQuery(e.target.value)}
                    className="w-full px-2 py-1.5 bg-white border border-[#E5E7EB] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none focus:border-[#1677FF]"
                  />
                </div>

                {/* Honor certificates */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">荣誉资质证书</span>
                  <input
                    type="text"
                    placeholder="PMP / ACP / 一级建造师..."
                    value={certificatesQuery}
                    onChange={(e) => setCertificatesQuery(e.target.value)}
                    className="w-full px-2 py-1.5 bg-white border border-[#E5E7EB] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none focus:border-[#1677FF]"
                  />
                </div>

                {/* Languages */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">外语水平能力</span>
                  <input
                    type="text"
                    placeholder="英语 / 六级 / 日语..."
                    value={languageQuery}
                    onChange={(e) => setLanguageQuery(e.target.value)}
                    className="w-full px-2 py-1.5 bg-white border border-[#E5E7EB] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none focus:border-[#1677FF]"
                  />
                </div>

                {/* Expected Salary Range */}
                <div className="space-y-1">
                  <span className="text-[#6B7280] font-bold block">期望月薪范围 (K / 千元)</span>
                  <div className="flex items-center space-x-1">
                    <input
                      type="number"
                      placeholder="最低薪"
                      value={salaryMin}
                      onChange={(e) => setSalaryMin(e.target.value === '' ? '' : parseInt(e.target.value))}
                      className="w-full px-2 py-1.5 bg-white border border-[#E5E7EB] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none focus:border-[#1677FF]"
                    />
                    <span className="text-[#6B7280] font-bold">-</span>
                    <input
                      type="number"
                      placeholder="最高薪"
                      value={salaryMax}
                      onChange={(e) => setSalaryMax(e.target.value === '' ? '' : parseInt(e.target.value))}
                      className="w-full px-2 py-1.5 bg-white border border-[#E5E7EB] rounded-lg text-[10.5px] font-semibold text-[#1F2937] outline-none focus:border-[#1677FF]"
                    />
                  </div>
                </div>

                {/* Onboard readiness */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">到岗就绪时间</span>
                  <div className="flex flex-wrap gap-1">
                    {['随时', '2周内', '1个月内', '待定'].map(time => {
                      const isSel = availabilityFilter.includes(time);
                      return (
                        <button
                          key={time}
                          type="button"
                          onClick={() => setAvailabilityFilter(prev => prev.includes(time) ? prev.filter(t => t !== time) : [...prev, time])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {time}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Communication status contacted */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">沟通状态</span>
                  <div className="flex items-center space-x-0.5 bg-[#F8FAFC] border border-[#E5E7EB] p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setIsContactedFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${isContactedFilter === null ? 'bg-white text-[#1F2937] shadow-3xs' : 'text-[#6B7280]'}`}
                    >
                      全部
                    </button>
                    <button
                      type="button"
                      onClick={() => setIsContactedFilter(true)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${isContactedFilter === true ? 'bg-[#1677FF] text-white shadow-3xs font-black' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      已建联
                    </button>
                    <button
                      type="button"
                      onClick={() => setIsContactedFilter(false)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${isContactedFilter === false ? 'bg-[#1677FF] text-white shadow-3xs font-black' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      未建联
                    </button>
                  </div>
                </div>

                {/* History interview records */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">历史面试记录</span>
                  <div className="flex items-center space-x-0.5 bg-[#F8FAFC] border border-[#E5E7EB] p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setHasInterviewHistoryFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${hasInterviewHistoryFilter === null ? 'bg-white text-[#1F2937] shadow-3xs' : 'text-[#6B7280]'}`}
                    >
                      全部
                    </button>
                    <button
                      type="button"
                      onClick={() => setHasInterviewHistoryFilter(true)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${hasInterviewHistoryFilter === true ? 'bg-[#1677FF] text-white shadow-3xs font-black' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      有面试
                    </button>
                    <button
                      type="button"
                      onClick={() => setHasInterviewHistoryFilter(false)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${hasInterviewHistoryFilter === false ? 'bg-[#1677FF] text-white shadow-3xs font-black' : 'text-[#6B7280] hover:text-[#1677FF]'}`}
                    >
                      无面试
                    </button>
                  </div>
                </div>

                {/* Duplication Status checks */}
                <div className="space-y-1.5">
                  <span className="text-[#6B7280] font-bold block">排重归并状态</span>
                  <div className="flex flex-wrap gap-1">
                    {[
                      { id: 'clean', label: '安全无重复' },
                      { id: 'suspected', label: '疑似重复' },
                      { id: 'duplicate', label: '已合并去重' }
                    ].map(item => {
                      const isSel = dupCheckFilter.includes(item.id);
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setDupCheckFilter(prev => prev.includes(item.id) ? prev.filter(i => i !== item.id) : [...prev, item.id])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-[#1677FF] border-[#1677FF] text-white font-black' : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:bg-[#E6F4FF]'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

              </div>
            )}

            </div>
          </div>

          {/* STEP 2: AI PROMPT SCREENING & MATCH SCORING (模块5) */}
          <div className="bg-[#FFFFFF] border border-[#E5E7EB] p-5 rounded-3xl shadow-xs space-y-4">

            <div className="flex items-center justify-between border-b border-[#E5E7EB] pb-2.5">
              <div className="flex items-center space-x-2">
                <span className="h-5 w-5 rounded-full bg-[#1677FF] text-white flex items-center justify-center font-bold text-xs">2</span>
                <h3 className="font-bold text-xs text-[#1F2937]">AI匹配</h3>
              </div>
              <div className="flex items-center gap-2">
                <span className="text-xs text-[#6B7280] font-bold hidden sm:inline">
                  当前运行评估目标集：<span className="text-[#1677FF] text-xs font-black">{filteredPool.length}</span> 人
                </span>
                <button
                  type="button"
                  onClick={() => setFilterWorkspaceExpanded(prev => !prev)}
                  className="px-2.5 py-1.5 rounded-lg border border-[#D8E2F0] bg-white text-xs font-bold text-[#52627A] hover:border-[#1677FF] hover:text-[#1677FF] transition-colors"
                >
                  {filterWorkspaceExpanded ? '收起 AI 对齐区' : '展开 AI 对齐区'}
                </button>
              </div>
            </div>

            {!filterWorkspaceExpanded && (
              <div className="rounded-xl border border-dashed border-[#D8E2F0] bg-[#F8FAFD] px-3 py-2 text-xs text-[#718096]">
                提示：第二步选择目标岗位并配置 AI 匹配意图；展开后可运行评分，收起不会清空已配置内容。
              </div>
            )}

            <div className={filterWorkspaceExpanded ? 'grid grid-cols-1 md:grid-cols-12 gap-4' : 'hidden'}>

              {/* Job selection and Prompt Input */}
              <div className="md:col-span-8 space-y-3.5">

                {/* Job Position Dropdown */}
                <div className="space-y-1">
                  <span className="text-xs text-[#6B7280] font-bold block">1. 选定目标在招岗位</span>
                  <select
                    value={selectedJobId}
                    onChange={(e) => setSelectedJobId(e.target.value)}
                    className="w-full px-3 py-2 bg-[#F8FAFC] border border-[#E5E7EB] rounded-xl text-xs font-bold text-[#1F2937] focus:outline-none focus:border-[#1677FF] cursor-pointer"
                  >
                    <option value="">-- 请选择当前所需对齐的目标在招岗位 --</option>
                    {positions.map(pos => (
                      <option key={pos.id} value={pos.id}>
                        {pos.title} (在招需求: {pos.headcount || 1} 人)
                      </option>
                    ))}
                  </select>
                </div>

                {/* Textarea Natural-language input */}
                <div className="space-y-1">
                  <span className="text-xs text-[#6B7280] font-bold block">2. 输入 AI 智能评分对齐提示词 (自然语言描绘任职细节)</span>
                  <textarea
                    value={aiSearchIntent}
                    onChange={(e) => handleIntentInput(e.target.value)}
                    placeholder="在此输入大模型分析意图提示词 (例如: 优先 5 年以上 Java 开发背景，能深入分布式微服务中台，有大厂性能优化经验，稳定性出色，沟通能力优异...)"
                    className="w-full bg-[#F8FAFC] border border-[#E5E7EB] focus:border-[#1677FF] rounded-xl p-3 text-[10.5px] font-semibold text-[#1F2937] placeholder-gray-400 h-24 outline-none resize-none transition-all focus:ring-1 focus:ring-[#E6F4FF]"
                  />
                </div>

              </div>

              {/* Fast presets and Action execution */}
              <div className="md:col-span-4 flex flex-col justify-between space-y-4">

                {/* Presets tags selection */}
                <div className="space-y-2">
                  <span className="text-xs text-[#6B7280] font-bold block">快速注入常用推荐偏好：</span>
                  <div className="grid grid-cols-2 gap-1.5">
                    {['高并发专家', '出海业务能手', '大厂架构师', '极客精神'].map(tag => {
                      const isSel = activeQuickTag === tag;
                      return (
                        <button
                          key={tag}
                          type="button"
                          onClick={() => handleQuickTagClick(tag)}
                          className={`text-[9.5px] px-2 py-1.8 rounded-lg border font-bold transition-all cursor-pointer text-center ${
                            isSel
                              ? 'bg-[#1677FF] border-[#1677FF] text-white shadow-3xs font-black'
                              : 'bg-white border-[#E5E7EB] text-[#6B7280] hover:border-[#BAE0FF] hover:text-[#1677FF]'
                          }`}
                        >
                          {tag}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Execution trigger split */}
                <div className="pt-2 grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <button
                    onClick={handleOneClickAIEvaluate}
                    disabled={isEvaluating || !selectedJobId || filteredPool.length === 0}
                    className="w-full bg-[#1677FF] hover:bg-[#0958D9] disabled:opacity-40 disabled:cursor-not-allowed text-white text-xs font-bold py-2.8 rounded-xl flex items-center justify-center space-x-1.5 transition-all cursor-pointer shadow-3xs"
                    title="对目前筛选出的人才进行 AI 智能对齐评分"
                  >
                    {isEvaluating ? (
                      <>
                        <RefreshCw className="h-3.5 w-3.5 animate-spin" />
                        <span>AI 评分筛选中...</span>
                      </>
                    ) : (
                      <>
                        <Sparkles className="h-3.5 w-3.5 animate-pulse" />
                        <span>AI 评分筛选</span>
                      </>
                    )}
                  </button>

                  <button
                    onClick={() => setIsAISorted(!isAISorted)}
                    disabled={isEvaluating || !hasEvaluated}
                    className={`w-full text-xs font-bold py-2.8 rounded-xl flex items-center justify-center space-x-1.5 transition-all cursor-pointer shadow-3xs border ${
                      isAISorted
                        ? 'bg-emerald-50 border-emerald-200 text-emerald-700 hover:bg-emerald-100/50'
                        : 'bg-white border-gray-200 text-gray-700 hover:border-[#1677FF] hover:text-[#1677FF] disabled:opacity-40 disabled:cursor-not-allowed'
                    }`}
                    title={hasEvaluated ? "对当前已完成评估的人才按照 AI 评分高低进行排序" : "请先运行 AI 评分筛选"}
                  >
                    <ArrowDownAZ className="h-3.5 w-3.5" />
                    <span>{isAISorted ? '已按 AI 评分降序' : 'AI 评分排序'}</span>
                  </button>
                </div>

              </div>

            </div>

          </div>

          {/* STEP 3: CANDIDATE RESULTS TABLE (模块6) */}
          <div className="bg-[#FFFFFF] border border-[#E5E7EB] p-5 rounded-3xl shadow-xs space-y-3.5">

            <div className="flex items-center justify-between border-b border-[#E5E7EB] pb-2.5">
              <div className="flex items-center space-x-2">
                <span className="h-5 w-5 rounded-full bg-[#1677FF] text-white flex items-center justify-center font-bold text-xs">3</span>
                <h3 className="font-bold text-xs text-[#1F2937]">结果列表</h3>
              </div>

              <div className="flex items-center space-x-2">
                {hasEvaluated && alignedJobTitle && (
                  <span className="text-xs bg-[#E6F4FF] text-[#1677FF] font-black px-2.5 py-1 rounded-lg border border-[#BAE0FF]">
                    已对齐在招：{alignedJobTitle}
                  </span>
                )}
                <span className="text-xs text-[#6B7280]">
                  展示：<b>{sortedFilteredPool.length}</b> / {candidates.length} 人
                </span>
              </div>
            </div>

            {/* TALENT POOL BATCH ACTION BAR */}
            {selectedPoolCandidateIds.length > 0 && (
              <div className="mb-4 bg-gradient-to-r from-blue-900 via-indigo-900 to-slate-900 text-white p-3.5 px-5 rounded-2xl shadow-lg flex flex-wrap items-center justify-between gap-3 animate-scale-up">
                <div className="flex items-center gap-3">
                  <span className="px-2.5 py-1 bg-blue-500/30 text-blue-200 font-extrabold text-xs rounded-xl border border-blue-400/30">
                    已选中 {selectedPoolCandidateIds.length} 人
                  </span>
                  <span className="text-xs font-bold text-gray-200">人才库统一批量管理：</span>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <button
                    onClick={() => setShowBatchScoreModal(true)}
                    className="px-3 py-1.5 bg-blue-600 hover:bg-blue-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer flex items-center gap-1.5"
                  >
                    <Sparkles className="h-3.5 w-3.5" />
                    <span>多选批量 AI 评分</span>
                  </button>

                  <button
                    onClick={() => setShowBatchClassifyModal(true)}
                    className="px-3 py-1.5 bg-emerald-600 hover:bg-emerald-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer flex items-center gap-1.5"
                  >
                    <Folder className="h-3.5 w-3.5" />
                    <span>多选批量归类</span>
                  </button>

                  <button
                    onClick={openBatchInterview}
                    className="px-3 py-1.5 bg-violet-600 hover:bg-violet-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer flex items-center gap-1.5"
                  >
                    <Video className="h-3.5 w-3.5" />
                    <span>统一推进面试</span>
                  </button>

                  <button
                    onClick={withdrawBatchInterview}
                    className="px-3 py-1.5 bg-white/10 hover:bg-white/20 text-gray-100 font-extrabold text-xs rounded-xl border border-white/20 transition-all cursor-pointer flex items-center gap-1.5"
                    title="撤回所选候选人的最近一次流程推进"
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                    <span>撤回推进</span>
                  </button>

                  <button
                    onClick={() => {
                      alert(`已成功为选中的 ${selectedPoolCandidateIds.length} 位人才打上 AI【高潜重点关注】标记！`);
                      setSelectedPoolCandidateIds([]);
                    }}
                    className="px-3 py-1.5 bg-purple-600 hover:bg-purple-500 text-white font-extrabold text-xs rounded-xl transition-all shadow-xs cursor-pointer"
                  >
                    批量打上标记
                  </button>

                  <button
                    onClick={() => setSelectedPoolCandidateIds([])}
                    className="px-3 py-1.5 bg-white/10 hover:bg-white/20 text-gray-200 font-bold text-xs rounded-xl border border-white/20 transition-all cursor-pointer"
                  >
                    取消选择
                  </button>
                </div>
              </div>
            )}

            {/* High-density structured list */}
            <div className="border border-[#E5E7EB] rounded-2xl overflow-hidden">
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs border-collapse">
                  <thead>
                    <tr className="bg-[#F8FAFC] border-b border-[#E5E7EB] text-[#6B7280] font-bold select-none text-xs uppercase tracking-wider">
                      <th className="p-3.5 pl-4 w-10">
                        <input
                          type="checkbox"
                          checked={sortedFilteredPool.length > 0 && selectedPoolCandidateIds.length === sortedFilteredPool.length}
                          onChange={(e) => {
                            if (e.target.checked) {
                              setSelectedPoolCandidateIds(sortedFilteredPool.map(c => c.id));
                            } else {
                              setSelectedPoolCandidateIds([]);
                            }
                          }}
                          className="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 cursor-pointer"
                        />
                      </th>
                      <th className="p-3.5 pl-2">姓名与学历背景</th>
                      <th className="p-3.5">前任公司与核心职位</th>
                      <th className="p-3.5 text-center">城市</th>
                      <th className="p-3.5 text-center">关联岗位</th>
                      <th className="p-3.5 text-center">工作年限</th>
                      <th className="p-3.5 text-center">AI 匹配得分</th>
                      {hasEvaluated && <th className="p-3.5 text-center">AI 精准推荐结论</th>}
                      <th className="p-3.5">核心优势技术栈</th>
                      <th className="p-3.5 text-right pr-6">操作</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[#E5E7EB] font-medium text-[#1F2937]">
                    {sortedFilteredPool.map(cand => {
                      const dynamicScore = dynamicEvaluations[cand.id]?.score ?? cand.matchScore ?? 0;
                      const dynamicConclusion = dynamicEvaluations[cand.id]?.conclusion ?? '待匹配评估';
                      const isFit = dynamicScore >= 80;
                      const assocPosCount = getCandidateRelations(cand).length;

                      return (
                        <tr key={cand.id} className={`hover:bg-[#F8FAFC]/40 transition-colors ${selectedPoolCandidateIds.includes(cand.id) ? 'bg-blue-50/40' : ''}`}>

                          {/* Checkbox */}
                          <td className="p-3.5 pl-4 w-10">
                            <input
                              type="checkbox"
                              checked={selectedPoolCandidateIds.includes(cand.id)}
                              onChange={(e) => {
                                if (e.target.checked) {
                                  setSelectedPoolCandidateIds(prev => [...prev, cand.id]);
                                } else {
                                  setSelectedPoolCandidateIds(prev => prev.filter(id => id !== cand.id));
                                }
                              }}
                              className="h-3.5 w-3.5 rounded border-gray-300 text-blue-600 focus:ring-blue-500 cursor-pointer"
                            />
                          </td>

                          {/* Name & Academic */}
                          <td className="p-3.5 pl-2">
                            <div
                              onClick={() => handleSelectCandidate(cand)}
                              className="flex items-center space-x-2.5 cursor-pointer group"
                            >
                              {/* Avatar Blue System */}
                              <span className="h-8.5 w-8.5 rounded-full bg-[#3B82F6] text-white flex items-center justify-center font-bold text-xs shrink-0">
                                {cand.avatar}
                              </span>
                              <div>
                                <span className="font-bold text-[#1F2937] group-hover:text-[#1677FF] transition-colors block flex items-center gap-0.5">
                                  <span>{highlightText(cand.name)}</span>
                                  <ArrowUpRight className="h-3 w-3 text-gray-300 group-hover:text-[#1677FF] opacity-0 group-hover:opacity-100 transition-all" />
                                </span>
                                <span className="text-[9.5px] text-[#6B7280] mt-0.5 block font-bold">
                                  {highlightText(cand.education)} {cand.major && <> | {highlightText(cand.major)}</>}
                                </span>
                              </div>
                            </div>
                          </td>

                          {/* Company & Position */}
                          <td className="p-3.5">
                            <div className="space-y-0.5">
                              <span className="font-bold text-[#1F2937] block">
                                {highlightText(cand.lastCompany || '—')}
                              </span>
                              <span className="text-[9.5px] text-[#6B7280] block truncate max-w-[170px]">
                                {highlightText(cand.currentPosition || cand.position.split(' (')[0])}
                              </span>
                            </div>
                          </td>

                          {/* City */}
                          <td className="p-3.5 text-center text-gray-600 font-bold">
                            {cand.city || '上海'}
                          </td>

                          {/* Associated Positions */}
                          <td className="p-3.5 text-center">
                            <button
                              type="button"
                              onClick={() => setAssociatedPositionsCandidate(cand)}
                              className="px-2 py-1 rounded bg-emerald-50 hover:bg-emerald-100 text-emerald-700 font-bold text-xs border border-emerald-200/50 cursor-pointer transition-colors"
                              title="点击查看详细的关联岗位以及各岗位独立匹配进度"
                            >
                              已关联 {assocPosCount} 个岗位
                            </button>
                          </td>

                          {/* Work Years */}
                          <td className="p-3.5 text-center font-mono font-bold text-[#6B7280]">
                            {cand.workYears || 4}年
                          </td>

                          {/* AI Score */}
                          <td className="p-3.5 text-center">
                            <div className="inline-flex flex-col items-center">
                              <span className={`font-mono font-black text-xs px-2 py-0.5 rounded-lg border ${
                                isFit
                                  ? 'bg-emerald-50 text-emerald-700 border-emerald-100'
                                  : 'bg-[#E6F4FF] text-[#1677FF] border-[#BAE0FF]'
                              }`}>
                                {dynamicScore > 0 ? `${dynamicScore}分` : '待解析'}
                              </span>
                              {hasEvaluated && (
                                <span className="text-[7.5px] text-[#1677FF] font-bold mt-0.5 tracking-wider">
                                  [对齐分]
                                </span>
                              )}
                            </div>
                          </td>

                          {/* Dynamic Recommendation Conclusion */}
                          {hasEvaluated && (
                            <td className="p-3.5 text-center">
                              <span className={`px-2 py-0.5 rounded text-[9.5px] font-bold ${getRainbowLabelClass(dynamicConclusion)}`}>
                                {dynamicConclusion}
                              </span>
                            </td>
                          )}

                          {/* Skills Advantage Tags */}
                          <td className="p-3.5">
                            <div className="flex flex-wrap gap-1 max-w-[200px]">
                              {(cand.skills || []).slice(0, 3).map((skill, idx) => {
                                const isMatched = keywordsList.some(kw => skill.toLowerCase().includes(kw.toLowerCase()));
                                return (
                                  <span
                                    key={idx}
                                    className={`font-bold text-[8.5px] px-2 py-0.5 rounded border transition-all ${
                                      isMatched
                                        ? 'bg-yellow-100 border-yellow-200 text-yellow-900 font-black'
                                        : 'bg-[#E6F4FF]/40 text-[#1677FF] border-[#BAE0FF]/30'
                                    }`}
                                  >
                                    {highlightText(skill)}
                                  </span>
                                );
                              })}
                            </div>
                          </td>

                          {/* Operations and Detail entry */}
                          <td className="p-3.5 text-right pr-6 whitespace-nowrap">
                            <div className="inline-flex items-center space-x-1.5">
                              {positions && positions.length > 0 && (
                                <select
                                  onChange={(e) => {
                                    const posId = e.target.value;
                                    if (!posId) return;
                                    const targetPos = positions.find(p => p.id === posId || p.title === posId);
                                    if (targetPos && onUpdateCandidate) {
                                      onUpdateCandidate({
                                        ...cand,
                                        position: targetPos.title,
                                        status: 'resume_review'
                                      });
                                      alert(`已成功将候选人「${cand.name}」添加到招聘岗位：【${targetPos.title}】中！`);
                                    }
                                  }}
                                  defaultValue=""
                                  className="text-xs bg-blue-50 text-blue-700 border border-blue-200 hover:bg-blue-105 px-2.5 py-1.5 rounded-xl font-bold cursor-pointer transition-all outline-none"
                                >
                                  <option value="" disabled>添加到岗位中...</option>
                                  {positions.map(pos => (
                                    <option key={pos.id} value={pos.id}>
                                      {pos.title}
                                    </option>
                                  ))}
                                </select>
                              )}
                              <button
                                onClick={() => handleSelectCandidate(cand)}
                                className="text-xs bg-white border border-[#1677FF] text-[#1677FF] hover:bg-[#E6F4FF]/80 px-3 py-1.5 rounded-xl font-bold transition-all cursor-pointer shadow-3xs"
                              >
                                进入档案
                              </button>
                            </div>
                          </td>

                        </tr>
                      );
                    })}

                    {sortedFilteredPool.length === 0 && (
                      <tr>
                        <td colSpan={15} className="p-12 text-center text-[#6B7280] text-xs font-semibold leading-relaxed">
                          没有符合当前检索与多维筛选条件的储备人才记录。您可以清空筛选条件或调整检索词，以扩展候选人池。
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>

          </div>

      </div>
      )}

      {/* ONE-CLICK IMPORT OR CREATE JOB POSITION MODAL */}
      {showImportModal && (
        <div className="fixed inset-0 bg-black/60 backdrop-blur-xs flex items-center justify-center z-50 p-4">
          <div className="bg-white rounded-3xl border border-gray-150 max-w-md w-full overflow-hidden shadow-2xl animate-scale-up text-xs text-gray-700">
            <div className="px-6 py-4.5 border-b border-gray-100 flex justify-between items-center bg-gray-50/50">
              <h3 className="font-bold text-sm text-gray-900 tracking-tight flex items-center gap-1.5">
                <ArrowUpRight className="h-4.5 w-4.5 text-blue-600 animate-pulse" />
                <span>一键导入岗位 / 新建招聘职位</span>
              </h3>
              <button
                onClick={() => {
                  setShowImportModal(false);
                  setIsCreatingNewJob(false);
                  setImportTargetJobId('');
                  setNewImportJobTitle('');
                  setImportSelectedIds([]);
                }}
                className="p-1 hover:bg-gray-200 rounded-lg text-gray-400 hover:text-black cursor-pointer"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <div className="p-6 space-y-4">
              <div className="bg-blue-50/50 border border-blue-100/50 p-3.5 rounded-2xl flex justify-between items-center">
                <div>
                  <p className="font-semibold text-blue-800">
                    当前备选数：<span className="font-black text-sm text-blue-700">{sortedFilteredPool.length}</span> 人
                  </p>
                  <p className="font-black text-xs text-emerald-700 mt-0.5">
                    已选导入人数：<span>{importSelectedIds.length}</span> 人
                  </p>
                </div>
                <span className="text-[9.5px] bg-emerald-50 text-emerald-700 font-bold border border-emerald-100 px-2 py-1 rounded-lg">
                  及格线过滤已就绪
                </span>
              </div>

              {/* Candidates Selection Checklist with Filters */}
              <div className="space-y-2">
                <div className="flex justify-between items-center">
                  <label className="font-bold text-gray-700">选择要导入的候选人 (默认选择及格线以上)</label>
                  <div className="flex gap-1.5 text-xs">
                    <button
                      type="button"
                      onClick={() => setImportSelectedIds(sortedFilteredPool.map(c => c.id))}
                      className="text-blue-600 hover:underline font-bold"
                    >
                      全选
                    </button>
                    <span className="text-gray-300">|</span>
                    <button
                      type="button"
                      onClick={() => {
                        const passIds = sortedFilteredPool.filter(c => c.matchScore >= 60).map(c => c.id);
                        setImportSelectedIds(passIds);
                      }}
                      className="text-emerald-600 hover:underline font-bold"
                      title="只选择评分在60分及以上的候选人"
                    >
                      仅选及格(≥60分)
                    </button>
                    <span className="text-gray-300">|</span>
                    <button
                      type="button"
                      onClick={() => setImportSelectedIds([])}
                      className="text-red-500 hover:underline font-bold"
                    >
                      清空
                    </button>
                  </div>
                </div>

                <div className="border border-gray-150 rounded-xl max-h-[160px] overflow-y-auto p-2 bg-gray-50/50 space-y-1">
                  {sortedFilteredPool.map(cand => {
                    const isChecked = importSelectedIds.includes(cand.id);
                    const isPass = cand.matchScore >= 60;
                    return (
                      <label
                        key={cand.id}
                        className={`flex items-center justify-between p-2 rounded-lg cursor-pointer transition-colors ${
                          isChecked ? 'bg-white shadow-3xs' : 'hover:bg-white/40'
                        }`}
                      >
                        <div className="flex items-center space-x-2.5">
                          <input
                            type="checkbox"
                            checked={isChecked}
                            onChange={(e) => {
                              if (e.target.checked) {
                                setImportSelectedIds(prev => [...prev, cand.id]);
                              } else {
                                setImportSelectedIds(prev => prev.filter(id => id !== cand.id));
                              }
                            }}
                            className="h-3.5 w-3.5 rounded text-blue-600 border-gray-300 focus:ring-blue-500 cursor-pointer"
                          />
                          <div>
                            <span className="font-bold text-gray-900 block">{cand.name}</span>
                            <span className="text-xs text-gray-400 block font-medium truncate max-w-[180px]">
                              {cand.position} | {cand.experience || '3年'}经验
                            </span>
                          </div>
                        </div>

                        <span className={`px-2 py-0.5 rounded-full text-xs font-black border ${
                          cand.matchScore >= 80
                            ? 'bg-emerald-50 text-emerald-700 border-emerald-100'
                            : cand.matchScore >= 60
                              ? 'bg-amber-50 text-amber-700 border-amber-100/70'
                              : 'bg-red-50 text-red-600 border-red-100/70'
                        }`}>
                          {cand.matchScore}分
                        </span>
                      </label>
                    );
                  })}
                </div>
              </div>

              {/* Mode Selection */}
              <div className="grid grid-cols-2 gap-2 pb-1 pt-1">
                <button
                  type="button"
                  onClick={() => setIsCreatingNewJob(false)}
                  className={`py-2 rounded-xl border text-center font-bold cursor-pointer transition-all ${
                    !isCreatingNewJob
                      ? 'bg-blue-600 text-white border-blue-600'
                      : 'bg-white text-gray-600 border-gray-200 hover:border-blue-300'
                  }`}
                >
                  导入到现有在招岗位
                </button>
                <button
                  type="button"
                  onClick={() => setIsCreatingNewJob(true)}
                  className={`py-2 rounded-xl border text-center font-bold cursor-pointer transition-all ${
                    isCreatingNewJob
                      ? 'bg-blue-600 text-white border-blue-600'
                      : 'bg-white text-gray-600 border-gray-200 hover:border-blue-300'
                  }`}
                >
                  直接新建招聘岗位
                </button>
              </div>

              {!isCreatingNewJob ? (
                /* OPTION A: CHOOSE EXISTING JOB */
                <div className="space-y-2">
                  <label className="font-bold text-gray-700 block">选定目标在招岗位</label>
                  <select
                    value={importTargetJobId}
                    onChange={(e) => setImportTargetJobId(e.target.value)}
                    className="w-full px-3 py-2.5 bg-[#F8FAFC] border border-[#E5E7EB] rounded-xl font-bold text-[#1F2937] outline-none cursor-pointer"
                  >
                    <option value="">-- 请选择现有在招岗位 --</option>
                    {positions.map(pos => (
                      <option key={pos.id} value={pos.id}>
                        {pos.title}
                      </option>
                    ))}
                  </select>
                </div>
              ) : (
                /* OPTION B: CREATE NEW JOB */
                <div className="space-y-2">
                  <label className="font-bold text-gray-700 block">输入新招聘岗位名称 (JD title)</label>
                  <input
                    type="text"
                    placeholder="例如: 资深AI算法专家 (LLM/RAG方向)"
                    value={newImportJobTitle}
                    onChange={(e) => setNewImportJobTitle(e.target.value)}
                    className="w-full px-3 py-2.5 bg-[#F8FAFC] border border-[#E5E7EB] rounded-xl font-bold text-[#1F2937] placeholder-gray-400 outline-none"
                  />
                </div>
              )}

              {/* Action Buttons */}
              <div className="pt-4 border-t border-gray-100 flex justify-end space-x-2">
                <button
                  type="button"
                  onClick={() => {
                    setShowImportModal(false);
                    setIsCreatingNewJob(false);
                    setImportTargetJobId('');
                    setNewImportJobTitle('');
                    setImportSelectedIds([]);
                  }}
                  className="px-4 py-2 bg-gray-100 hover:bg-gray-200 text-gray-700 font-bold rounded-xl cursor-pointer"
                >
                  取消
                </button>
                <button
                  type="button"
                  onClick={() => {
                    const selectedCands = sortedFilteredPool.filter(cand => importSelectedIds.includes(cand.id));
                    if (selectedCands.length === 0) {
                      alert('请先勾选需要导入的目标候选人！');
                      return;
                    }

                    if (!isCreatingNewJob) {
                      // Import to existing job
                      if (!importTargetJobId) {
                        alert('请先选择一个目标在招岗位！');
                        return;
                      }
                      const targetPos = positions.find(p => p.id === importTargetJobId || p.title === importTargetJobId);
                      if (targetPos) {
                        selectedCands.forEach(cand => {
                          if (onUpdateCandidate) {
                            onUpdateCandidate({
                              ...cand,
                              position: targetPos.title,
                              status: 'resume_review'
                            });
                          }
                        });
                        alert(`成功将选定的 ${selectedCands.length} 位候选人一键导入到岗位「${targetPos.title}」并启动招聘流程！`);
                        setShowImportModal(false);
                        setImportTargetJobId('');
                        setImportSelectedIds([]);
                      }
                    } else {
                      // Create new job & import
                      if (!newImportJobTitle.trim()) {
                        alert('请输入新的招聘岗位名称！');
                        return;
                      }
                      const newPosId = 'pos_' + Date.now();
                      const newPos: JobPosition = {
                        id: newPosId,
                        title: newImportJobTitle.trim(),
                        department: '技术部',
                        location: '北京',
                        type: '全职',
                        salary: '20k-40k',
                        status: '招募中',
                        applicantsCount: selectedCands.length,
                        publishDate: new Date().toISOString().split('T')[0],
                        headcount: 1,
                        recruitingStages: ['HR简历筛选', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职']
                      };
                      if (onAddPosition) {
                        onAddPosition(newPos);
                      }
                      selectedCands.forEach(cand => {
                        if (onUpdateCandidate) {
                          onUpdateCandidate({
                            ...cand,
                            position: newPos.title,
                            status: 'resume_review'
                          });
                        }
                      });
                      alert(`成功新建岗位「${newPos.title}」并将选定的 ${selectedCands.length} 位候选人导入并启动招聘流程！`);
                      setShowImportModal(false);
                      setNewImportJobTitle('');
                      setIsCreatingNewJob(false);
                      setImportSelectedIds([]);
                    }
                  }}
                  className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white font-bold rounded-xl cursor-pointer shadow-sm"
                >
                  确认并开始导入
                </button>
              </div>

            </div>
          </div>
        </div>
      )}

      {/* 候选人多岗位关联详情模态框 */}
      {associatedPositionsCandidate && (
        <div className="fixed inset-0 bg-black/60 backdrop-blur-xs flex items-center justify-center z-50 p-4">
          <div className="bg-white rounded-3xl border border-gray-150 max-w-4xl w-full overflow-hidden shadow-2xl animate-scale-up">
            <div className="px-6 py-4.5 border-b border-gray-100 flex justify-between items-center bg-gray-50/50">
              <div>
                <h3 className="font-bold text-sm text-gray-900 tracking-tight flex items-center gap-1.5">
                  <span className="h-2 w-2 rounded-full bg-emerald-500 animate-pulse" />
                  <span>【{associatedPositionsCandidate.name}】的跨岗位关联与多端智筛历史</span>
                </h3>
                <p className="text-xs text-gray-400 mt-1">此人在不同在招岗位下的投递评估是完全隔离的，有效避免交叉决策污染。</p>
              </div>
              <button
                onClick={() => setAssociatedPositionsCandidate(null)}
                className="p-1 hover:bg-gray-200 rounded-lg text-gray-400 hover:text-black cursor-pointer"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <div className="p-6 space-y-4">
              <div className="bg-blue-50/50 border border-blue-100/50 p-4 rounded-2xl flex items-center justify-between">
                <div>
                  <p className="font-bold text-xs text-blue-900">
                    人才主档案全局状态：
                    <span className="bg-blue-100 text-blue-800 px-2 py-0.5 rounded-lg text-xs font-black ml-1.5">
                      {associatedPositionsCandidate.globalStatus || '可联系'}
                    </span>
                  </p>
                  <p className="text-xs text-gray-500 mt-1 font-semibold">全局状态包括：可联系、已入职、暂不考虑、黑名单、信息不完整等，由 HR 统一维护。</p>
                </div>
                <div className="text-right text-xs text-gray-400 font-semibold">
                  <p>电话：{associatedPositionsCandidate.phone}</p>
                  <p className="mt-0.5">邮箱：{associatedPositionsCandidate.email}</p>
                </div>
              </div>

              <div className="border border-gray-150 rounded-2xl overflow-hidden">
                <table className="w-full text-left text-xs border-collapse">
                  <thead>
                    <tr className="bg-gray-50 text-gray-500 font-bold text-[9.5px] uppercase select-none border-b border-gray-150">
                      <th className="p-3.5 pl-5">在招岗位</th>
                      <th className="p-3.5">部门</th>
                      <th className="p-3.5">地点</th>
                      <th className="p-3.5 text-center">AI 评分</th>
                      <th className="p-3.5 text-center">匹配度</th>
                      <th className="p-3.5 text-center">流程状态</th>
                      <th className="p-3.5">岗位负责人</th>
                      <th className="p-3.5 text-right pr-5">更新时间</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-gray-100 font-bold text-gray-700">
                    {getCandidateRelations(associatedPositionsCandidate).map((rel, idx) => (
                      <tr key={idx} className="hover:bg-gray-50/40">
                        <td className="p-3.5 pl-5 text-gray-950">{rel.positionTitle}</td>
                        <td className="p-3.5 text-gray-500">{rel.department}</td>
                        <td className="p-3.5 text-gray-500">{rel.location}</td>
                        <td className="p-3.5 text-center">
                          <span className={`px-2 py-0.5 rounded text-xs font-black ${
                            rel.aiScore >= 80
                              ? 'bg-emerald-50 text-emerald-700'
                              : rel.aiScore >= 60
                                ? 'bg-amber-50 text-amber-700'
                                : 'bg-red-50 text-red-700'
                          }`}>
                            {rel.aiScore}分
                          </span>
                        </td>
                        <td className="p-3.5 text-center font-mono text-gray-600">{rel.matchRate}%</td>
                        <td className="p-3.5 text-center">
                          <span className={`px-2.5 py-0.5 rounded-full text-xs font-black border ${
                            rel.stageStatus === 'Offer' || rel.stageStatus === '待入职'
                              ? 'bg-emerald-50 text-emerald-700 border-emerald-100'
                              : rel.stageStatus === '已淘汰'
                                ? 'bg-red-50 text-red-600 border-red-100'
                                : 'bg-blue-50 text-blue-700 border-blue-100'
                          }`}>
                            {rel.stageStatus}
                          </span>
                        </td>
                        <td className="p-3.5 text-gray-600">{rel.owner}</td>
                        <td className="p-3.5 text-right pr-5 font-mono text-gray-400 text-xs">{rel.updatedTime}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            <div className="px-6 py-4 border-t border-gray-100 flex justify-end bg-gray-50/50">
              <button
                onClick={() => setAssociatedPositionsCandidate(null)}
                className="px-4 py-2 bg-gray-900 hover:bg-black text-white font-bold rounded-xl text-xs cursor-pointer shadow-sm"
              >
                关闭窗口
              </button>
            </div>
          </div>
        </div>
      )}

      {showBatchInterviewModal && (
        <div className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-3xl max-w-xl w-full shadow-2xl border border-gray-100 overflow-hidden animate-scale-up">
            <div className="bg-gradient-to-r from-violet-700 to-indigo-800 p-5 text-white flex items-center justify-between">
              <div className="flex items-center gap-2.5"><BriefcaseBusiness className="h-5 w-5"/><h3 className="font-extrabold text-base">人才库统一推进面试</h3></div>
              <button onClick={() => setShowBatchInterviewModal(false)} className="text-white/70 hover:text-white text-lg font-bold p-1">✕</button>
            </div>
            <div className="p-6 space-y-4 text-xs">
              <div className={`rounded-2xl border p-3 ${selectedJobId ? 'border-blue-100 bg-blue-50 text-blue-800' : 'border-amber-200 bg-amber-50 text-amber-800'}`}>
                {selectedJobId
                  ? `你当前是从岗位筛选场景进入，系统已默认使用所选岗位推进；如需更换，可在下方重新选择。`
                  : '人才库本身不是招聘流程入口。推进面试前必须先绑定岗位；没有岗位时系统不会猜测流程。'}
              </div>
              <div>
                <label className="mb-1.5 block font-bold text-gray-700">推进岗位 <span className="text-rose-500">*</span></label>
                <select value={batchTargetJobId} onChange={(event) => setBatchTargetJobId(event.target.value)} className="w-full rounded-xl border border-gray-250 bg-white p-3 font-bold text-gray-800 outline-none focus:border-violet-500">
                  <option value="">请选择岗位后再推进</option>
                  {positions.filter((position) => position.status !== '已结束').map((position) => <option key={position.id} value={position.id}>{position.title} · {position.department}</option>)}
                </select>
              </div>
              {batchTargetJobId && (() => {
                const target = positions.find((position) => position.id === batchTargetJobId);
                if (!target) return null;
                return <div className="rounded-2xl border border-slate-200 bg-slate-50 p-3">
                  <p className="font-black text-slate-900">将使用该岗位的招聘流程</p>
                  <div className="mt-2 flex flex-wrap gap-1.5">{expandRecruitingStagesForRuntime(target.recruitingStages || []).map((stage, index, flow) => <React.Fragment key={`${stage}-${index}`}><span className="rounded-lg bg-white px-2 py-1 font-bold text-slate-600 border border-slate-200">{stage}</span>{index < flow.length - 1 && <span className="self-center text-slate-300">→</span>}</React.Fragment>)}</div>
                </div>;
              })()}
              <div className="rounded-2xl border border-gray-200 p-3">
                <p className="font-black text-gray-900">本次共选择 {selectedPoolCandidateIds.length} 位候选人</p>
                <p className="mt-1 leading-5 text-gray-500">确认后会统一完成“绑定岗位 + 简历筛选通过 + 进入该岗位第一个面试节点”。每个人仍生成自己的候选人选时链接。</p>
              </div>
              <div className="flex justify-end gap-3 pt-3 border-t border-gray-100">
                <button onClick={() => setShowBatchInterviewModal(false)} className="px-4 py-2 bg-gray-100 text-gray-700 font-bold rounded-xl">取消</button>
                <button onClick={confirmBatchInterview} disabled={!batchTargetJobId} className="px-5 py-2 bg-violet-600 hover:bg-violet-700 disabled:bg-gray-300 text-white font-extrabold rounded-xl flex items-center gap-1.5"><Video className="h-3.5 w-3.5"/>确认统一推进面试</button>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* 多选批量 AI 评分弹窗 */}
      {showBatchScoreModal && (
        <div className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-3xl max-w-xl w-full shadow-2xl border border-gray-100 overflow-hidden animate-scale-up">
            <div className="bg-gradient-to-r from-blue-900 to-indigo-900 p-5 text-white flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <Sparkles className="h-5 w-5 text-amber-300" />
                <h3 className="font-extrabold text-base">人才库多选批量 AI 综合评分</h3>
              </div>
              <button
                onClick={() => setShowBatchScoreModal(false)}
                className="text-white/70 hover:text-white text-lg font-bold p-1 cursor-pointer"
              >
                ✕
              </button>
            </div>

            <div className="p-6 space-y-4">
              <div className="text-xs text-gray-600 bg-blue-50 p-3 rounded-xl border border-blue-100">
                系统将基于岗位任职要求与行业技能模型，对选中的 <span className="font-extrabold text-blue-900">{selectedPoolCandidateIds.length} 位候选人</span> 进行多维 AI 人效比与胜任力重新打分：
              </div>

              <div className="max-h-60 overflow-y-auto space-y-2 border border-gray-150 rounded-2xl p-3 bg-gray-50/50">
                {selectedPoolCandidateIds.map(id => {
                  const cand = candidates.find(c => c.id === id);
                  if (!cand) return null;
                  return (
                    <div key={id} className="bg-white p-2.5 rounded-xl border border-gray-200 flex items-center justify-between text-xs">
                      <div>
                        <span className="font-bold text-gray-900 mr-2">{cand.name}</span>
                        <span className="text-gray-500">{cand.position || '资深工程师'} | {cand.education || '本科'}</span>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className="text-xs text-gray-400">预估评分：</span>
                        <span className="font-black text-emerald-600 font-mono text-sm">88~95分</span>
                      </div>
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
                    alert(`已成功完成对 ${selectedPoolCandidateIds.length} 位候选人的批量 AI 胜任力评估与评分更新！`);
                    setShowBatchScoreModal(false);
                    setSelectedPoolCandidateIds([]);
                  }}
                  className="px-5 py-2 bg-blue-600 hover:bg-blue-700 text-white font-extrabold text-xs rounded-xl shadow-md cursor-pointer flex items-center gap-1.5"
                >
                  <Sparkles className="h-3.5 w-3.5" />
                  <span>一键启动批量 AI 重新打分</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* 多选批量归类弹窗 */}
      {showBatchClassifyModal && (
        <div className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-3xl max-w-md w-full shadow-2xl border border-gray-100 overflow-hidden animate-scale-up">
            <div className="bg-gradient-to-r from-emerald-800 to-teal-900 p-5 text-white flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Folder className="h-5 w-5 text-emerald-300" />
                <h3 className="font-extrabold text-base">多选批量归类与分类归档</h3>
              </div>
              <button
                onClick={() => setShowBatchClassifyModal(false)}
                className="text-white/70 hover:text-white text-lg font-bold p-1 cursor-pointer"
              >
                ✕
              </button>
            </div>

            <div className="p-6 space-y-4 text-xs">
              <div>
                <label className="font-bold text-gray-700 mb-1.5 block">选择归类到的现有岗位：</label>
                <select
                  value={selectedClassifyFolder}
                  onChange={e => setSelectedClassifyFolder(e.target.value)}
                  className="w-full bg-white border border-gray-300 rounded-xl p-2.5 font-bold text-gray-800 focus:ring-2 focus:ring-emerald-500/20 focus:outline-none cursor-pointer"
                >
                  {positions.length > 0 ? (
                    positions.map(p => (
                      <option key={p.id} value={p.title}>
                        💼 {p.title} ({p.department || '核心业务部'})
                      </option>
                    ))
                  ) : (
                    <>
                      <option value="高级算法工程师 (北京)">💼 高级算法工程师 (北京)</option>
                      <option value="资深前端开发工程师 (上海)">💼 资深前端开发工程师 (上海)</option>
                      <option value="全栈架构师 (杭州)">💼 全栈架构师 (杭州)</option>
                      <option value="AI 智能产品总监 (深圳)">💼 AI 智能产品总监 (深圳)</option>
                    </>
                  )}
                </select>
              </div>

              <div className="text-gray-500 bg-emerald-50/80 p-3 rounded-xl border border-emerald-100">
                将选中的 <span className="font-extrabold text-emerald-900">{selectedPoolCandidateIds.length} 位候选人</span> 统一归类关联至岗位【{selectedClassifyFolder}】，同步开启招聘匹配流程。
              </div>

              <div className="flex justify-end gap-3 pt-3 border-t border-gray-100">
                <button
                  onClick={() => setShowBatchClassifyModal(false)}
                  className="px-4 py-2 bg-gray-100 hover:bg-gray-200 text-gray-700 font-bold text-xs rounded-xl cursor-pointer"
                >
                  取消
                </button>
                <button
                  onClick={() => {
                    if (onUpdateCandidate && onSetCandidates) {
                      onSetCandidates(prev => prev.map(c => {
                        if (selectedPoolCandidateIds.includes(c.id)) {
                          return { ...c, position: selectedClassifyFolder, status: 'resume_review' };
                        }
                        return c;
                      }));
                    }
                    alert(`已成功将 ${selectedPoolCandidateIds.length} 位候选人批量归类关联至岗位【${selectedClassifyFolder}】！`);
                    setShowBatchClassifyModal(false);
                    setSelectedPoolCandidateIds([]);
                  }}
                  className="px-5 py-2 bg-emerald-600 hover:bg-emerald-700 text-white font-extrabold text-xs rounded-xl shadow-md cursor-pointer"
                >
                  确认批量归类到岗位
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

    </div>
  );
}
