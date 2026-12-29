/* 招聘演示副本，已适配虚构数据与本地运行。 */
import React, { useState, useEffect, useMemo } from 'react';
import {
  Search,
  Filter,
  RefreshCw,
  Upload,
  Layers,
  X,
  Check,
  AlertTriangle,
  ChevronRight,
  FileText,
  Sparkles,
  ArrowLeft,
  ChevronDown,
  MessageSquare,
  Sparkle,
  Settings,
  FolderPlus,
  Send,
  Sliders,
  CheckCircle2,
  XCircle,
  HelpCircle,
  Clock,
  Briefcase,
  Play,
  Settings2,
  CheckCircle,
  TrendingUp,
  AlertCircle,
  SlidersHorizontal,
  RotateCcw,
  Folder,
  Video,
  Bell,
  GitBranch
} from 'lucide-react';
import { Candidate, JobPosition } from '../types';
import { RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY } from './ai-interview/interview-data';
import { advanceCandidatesToInterview, withdrawCandidatesLastProgress } from './ai-interview/batch-interview-utils';
import {
  normalizeRecruitingStageConfigs,
  readDefaultRecruitingFlowTemplateId,
  readRecruitingFlowTemplates,
  RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT,
  RecruitingFlowTemplate
} from './ai-interview/recruiting-flow-template-utils';
import {
  readDefaultResumeTemplateId,
  readResumeTemplates,
  RESUME_TEMPLATES_CHANGED_EVENT,
  ResumeTemplate
} from './ai-interview/resume-template-utils';
import RecruitingFlowTemplateSettings from './ai-interview/recruiting-flow-template-settings';

interface ResumeCenterViewProps {
  candidates: Candidate[];
  positions: JobPosition[];
  onAddCandidate: (cand: Candidate) => void;
  onSetCandidates: React.Dispatch<React.SetStateAction<Candidate[]>>;
  onSelectCandidate: (cand: Candidate) => void;
  showSyncLoader: boolean;
  onTriggerSyncAnimation: () => void;
  showSingleUpload: boolean;
  onSetSingleUpload: (val: boolean) => void;
  showBulkUpload: boolean;
  onSetBulkUpload: (val: boolean) => void;
  initialFilter: any;
  onClearFilter: () => void;
  onAddPosition: (pos: JobPosition) => void;
  onUpdatePositions: React.Dispatch<React.SetStateAction<JobPosition[]>>;
  bulkQueue: { name: string; size: string; progress: number; status: 'waiting' | 'uploading' | 'parsing' | 'success' }[];
  onSetBulkQueue: React.Dispatch<React.SetStateAction<{ name: string; size: string; progress: number; status: 'waiting' | 'uploading' | 'parsing' | 'success' }[]>>;
  isBulkProcessing: boolean;
  onSetIsBulkProcessing: (val: boolean) => void;
  bulkImportState: 'idle' | 'importing' | 'completed';
  onSetBulkImportState: (val: 'idle' | 'importing' | 'completed') => void;
  isAiAnalysisEnabled: boolean;
  onSetIsAiAnalysisEnabled: (val: boolean) => void;
  onStartBulkProcess: (positionTitle: string) => void;
  onOpenNotifications?: () => void;
  unreadNotificationCount?: number;
}

export default function ResumeCenterView({
  candidates,
  positions,
  onAddCandidate,
  onSetCandidates,
  onSelectCandidate,
  showSyncLoader,
  onTriggerSyncAnimation,
  showSingleUpload,
  onSetSingleUpload,
  showBulkUpload,
  onSetBulkUpload,
  initialFilter,
  onClearFilter,
  onAddPosition,
  onUpdatePositions,
  bulkQueue,
  onSetBulkQueue,
  isBulkProcessing,
  onSetIsBulkProcessing,
  bulkImportState,
  onSetBulkImportState,
  isAiAnalysisEnabled,
  onSetIsAiAnalysisEnabled,
  onStartBulkProcess,
  onOpenNotifications,
  unreadNotificationCount = 0
}: ResumeCenterViewProps) {

  // 1. PRIMARY VIEW CONTROLLER: null is positions catalog table, id is specific position candidate screening view
  const [selectedPositionId, setSelectedPositionId] = useState<string | null>(null);
  const [showJdDetail, setShowJdDetail] = useState(false);
  const [showTransferModal, setShowTransferModal] = useState(false);
  const [candidateToTransfer, setCandidateToTransfer] = useState<Candidate | null>(null);
  const [selectedFolderId, setSelectedFolderId] = useState('all');

  // Job positions search, filter, and pagination states
  const [jobSearchQuery, setJobSearchQuery] = useState('');
  const [jobDeptFilter, setJobDeptFilter] = useState('all');
  const [jobStatusFilter, setJobStatusFilter] = useState('all');
  const [jobCurrentPage, setJobCurrentPage] = useState(1);
  const jobPageSize = 5;

  // 2. ACTIVE POSITION SETTINGS DRAWER
  const [activeSettingsPos, setActiveSettingsPos] = useState<JobPosition | null>(null);
  const [settingsTab, setSettingsTab] = useState<'jd' | 'portrait' | 'rules' | 'prompts' | 'process'>('jd');
  const [showTemplateLibrary, setShowTemplateLibrary] = useState(false);
  const [flowTemplates, setFlowTemplates] = useState<RecruitingFlowTemplate[]>(() => readRecruitingFlowTemplates());
  const [resumeTemplates, setResumeTemplates] = useState<ResumeTemplate[]>(() => readResumeTemplates());
  const [selectedFlowTemplateId, setSelectedFlowTemplateId] = useState(() => readDefaultRecruitingFlowTemplateId());
  const [selectedResumeTemplateId, setSelectedResumeTemplateId] = useState(() => readDefaultResumeTemplateId());
  const [selectedScreenCandidateIds, setSelectedScreenCandidateIds] = useState<string[]>([]);
  const [showUnifiedInterviewModal, setShowUnifiedInterviewModal] = useState(false);
  const [unifiedTargetPositionId, setUnifiedTargetPositionId] = useState<string>('');

  // 3. SELECTION REACTIVITY FROM HOMEPAGE OR NOTIFICATION
  useEffect(() => {
    if (initialFilter) {
      if (typeof initialFilter === 'object' && initialFilter.type) {
        if (initialFilter.type === 'parseStatus') {
          setSelectedPositionId('all');
          setParseStatusFilter(initialFilter.value);
        } else if (initialFilter.type === 'aiScore_80') {
          setSelectedPositionId('all');
          setConclusionFilter('fit');
        } else if (positions && positions.length > 0) {
          setSelectedPositionId(positions[0].id);
        }
      } else if (typeof initialFilter === 'string') {
        const foundPos = positions.find(p => p.id === initialFilter || p.title.includes(initialFilter));
        if (foundPos) {
          setSelectedPositionId(foundPos.id);
        }
      }
    }
  }, [initialFilter, positions]);

  // 4. ADD NEW POSITION LOCAL FORM STATE
  const [isAddingPosition, setIsAddingPosition] = useState(false);
  const [newPosTitle, setNewPosTitle] = useState('');
  const [newPosDept, setNewPosDept] = useState('研发中心');
  const [newPosHeadcount, setNewPosHeadcount] = useState('2');
  const [newPosSalary, setNewPosSalary] = useState('25k - 40k');
  const [newFlowTemplateId, setNewFlowTemplateId] = useState(() => readDefaultRecruitingFlowTemplateId());
  const [newResumeTemplateId, setNewResumeTemplateId] = useState(() => readDefaultResumeTemplateId());

  useEffect(() => {
    const syncFlowTemplates = () => {
      const next = readRecruitingFlowTemplates();
      setFlowTemplates(next);
      setNewFlowTemplateId((current) => next.some((item) => item.id === current) ? current : readDefaultRecruitingFlowTemplateId());
    };
    const syncResumeTemplates = () => {
      const next = readResumeTemplates();
      setResumeTemplates(next);
      setNewResumeTemplateId((current) => next.some((item) => item.id === current) ? current : readDefaultResumeTemplateId());
    };
    window.addEventListener(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, syncFlowTemplates);
    window.addEventListener(RESUME_TEMPLATES_CHANGED_EVENT, syncResumeTemplates);
    return () => {
      window.removeEventListener(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, syncFlowTemplates);
      window.removeEventListener(RESUME_TEMPLATES_CHANGED_EVENT, syncResumeTemplates);
    };
  }, []);

  // 5. CANDIDATE FILTER STATES FOR SELECTED POSITION (PARITY WITH CORPORATE TALENT POOL)
  const [keywordsQuery, setKeywordsQuery] = useState('');
  const [keywordsMatchMode, setKeywordsMatchMode] = useState<'AND' | 'OR'>('OR');

  const [showBasicFilters, setShowBasicFilters] = useState(true);
  const [showMoreFilters, setShowMoreFilters] = useState(false);

  const [channelFilter, setChannelFilter] = useState<string[]>([]);
  const [jobSeekingStatusFilter, setJobSeekingStatusFilter] = useState<string[]>([]);
  const [recentActivityFilter, setRecentActivityFilter] = useState<string>('all');
  const [recentUpdateFilter, setRecentUpdateFilter] = useState<string>('all');
  const [expectedCityFilter, setExpectedCityFilter] = useState<string[]>([]);
  const [currentCityFilter, setCurrentCityFilter] = useState<string[]>([]);
  const [experienceFilter, setExperienceFilter] = useState<string[]>([]);
  const [positionQuery, setPositionQuery] = useState('');

  const [lastCompanyQuery, setLastCompanyQuery] = useState('');
  const [historyCompanyQuery, setHistoryCompanyQuery] = useState('');
  const [positionLevelFilter, setPositionLevelFilter] = useState<string[]>([]);
  const [industryFilter, setIndustryFilter] = useState('');
  const [managementExperienceFilter, setManagementExperienceFilter] = useState<boolean | null>(null);
  const [skillsQuery, setSkillsQuery] = useState('');
  const [projectQuery, setProjectQuery] = useState('');
  const [certificatesQuery, setCertificatesQuery] = useState('');
  const [languageQuery, setLanguageQuery] = useState('');
  const [salaryMin, setSalaryMin] = useState<number | "">("");
  const [salaryMax, setSalaryMax] = useState<number | "">("");
  const [availabilityFilter, setAvailabilityFilter] = useState<string[]>([]);
  const [jobTypeFilter, setJobTypeFilter] = useState<string[]>([]);
  const [flowStatusFilter, setFlowStatusFilter] = useState<string[]>([]);
  const [dupCheckFilter, setDupCheckFilter] = useState<string[]>([]);
  const [degreeFilterArray, setDegreeFilterArray] = useState<string[]>([]);
  const [parseStatusFilter, setParseStatusFilter] = useState<string>('all');
  const [conclusionFilter, setConclusionFilter] = useState<string>('all');

  const [isContactedFilter, setIsContactedFilter] = useState<boolean | null>(null);
  const [isRecommendedFilter, setIsRecommendedFilter] = useState<boolean | null>(null);
  const [hasInterviewHistoryFilter, setHasInterviewHistoryFilter] = useState<boolean | null>(null);
  const [ageFilter, setAgeFilter] = useState<string[]>([]);
  const [genderFilter, setGenderFilter] = useState<string | null>(null);
  const [schoolTagFilter, setSchoolTagFilter] = useState<string[]>([]);

  // 6. PROMPT SCREENING FOCUS INPUT
  const [aiPromptFilterValue, setAiPromptFilterValue] = useState('');
  const [badCasePrompt, setBadCasePrompt] = useState<{ prompt: string; generatedAt?: string; sourceEventIds?: string[] } | null>(() => {
    try { const raw=localStorage.getItem(RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY); return raw?JSON.parse(raw):null; } catch { return null; }
  });
  useEffect(() => {
    const syncBadCasePrompt = () => {
      try { const raw=localStorage.getItem(RESUME_SCREENING_BAD_CASE_PROMPT_STORAGE_KEY); setBadCasePrompt(raw?JSON.parse(raw):null); } catch { setBadCasePrompt(null); }
    };
    window.addEventListener('storage', syncBadCasePrompt);
    window.addEventListener('s-ai-interview:badcase-prompt-updated', syncBadCasePrompt as EventListener);
    return () => { window.removeEventListener('storage', syncBadCasePrompt); window.removeEventListener('s-ai-interview:badcase-prompt-updated', syncBadCasePrompt as EventListener); };
  }, []);
  const [isAiSorting, setIsAiSorting] = useState(false);
  const [isAiFiltering, setIsAiFiltering] = useState(false);

  // Dynamic AI evaluation results map
  const [dynamicAIEvaluations, setDynamicAIEvaluations] = useState<Record<string, {
    score: number;
    conclusion: string;
    reasons: string[];
    risks: string[];
    questions: string[];
  }>>({});
  const [hasAiEvaluated, setHasAiEvaluated] = useState(false);

  // 7. SINGLE / BULK UPLOAD QUEUE STATES
  const [uploadState, setUploadState] = useState<'idle' | 'uploading' | 'parsing' | 'success'>('idle');
  const [uploadedName, setUploadedName] = useState('');

  // Helper to resolve specific active position object
  const activePosition = positions.find(p => p.id === selectedPositionId);

  const openUnifiedInterview = () => {
    setUnifiedTargetPositionId(activePosition?.id || (selectedPositionId && selectedPositionId !== 'all' ? selectedPositionId : ''));
    setShowUnifiedInterviewModal(true);
  };

  const confirmUnifiedInterview = () => {
    const targetPosition = positions.find((position) => position.id === unifiedTargetPositionId);
    if (!targetPosition) {
      alert('请先选择要推进的岗位。候选人必须绑定岗位后，系统才能读取正确的招聘流程。');
      return;
    }
    const selectedCandidates = candidates.filter((candidate) => selectedScreenCandidateIds.includes(candidate.id));
    if (!selectedCandidates.length) return;
    const result = advanceCandidatesToInterview(selectedCandidates, targetPosition, activePosition ? '岗位管理筛选结果' : '岗位管理');
    const updates = new Map(result.updatedCandidates.map((candidate) => [candidate.id, candidate]));
    onSetCandidates((previous) => previous.map((candidate) => updates.get(candidate.id) || candidate));
    alert(`已将 ${result.updatedCandidates.length} 位候选人按岗位【${targetPosition.title}】统一推进到【${result.targetStage}】。后续可在“AI面试 → 面试流程”查看、处理或撤回。`);
    setSelectedScreenCandidateIds([]);
    setShowUnifiedInterviewModal(false);
  };

  const withdrawUnifiedInterview = () => {
    const selectedCandidates = candidates.filter((candidate) => selectedScreenCandidateIds.includes(candidate.id));
    if (!selectedCandidates.length) return;
    const result = withdrawCandidatesLastProgress(selectedCandidates);
    const updates = new Map(result.updatedCandidates.map((candidate) => [candidate.id, candidate]));
    onSetCandidates((previous) => previous.map((candidate) => updates.get(candidate.id) || candidate));
    alert(result.withdrawn ? `已撤回 ${result.withdrawn} 位候选人的最近一次推进。` : '所选候选人暂无可撤回的推进记录。');
    setSelectedScreenCandidateIds([]);
  };


  // Syncing Trigger Handler
  const handleTriggerSyncCloud = () => {
    onTriggerSyncAnimation();
  };

  // Switch to screen candidates for selected position
  const handleSelectPosition = (posId: string) => {
    setSelectedPositionId(posId);
    setSelectedScreenCandidateIds([]);
    setUnifiedTargetPositionId(posId === 'all' ? '' : posId);

    // Reset all filters
    setKeywordsQuery('');
    setKeywordsMatchMode('OR');
    setChannelFilter([]);
    setJobSeekingStatusFilter([]);
    setRecentActivityFilter('all');
    setRecentUpdateFilter('all');
    setExpectedCityFilter([]);
    setCurrentCityFilter([]);
    setExperienceFilter([]);
    setPositionQuery('');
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
    setFlowStatusFilter([]);
    setDupCheckFilter([]);
    setDegreeFilterArray([]);
    setParseStatusFilter('all');
    setConclusionFilter('all');

    setIsContactedFilter(null);
    setIsRecommendedFilter(null);
    setHasInterviewHistoryFilter(null);
    setAgeFilter([]);
    setGenderFilter(null);
    setSchoolTagFilter([]);

    setAiPromptFilterValue('');
    setIsAiSorting(false);
    setHasAiEvaluated(false);
    setDynamicAIEvaluations({});
  };

  // Helper keywords parsed list
  const keywordsList = useMemo(() => {
    if (!keywordsQuery.trim()) return [];
    return keywordsQuery
      .split(/[\s,，]+/)
      .map(kw => kw.trim())
      .filter(kw => kw.length > 0);
  }, [keywordsQuery]);

  // Active basic/advanced filter count calculations
  const activeBasicFilterCount = useMemo(() => {
    let count = 0;
    if (channelFilter.length > 0) count++;
    if (jobSeekingStatusFilter.length > 0) count++;
    if (recentActivityFilter !== 'all') count++;
    if (recentUpdateFilter !== 'all') count++;
    if (expectedCityFilter.length > 0) count++;
    if (currentCityFilter.length > 0) count++;
    if (experienceFilter.length > 0) count++;
    if (positionQuery !== '') count++;
    return count;
  }, [channelFilter, jobSeekingStatusFilter, recentActivityFilter, recentUpdateFilter, expectedCityFilter, currentCityFilter, experienceFilter, positionQuery]);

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
    if (jobTypeFilter.length > 0) count++;
    if (flowStatusFilter.length > 0) count++;
    if (dupCheckFilter.length > 0) count++;
    if (degreeFilterArray.length > 0) count++;
    if (parseStatusFilter !== 'all') count++;
    if (conclusionFilter !== 'all') count++;
    if (isContactedFilter !== null) count++;
    if (isRecommendedFilter !== null) count++;
    if (hasInterviewHistoryFilter !== null) count++;
    if (ageFilter.length > 0) count++;
    if (genderFilter !== null) count++;
    if (schoolTagFilter.length > 0) count++;
    return count;
  }, [
    lastCompanyQuery, historyCompanyQuery, positionLevelFilter, industryFilter,
    managementExperienceFilter, skillsQuery, projectQuery, certificatesQuery,
    languageQuery, salaryMin, salaryMax, availabilityFilter, jobTypeFilter,
    flowStatusFilter, dupCheckFilter, degreeFilterArray, parseStatusFilter, conclusionFilter,
    isContactedFilter, isRecommendedFilter, hasInterviewHistoryFilter, ageFilter, genderFilter, schoolTagFilter
  ]);

  // Wrapper for onSelectCandidate that attaches dynamic evaluations if they exist
  const handleSelectCandidate = (cand: Candidate) => {
    if (hasAiEvaluated && dynamicAIEvaluations[cand.id]) {
      const dynamicEval = dynamicAIEvaluations[cand.id];
      const evalContext = {
        totalScore: dynamicEval.score,
        jobMatchScore: dynamicEval.score,
        skillScore: Math.round(dynamicEval.score * 0.95),
        experienceScore: Math.round(dynamicEval.score * 0.98),
        industryScore: Math.round(dynamicEval.score * 0.92),
        stabilityScore: 85,
        potentialScore: 90,
        riskDeduction: 0,
        conclusion: dynamicEval.conclusion as any,
        recommendationReasons: dynamicEval.reasons,
        riskWarnings: dynamicEval.risks,
        suggestedQuestions: dynamicEval.questions,
        evidenceSources: ["AI 智筛重点Prompt实时打分及排序"],
        generatedAt: new Date().toLocaleDateString() + ' ' + new Date().toLocaleTimeString(),
        modelVersion: '本地模拟评分'
      };
      onSelectCandidate({
        ...cand,
        matchScore: dynamicEval.score,
        aiEvaluation: evalContext
      });
      return;
    }
    onSelectCandidate(cand);
  };

  // Run AI Intelligent Matching against server-side endpoint
  const handleRunAiMatching = async () => {
    const combinedScreeningPrompt = [aiPromptFilterValue.trim(), badCasePrompt?.prompt?.trim()].filter(Boolean).join('\n\n【简历不通过样本反馈】\n');
    if (!combinedScreeningPrompt) {
      alert("请输入岗位要求的筛查提示词，或先积累简历不通过样本。");
      return;
    }

    setIsAiFiltering(true);
    try {
      // Filter candidates down to those matching the active position
      const candidatesForEvaluation = candidates.filter(cand => {
        if (selectedPositionId && selectedPositionId !== 'all') {
          return cand.position === activePosition?.title;
        }
        return true;
      });

      const response = await fetch("/api/ai/score-resumes", {
        method: "POST",
        headers: {
          "Content-Type": "application/json"
        },
        body: JSON.stringify({
          prompt: combinedScreeningPrompt,
          candidates: candidatesForEvaluation
        })
      });

      if (!response.ok) {
        throw new Error(`HTTP error ${response.status}`);
      }

      const data = await response.json();
      if (data.evaluations && Array.isArray(data.evaluations)) {
        const evalsMap: Record<string, any> = {};
        data.evaluations.forEach((item: any) => {
          evalsMap[item.id] = {
            score: item.score,
            conclusion: item.conclusion,
            reasons: item.reasons,
            risks: item.risks,
            questions: item.questions
          };
        });

        setDynamicAIEvaluations(evalsMap);
        setHasAiEvaluated(true);
        setIsAiSorting(true);

        alert("已使用本地模拟规则进行二次评分，并按评分降序排列。");
      } else {
        throw new Error("Invalid evaluations response format");
      }
    } catch (err: any) {
      console.error("AI Evaluation failed:", err);
      alert("AI 智筛执行失败，请检查网络或配置后重试。错误: " + err.message);
    } finally {
      setIsAiFiltering(false);
    }
  };

  // Open settings drawer
  const handleOpenSettings = (pos: JobPosition) => {
    const flowId = pos.recruitingFlowTemplateId || readDefaultRecruitingFlowTemplateId();
    const resumeId = pos.resumeTemplateId || readDefaultResumeTemplateId();
    const selectedFlow = flowTemplates.find((item) => item.id === flowId) || flowTemplates[0];
    setSelectedFlowTemplateId(flowId);
    setSelectedResumeTemplateId(resumeId);
    setActiveSettingsPos({
      ...pos,
      recruitingFlowTemplateId: flowId,
      recruitingStages: pos.recruitingStages?.length ? pos.recruitingStages.slice() : selectedFlow?.stages.slice(),
      recruitingStageConfigs: pos.recruitingStages?.length
        ? normalizeRecruitingStageConfigs(pos.recruitingStages, pos.recruitingStageConfigs)
        : selectedFlow ? normalizeRecruitingStageConfigs(selectedFlow.stages, selectedFlow.stageConfigs) : undefined,
      resumeTemplateId: resumeId,
      resumeTemplateName: pos.resumeTemplateName || resumeTemplates.find((item) => item.id === resumeId)?.name
    });
    setSettingsTab('jd');
  };

  const handleSaveSettings = () => {
    if (!activeSettingsPos) return;
    onUpdatePositions(prev => prev.map(p => p.id === activeSettingsPos.id ? activeSettingsPos : p));
    alert(`【${activeSettingsPos.title}】已保存，并按所选招聘流程与简历模板完成匹配。`);
    setActiveSettingsPos(null);
  };

  // Add position submit
  const handleAddPositionSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!newPosTitle.trim()) return;

    const selectedFlow = flowTemplates.find((item) => item.id === newFlowTemplateId) || flowTemplates[0];
    const selectedResume = resumeTemplates.find((item) => item.id === newResumeTemplateId) || resumeTemplates[0];

    const newPos: JobPosition = {
      id: `pos_${Date.now()}`,
      title: newPosTitle,
      department: newPosDept,
      location: '北京/总部',
      type: '全职',
      salary: newPosSalary,
      status: '招募中',
      applicantsCount: 0,
      headcount: Math.max(1, Number(newPosHeadcount) || 1),
      publishDate: new Date().toLocaleDateString(),
      jdText: '全面主导核心 SaaS 业务线底层架构分布式演进及容灾扩容。',
      requirements: ['3年以上开发或架构经验', '精通微服务与中间件调优'],
      highlights: ['架构核心攻坚', '年终多薪'],
      recruitingStages: selectedFlow?.stages.slice(),
      recruitingStageConfigs: selectedFlow ? normalizeRecruitingStageConfigs(selectedFlow.stages, selectedFlow.stageConfigs) : undefined,
      recruitingFlowTemplateId: selectedFlow?.id,
      resumeTemplateId: selectedResume?.id,
      resumeTemplateName: selectedResume?.name
    };

    onAddPosition(newPos);
    setIsAddingPosition(false);
    setNewPosTitle('');
    setNewFlowTemplateId(readDefaultRecruitingFlowTemplateId());
    setNewResumeTemplateId(readDefaultResumeTemplateId());
    alert(`新建招聘岗位成功！已匹配“${selectedFlow?.name || '默认招聘流程'}”和“${selectedResume?.name || '默认简历模板'}”。`);
  };

  // Filtered and paginated positions list
  const filteredPositionsList = useMemo(() => {
    return positions.filter(pos => {
      const matchesSearch = pos.title.toLowerCase().includes(jobSearchQuery.toLowerCase()) ||
                            pos.department.toLowerCase().includes(jobSearchQuery.toLowerCase()) ||
                            (pos.jdText && pos.jdText.toLowerCase().includes(jobSearchQuery.toLowerCase()));
      const matchesDept = jobDeptFilter === 'all' || pos.department === jobDeptFilter;
      const matchesStatus = jobStatusFilter === 'all' || pos.status === jobStatusFilter;
      return !!(matchesSearch && matchesDept && matchesStatus);
    });
  }, [positions, jobSearchQuery, jobDeptFilter, jobStatusFilter]);

  const uniqueDepartments = useMemo(() => {
    const depts = new Set<string>();
    positions.forEach(p => {
      if (p.department) depts.add(p.department);
    });
    return Array.from(depts);
  }, [positions]);

  const paginatedPositions = useMemo(() => {
    const startIndex = (jobCurrentPage - 1) * jobPageSize;
    return filteredPositionsList.slice(startIndex, startIndex + jobPageSize);
  }, [filteredPositionsList, jobCurrentPage, jobPageSize]);

  const totalJobPages = Math.ceil(filteredPositionsList.length / jobPageSize) || 1;

  // Single resume import submit
  const handleSingleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!uploadedName) return;

    setUploadState('uploading');
    setTimeout(() => {
      setUploadState('parsing');
      setTimeout(() => {
        setUploadState('success');

        // Add parsed candidate mock
        const newCand: Candidate = {
          id: `cand_single_${Date.now()}`,
          name: uploadedName.split('_')[0] || '样例14',
          position: activePosition?.title || '高级产品经理',
          avatar: (uploadedName.split('_')[0] || '陈')[0],
          channel: '手动录入',
          phone: '10000000004',
          email: 'person05@example.invalid',
          status: 'resume_review',
          matchScore: 88,
          updateTime: new Date().toLocaleDateString(),
          skills: ['Java', 'Go', 'K8s', 'Docker', 'Redis', '高并发网关'],
          education: '示例院校02 · 计算机软件硕士',
          experience: '3年知名互联网技术研发中心微服务底层开发经历。',
          lastCompany: '示例企业03点评',
          gender: '男',
          age: 28,
          city: '北京',
          workYears: 3,
          degree: '硕士',
          major: '软件工程',
          parseStatus: 'success',
          dedupStatus: 'no_repeat',
          completeness: 94,
          aiSummary: '精通Java/Go微服务生态，主导过高负载网关架构设计，技术栈匹配极高。'
        };
        onAddCandidate(newCand);
        alert('该简历文件已成功导入并运行 AI 模版格式化、高精度去重校验建档归纳！');
      }, 1200);
    }, 1000);
  };

  // Bulk uploading helper
  const handleAddBulkQueue = (fileNames: string[]) => {
    const queue = fileNames.map(name => ({
      name,
      size: `${(Math.random() * 2 + 1).toFixed(1)}MB`,
      progress: 0,
      status: 'waiting' as const
    }));
    onSetBulkQueue(queue);
  };

  const handleStartBulkProcess = () => {
    onStartBulkProcess(activePosition?.title || '高级 Java 后端开发工程师');
  };

  // Candidate process status change triggers
  const handleRouteCandidate = (candId: string, action: 'fit' | 'unfit' | 'pool' | 'other') => {
    const cand = candidates.find(c => c.id === candId);
    if (!cand) return;

    let nextStatus: Candidate['status'] = cand.status;
    let msg = '';

    if (action === 'fit') {
      nextStatus = 'interview';
      msg = '标记为合适！流程流转至：面试安排环节，已就绪。';
    } else if (action === 'unfit') {
      nextStatus = 'rejected';
      msg = '标记为不合适，系统发淘汰信中。';
    } else if (action === 'pool') {
      setCandidateToTransfer(cand);
      setSelectedFolderId('all');
      setShowTransferModal(true);
      return;
    } else {
      alert('已触发推荐到协同其他岗位流转！');
      return;
    }

    onSetCandidates(prev => prev.map(c => c.id === candId ? { ...c, status: nextStatus } : c));
    alert(msg);
  };

  const getTalentPoolFolders = () => {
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
  };

  const handleConfirmTransfer = () => {
    if (!candidateToTransfer) return;
    const candId = candidateToTransfer.id;
    const folders = getTalentPoolFolders();
    const targetFolder = folders.find((f: any) => f.id === selectedFolderId);
    const folderName = targetFolder ? targetFolder.name : '全部人才备存库';

    onSetCandidates(prev => prev.map(c =>
      c.id === candId
        ? { ...c, status: 'archived', talentPoolFolderId: selectedFolderId }
        : c
    ));

    alert(`已顺利将候选人「${candidateToTransfer.name}」移入企业人才库：【${folderName}】分类中！`);
    setShowTransferModal(false);
    setCandidateToTransfer(null);
  };

  // Filter and sort candidate data
  const filteredCandidates = useMemo(() => {
    return candidates.filter(cand => {
      // Check Job Position mapping (if selectedPositionId !== 'all')
      if (selectedPositionId && selectedPositionId !== 'all') {
        if (cand.position !== activePosition?.title) return false;
      }

      const expStr = Array.isArray(cand.experience) ? cand.experience.join(' ') : (cand.experience || '');

      // 1. Keyword search (AND/OR mode)
      if (keywordsList.length > 0) {
        const searchableTextChunks = [
          String(cand.name || ''),
          String(cand.phone || ''),
          String(cand.email || ''),
          String(cand.education || ''),
          String(cand.major || ''),
          String(cand.lastCompany || ''),
          String(cand.currentPosition || ''),
          String(cand.position || ''),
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

      // 2. Channel Filter (Multi-select)
      if (channelFilter.length > 0) {
        if (!channelFilter.includes(cand.channel)) return false;
      }

      // 3. Job Seeking Status Filter (Multi-select)
      if (jobSeekingStatusFilter.length > 0) {
        const currentStatus = cand.jobSeekingStatus || '在职，考虑机会';
        const matchesStatus = jobSeekingStatusFilter.some(val => currentStatus.includes(val));
        if (!matchesStatus) return false;
      }

      // 4. Recent Activity Filter
      if (recentActivityFilter !== 'all') {
        const activeAt = cand.lastActiveAt ? new Date(cand.lastActiveAt) : new Date();
        const diffDays = (Date.now() - activeAt.getTime()) / (1000 * 3600 * 24);
        if (recentActivityFilter === 'today' && diffDays > 1) return false;
        if (recentActivityFilter === '3days' && diffDays > 3) return false;
        if (recentActivityFilter === '1week' && diffDays > 7) return false;
        if (recentActivityFilter === '1month' && diffDays > 30) return false;
      }

      // 5. Recent Update Filter
      if (recentUpdateFilter !== 'all') {
        const activeAt = cand.lastActiveAt ? new Date(cand.lastActiveAt) : new Date();
        const diffDays = (Date.now() - activeAt.getTime()) / (1000 * 3600 * 24);
        if (recentUpdateFilter === 'today' && diffDays > 1) return false;
        if (recentUpdateFilter === '3days' && diffDays > 3) return false;
        if (recentUpdateFilter === '1week' && diffDays > 7) return false;
        if (recentUpdateFilter === '1month' && diffDays > 30) return false;
      }

      // 6. Expected City (Multi-select)
      if (expectedCityFilter.length > 0) {
        const expCity = cand.expectedCity || cand.city || '北京';
        const matches = expectedCityFilter.some(val => expCity.includes(val));
        if (!matches) return false;
      }

      // 7. Current City (Multi-select)
      if (currentCityFilter.length > 0) {
        const city = cand.city || '北京';
        const matches = currentCityFilter.some(val => city.includes(val));
        if (!matches) return false;
      }

      // 8. Work Experience Years Range (Multi-select)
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

      // 9. Position Level (Multi-select)
      if (positionLevelFilter.length > 0) {
        const level = cand.positionLevel || 'senior';
        if (!positionLevelFilter.includes(level)) return false;
      }

      // 10. Position Query (Fuzzy keyword match)
      if (positionQuery) {
        const pq = positionQuery.toLowerCase();
        const currentP = (cand.currentPosition || '').toLowerCase();
        const expectedP = (cand.position || '').toLowerCase();
        if (!currentP.includes(pq) && !expectedP.includes(pq)) return false;
      }

      // 11. Last Company Query
      if (lastCompanyQuery) {
        const lcq = lastCompanyQuery.toLowerCase();
        if (!cand.lastCompany || !cand.lastCompany.toLowerCase().includes(lcq)) return false;
      }

      // 12. History Company Query
      if (historyCompanyQuery) {
        const hcq = historyCompanyQuery.toLowerCase();
        const matchLast = cand.lastCompany && cand.lastCompany.toLowerCase().includes(hcq);
        const matchPast = cand.workHistory?.some(w => w.company.toLowerCase().includes(hcq));
        if (!matchLast && !matchPast) return false;
      }

      // 13. Industry tags Filter
      if (industryFilter) {
        const ind = industryFilter.toLowerCase();
        const matches = cand.industryTags?.some(tag => tag.toLowerCase().includes(ind));
        if (!matches) return false;
      }

      // 14. Management Experience Filter (tri-state)
      if (managementExperienceFilter !== null) {
        const hasMgmt = cand.hasManagementExperience || false;
        if (hasMgmt !== managementExperienceFilter) return false;
      }

      // 15. Skills Keyword Filter
      if (skillsQuery) {
        const sq = skillsQuery.toLowerCase();
        const matches = cand.skills?.some(s => s.toLowerCase().includes(sq));
        if (!matches) return false;
      }

      // 16. Project Keyword Filter
      if (projectQuery) {
        const projq = projectQuery.toLowerCase();
        const matches = cand.projectHistory?.some(p =>
          p.name.toLowerCase().includes(projq) ||
          p.desc.toLowerCase().includes(projq) ||
          (p.role && p.role.toLowerCase().includes(projq))
        );
        if (!matches) return false;
      }

      // 17. Certificates Keyword Filter
      if (certificatesQuery) {
        const certq = certificatesQuery.toLowerCase();
        const matches = cand.certificates?.some(c => c.toLowerCase().includes(certq));
        if (!matches) return false;
      }

      // 18. Language skills Keyword Filter
      if (languageQuery) {
        const lq = languageQuery.toLowerCase();
        const matches = cand.languageSkills?.some(l => l.toLowerCase().includes(lq));
        if (!matches) return false;
      }

      // 19. Expected Salary Range Filter
      if (salaryMin !== '') {
        const minVal = cand.expectedSalaryMin || 0;
        if (minVal < salaryMin) return false;
      }
      if (salaryMax !== '') {
        const maxVal = cand.expectedSalaryMax || cand.expectedSalaryMin || 9999;
        if (maxVal > salaryMax) return false;
      }

      // 20. Availability Filter (Multi-select)
      if (availabilityFilter.length > 0) {
        const avail = cand.availability || '2周内';
        const matches = availabilityFilter.some(v => avail.includes(v));
        if (!matches) return false;
      }

      // 21. Process Status Flow Filter (Multi-select replacing old statusFilter)
      if (flowStatusFilter.length > 0) {
        if (!flowStatusFilter.includes(cand.status)) return false;
      }

      // 22. Duplication Rate / Dedup Status Filter (Multi-select replacing old dupFilter)
      if (dupCheckFilter.length > 0) {
        const status = cand.dedupStatus || 'no_repeat';
        if (!dupCheckFilter.includes(status)) return false;
      }

      // 23. Education Degree Filter Array (Multi-select replacing old degreeFilter)
      if (degreeFilterArray.length > 0) {
        const deg = cand.degree || '本科';
        if (!degreeFilterArray.includes(deg)) return false;
      }

      // 24. Parse Status Filter
      if (parseStatusFilter !== 'all' && cand.parseStatus !== parseStatusFilter) return false;

      // 25. Conclusion Filter (checks dynamic score first if evaluated!)
      if (conclusionFilter !== 'all') {
        const hasEval = hasAiEvaluated && dynamicAIEvaluations[cand.id];
        const score = hasEval ? dynamicAIEvaluations[cand.id].score : cand.matchScore;
        if (conclusionFilter === 'fit' && score < 80) return false;
        if (conclusionFilter === 'review' && (score < 60 || score >= 80)) return false;
        if (conclusionFilter === 'unfit' && score >= 60) return false;
      }

      // 26. Contacted Filter
      if (isContactedFilter !== null) {
        const contacted = !!(cand.lastActiveAt);
        if (contacted !== isContactedFilter) return false;
      }

      // 27. Recommended Filter
      if (isRecommendedFilter !== null) {
        const recommended = cand.channel === '世纪云猎' || (cand.matchScore || 0) >= 85;
        if (recommended !== isRecommendedFilter) return false;
      }

      // 28. Interview History Filter
      if (hasInterviewHistoryFilter !== null) {
        const interviewHistory = cand.status === 'interview' || cand.status === 'onboarded' || cand.status === 'offer';
        if (interviewHistory !== hasInterviewHistoryFilter) return false;
      }

      // 29. School Tags Filter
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

      // 30. Age range filter
      if (ageFilter.length > 0) {
        const computedAge = cand.age || (22 + (cand.workYears || 4) + (cand.education.includes('硕士') ? 2 : cand.education.includes('博士') ? 5 : 0));
        const matches = ageFilter.some(range => {
          if (range === 'lt-25') return computedAge < 25;
          if (range === '25-30') return computedAge >= 25 && computedAge <= 30;
          if (range === '30-35') return computedAge >= 30 && computedAge <= 35;
          if (range === 'gt-35') return computedAge > 35;
          return true;
        });
        if (!matches) return false;
      }

      // 31. Gender filter
      if (genderFilter !== null) {
        const isMale = cand.gender === '男' || (!cand.name.includes('丽') && !cand.name.includes('婷') && !cand.name.includes('娟') && !cand.name.includes('雅'));
        if (genderFilter === 'male' && !isMale) return false;
        if (genderFilter === 'female' && isMale) return false;
      }

      return true;
    });
  }, [
    candidates, selectedPositionId, activePosition, keywordsList, keywordsMatchMode,
    channelFilter, jobSeekingStatusFilter, recentActivityFilter, recentUpdateFilter,
    expectedCityFilter, currentCityFilter, experienceFilter, positionQuery,
    lastCompanyQuery, historyCompanyQuery, positionLevelFilter, industryFilter,
    managementExperienceFilter, skillsQuery, projectQuery, certificatesQuery,
    languageQuery, salaryMin, salaryMax, availabilityFilter, flowStatusFilter,
    dupCheckFilter, degreeFilterArray, parseStatusFilter, conclusionFilter,
    hasAiEvaluated, dynamicAIEvaluations,
    isContactedFilter, isRecommendedFilter, hasInterviewHistoryFilter, ageFilter, genderFilter, schoolTagFilter
  ]);

  // Sort by match score (dynamic AI score takes precedence if evaluated!)
  const displayedCandidates = useMemo(() => {
    if (isAiSorting) {
      return [...filteredCandidates].sort((a, b) => {
        const scoreA = hasAiEvaluated && dynamicAIEvaluations[a.id] ? dynamicAIEvaluations[a.id].score : a.matchScore;
        const scoreB = hasAiEvaluated && dynamicAIEvaluations[b.id] ? dynamicAIEvaluations[b.id].score : b.matchScore;
        return scoreB - scoreA;
      });
    }
    return filteredCandidates;
  }, [filteredCandidates, isAiSorting, hasAiEvaluated, dynamicAIEvaluations]);

  return (
    <div className="space-y-6 animate-fade-in relative select-none">

      {/* ======================================================= */}
      {/* CASE A: JOB POSITIONS TABLE CATALOG (selectedPositionId === null) */}
      {/* ======================================================= */}
      {!selectedPositionId ? (
        <div className="space-y-6 animate-fade-in">

          {/* Header Dashboard Operations */}
          <div className="flex flex-wrap justify-between gap-3 items-center bg-white border border-gray-150 p-5 rounded-2xl shadow-xs">
            <div>
              <h2 className="text-base font-bold text-gray-950 tracking-tight">岗位管理</h2>
              <p className="text-xs text-gray-400 mt-1 font-semibold">岗位、招聘流程和简历模板统一管理；每个岗位独立选择并匹配一套流程与模板。</p>
            </div>

            <div className="flex space-x-2.5">
              <button
                onClick={handleTriggerSyncCloud}
                className="bg-blue-600 hover:bg-blue-700 text-white font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer shadow-xs transition-all active:scale-98"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${showSyncLoader ? 'animate-spin' : ''}`} />
                <span>同步世纪云猎</span>
              </button>
              {bulkImportState === 'idle' && (
                <button
                  id="resume-center-bulk-import-idle"
                  onClick={() => onSetBulkUpload(true)}
                  className="bg-blue-50 border border-blue-200 hover:bg-blue-100 text-blue-700 font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer transition-all shadow-3xs"
                >
                  <Layers className="h-3.5 w-3.5" />
                  <span>批量导入简历</span>
                </button>
              )}
              {bulkImportState === 'importing' && (
                <button
                  id="resume-center-bulk-import-importing"
                  onClick={() => onSetBulkUpload(true)}
                  className="bg-amber-50 border border-amber-200 hover:bg-amber-100 text-amber-700 font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer transition-all shadow-3xs animate-pulse"
                >
                  <RefreshCw className="h-3.5 w-3.5 animate-spin" />
                  <span>正在导入...</span>
                </button>
              )}
              {bulkImportState === 'completed' && (
                <button
                  id="resume-center-bulk-import-completed"
                  onClick={() => {
                    onSetBulkImportState('idle');
                    onSetBulkQueue([]);
                  }}
                  className="bg-emerald-50 border border-emerald-200 hover:bg-emerald-100 text-emerald-700 font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer transition-all shadow-3xs"
                  title="导入完成，点击恢复正常批量导入"
                >
                  <CheckCircle className="h-3.5 w-3.5 text-emerald-600 animate-bounce" />
                  <span>导入完成</span>
                </button>
              )}
              <button onClick={() => setShowTemplateLibrary(true)} className="flex items-center gap-1.5 rounded-xl border border-blue-200 bg-blue-50 px-3.5 py-2 text-xs font-bold text-blue-700 hover:bg-blue-100"><GitBranch className="h-3.5 w-3.5"/><span>流程与模板库</span></button>
              <button
                onClick={() => setIsAddingPosition(true)}
                className="bg-blue-600 hover:bg-blue-700 text-white font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer transition-all shadow-sm"
              >
                <FolderPlus className="h-3.5 w-3.5" />
                <span>新建招聘岗位</span>
              </button>
              {onOpenNotifications && (
                <button
                  type="button"
                  onClick={onOpenNotifications}
                  className="relative p-1.5 hover:bg-gray-100 rounded-xl text-gray-600 hover:text-black transition-all cursor-pointer"
                  title={unreadNotificationCount ? `未读提醒 ${unreadNotificationCount} 条` : '查看提醒中心'}
                  aria-label="提醒"
                >
                  <Bell className="h-4.5 w-4.5" />
                  {unreadNotificationCount > 0 && (
                    <span className="absolute -right-1.5 -top-1.5 min-w-5 rounded-full bg-rose-500 px-1 text-center text-[10px] font-black leading-5 text-white ring-2 ring-white">{unreadNotificationCount > 99 ? '99+' : unreadNotificationCount}</span>
                  )}
                </button>
              )}
            </div>
          </div>

          {/* Job Search & Filtering Sub-bar */}
          <div className="bg-white border border-gray-150 p-4 rounded-2xl shadow-xs flex flex-col md:flex-row gap-3 items-center justify-between">
            <div className="relative w-full md:w-80">
              <span className="absolute inset-y-0 left-0 flex items-center pl-3 pointer-events-none text-gray-400">
                <Search className="h-4 w-4" />
              </span>
              <input
                type="text"
                placeholder="搜索岗位名称、所属部门或JD描述..."
                value={jobSearchQuery}
                onChange={(e) => {
                  setJobSearchQuery(e.target.value);
                  setJobCurrentPage(1);
                }}
                className="w-full pl-9 pr-3 py-2 bg-gray-50 border border-gray-200 rounded-xl text-xs font-bold text-gray-800 placeholder-gray-400 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:bg-white transition-all"
              />
              {jobSearchQuery && (
                <button
                  onClick={() => {
                    setJobSearchQuery('');
                    setJobCurrentPage(1);
                  }}
                  className="absolute inset-y-0 right-0 flex items-center pr-3 text-gray-400 hover:text-black"
                >
                  <X className="h-4 w-4" />
                </button>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-3 w-full md:w-auto">
              <div className="flex items-center space-x-2">
                <span className="text-xs text-gray-400 font-bold uppercase whitespace-nowrap">所属部门</span>
                <select
                  value={jobDeptFilter}
                  onChange={(e) => {
                    setJobDeptFilter(e.target.value);
                    setJobCurrentPage(1);
                  }}
                  className="bg-gray-50 border border-gray-200 rounded-xl px-3 py-1.5 text-xs font-bold text-gray-700 focus:outline-none focus:ring-2 focus:ring-blue-500 cursor-pointer"
                >
                  <option value="all">全部部门</option>
                  {uniqueDepartments.map(dept => (
                    <option key={dept} value={dept}>{dept}</option>
                  ))}
                </select>
              </div>

              <div className="flex items-center space-x-2">
                <span className="text-xs text-gray-400 font-bold uppercase whitespace-nowrap">招聘状态</span>
                <select
                  value={jobStatusFilter}
                  onChange={(e) => {
                    setJobStatusFilter(e.target.value);
                    setJobCurrentPage(1);
                  }}
                  className="bg-gray-50 border border-gray-200 rounded-xl px-3 py-1.5 text-xs font-bold text-gray-700 focus:outline-none focus:ring-2 focus:ring-blue-500 cursor-pointer"
                >
                  <option value="all">全部状态</option>
                  <option value="招募中">招募中</option>
                  <option value="已暂停">已暂停</option>
                  <option value="已结束">已结束</option>
                </select>
              </div>

              {(jobSearchQuery || jobDeptFilter !== 'all' || jobStatusFilter !== 'all') && (
                <button
                  onClick={() => {
                    setJobSearchQuery('');
                    setJobDeptFilter('all');
                    setJobStatusFilter('all');
                    setJobCurrentPage(1);
                  }}
                  className="text-xs text-blue-600 hover:text-blue-800 font-bold flex items-center gap-1 cursor-pointer"
                >
                  <RotateCcw className="h-3 w-3" />
                  <span>重置筛选</span>
                </button>
              )}
            </div>
          </div>

          {/* SAAS JOB POSITIONS TABLE (One job row per row) */}
          <div className="bg-white border border-gray-150 rounded-2xl shadow-xs overflow-hidden">
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs border-collapse">
                <thead>
                  <tr className="bg-gray-50/50 border-b border-gray-150 text-gray-400 font-bold text-[9.5px] uppercase tracking-wider select-none">
                    <th className="p-4 pl-5">岗位名称</th>
                    <th className="p-4">所属部门</th>
                    <th className="p-4">流程 / 简历模板</th>
                    <th className="p-4 text-center">招聘人数</th>
                    <th className="p-4 text-center">简历总数</th>
                    <th className="p-4 text-center">待解析</th>
                    <th className="p-4 text-center">待筛选</th>
                    <th className="p-4 text-center">AI推荐</th>
                    <th className="p-4 text-center">疑似重复</th>
                    <th className="p-4 text-center">平均AI评分</th>
                    <th className="p-4">更新时间</th>
                    <th className="p-4 text-right pr-5">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-gray-100 font-bold text-gray-700">
                  {paginatedPositions.map((pos) => {
                    const posCands = candidates.filter(c => c.position === pos.title);

                    // SaaS metrics Fallback defaults from positions objects
                    const hCount = pos.headcount ?? 2;
                    const pendingParse = pos.pendingParseCount ?? 1;
                    const pendingScreen = pos.pendingScreenCount ?? 3;
                    const aiRecCount = pos.aiRecommendedCount ?? 4;
                    const suspectDup = pos.suspectedDuplicateCount ?? 1;
                    const avgScore = pos.averageAiScore ?? 84;
                    const updateStr = pos.updateTime ?? '2026-06-25 18:30';

                    return (
                      <tr key={pos.id} className="hover:bg-gray-50/30 transition-colors">
                        <td className="p-4 pl-5">
                          <div className="flex items-center space-x-2.5">
                            <div className="h-7.5 w-7.5 bg-blue-50 text-blue-700 rounded-lg flex items-center justify-center shrink-0 border border-blue-100/40">
                              <Briefcase className="h-4 w-4" />
                            </div>
                            <div>
                              <span className="font-bold text-gray-950 block hover:text-blue-600 transition-colors cursor-pointer" onClick={() => handleSelectPosition(pos.id)}>
                                {pos.title}
                              </span>
                              <span className="text-xs text-gray-400 font-semibold mt-0.5 block">{pos.salary} · {pos.type}</span>
                            </div>
                          </div>
                        </td>
                        <td className="p-4 text-gray-800">{pos.department}</td>
                        <td className="p-4">
                          <div className="max-w-[220px] space-y-1.5">
                            <p className="truncate text-xs font-bold text-blue-700" title={flowTemplates.find((item) => item.id === pos.recruitingFlowTemplateId)?.name || '默认招聘流程'}><GitBranch className="mr-1 inline h-3.5 w-3.5"/>{flowTemplates.find((item) => item.id === pos.recruitingFlowTemplateId)?.name || '默认招聘流程'}</p>
                            <p className="truncate text-xs font-bold text-indigo-600" title={pos.resumeTemplateName || resumeTemplates.find((item) => item.id === pos.resumeTemplateId)?.name || '默认简历模板'}><Layers className="mr-1 inline h-3.5 w-3.5"/>{pos.resumeTemplateName || resumeTemplates.find((item) => item.id === pos.resumeTemplateId)?.name || '默认简历模板'}</p>
                          </div>
                        </td>
                        <td className="p-4 text-center font-mono text-gray-500">{hCount}人</td>
                        <td className="p-4 text-center font-mono text-blue-600">{posCands.length}份</td>
                        <td className="p-4 text-center font-mono">
                          <span className={`px-2 py-0.5 rounded text-xs ${pendingParse > 0 ? 'bg-amber-50 text-amber-700 font-bold' : 'text-gray-400 font-medium'}`}>
                            {pendingParse}份
                          </span>
                        </td>
                        <td className="p-4 text-center font-mono">
                          <span className="bg-blue-50 text-blue-700 px-2 py-0.5 rounded text-xs font-bold">
                            {pendingScreen}份
                          </span>
                        </td>
                        <td className="p-4 text-center font-mono text-emerald-600">{aiRecCount}人</td>
                        <td className="p-4 text-center font-mono">
                          <span className={`px-2 py-0.5 rounded text-xs font-bold ${suspectDup > 0 ? 'bg-rose-50 text-rose-700 border border-rose-100' : 'text-gray-400 font-semibold'}`}>
                            {suspectDup}份
                          </span>
                        </td>
                        <td className="p-4 text-center">
                          <div className="flex items-center justify-center space-x-1">
                            <span className="h-1.5 w-1.5 bg-blue-500 rounded-full animate-pulse" />
                            <span className="font-mono text-gray-900">{avgScore}分</span>
                          </div>
                        </td>
                        <td className="p-4 font-mono text-gray-400 text-xs">{updateStr}</td>
                        <td className="p-4 text-right pr-5">
                          <div className="flex items-center justify-end space-x-1.5">
                            <button
                              onClick={() => handleSelectPosition(pos.id)}
                              className="px-2.5 py-1.5 bg-blue-600 hover:bg-blue-700 text-white text-xs font-bold rounded-lg cursor-pointer transition-all shadow-3xs"
                            >
                              进入筛选
                            </button>
                            <button
                              onClick={() => handleOpenSettings(pos)}
                              className="p-1.5 bg-white border border-gray-200 hover:border-blue-600 text-gray-600 hover:text-blue-600 rounded-lg cursor-pointer transition-all"
                              title="岗位设置与流程模板"
                            >
                              <Settings className="h-3.5 w-3.5" />
                            </button>
                            <button
                              onClick={() => window.dispatchEvent(new CustomEvent('s-ai-interview:navigate', { detail: { positionId: pos.id } }))}
                              className="p-1.5 bg-violet-50 border border-violet-100 hover:border-violet-400 text-violet-600 rounded-lg cursor-pointer transition-all"
                              title="打开本岗位 AI 面试预约规则"
                            >
                              <Video className="h-3.5 w-3.5" />
                            </button>
                            <button
                              onClick={() => {
                                handleSelectPosition(pos.id);
                                onSetBulkUpload(true);
                              }}
                              className="p-1.5 bg-white border border-gray-200 hover:border-blue-600 text-gray-600 hover:text-blue-600 rounded-lg cursor-pointer transition-all"
                              title="批量导入本地简历"
                            >
                              <Upload className="h-3.5 w-3.5 text-blue-500" />
                            </button>
                            <button
                              onClick={() => {
                                handleSelectPosition(pos.id);
                                handleRunAiMatching();
                              }}
                              className="p-1.5 bg-white border border-gray-200 hover:border-blue-600 text-gray-600 hover:text-blue-600 rounded-lg cursor-pointer transition-all"
                              title="运行AI筛选匹配"
                            >
                              <Sparkles className="h-3.5 w-3.5 text-amber-500 animate-pulse" />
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

          {/* Pagination Controls Bar */}
          {totalJobPages > 1 && (
            <div className="flex items-center justify-between bg-white border border-gray-150 p-4 rounded-2xl shadow-xs">
              <span className="text-xs text-gray-400 font-bold">
                共 <strong className="text-gray-700">{filteredPositionsList.length}</strong> 个岗位，当前显示第 {jobCurrentPage}/{totalJobPages} 页
              </span>
              <div className="flex items-center space-x-1">
                <button
                  disabled={jobCurrentPage === 1}
                  onClick={() => setJobCurrentPage(prev => Math.max(prev - 1, 1))}
                  className="px-2.5 py-1.5 bg-gray-50 border border-gray-200 hover:bg-gray-100 disabled:opacity-50 disabled:hover:bg-gray-50 text-gray-600 font-bold text-xs rounded-xl transition-all cursor-pointer"
                >
                  上一页
                </button>
                {Array.from({ length: totalJobPages }).map((_, i) => (
                  <button
                    key={i}
                    onClick={() => setJobCurrentPage(i + 1)}
                    className={`h-7 w-7 flex items-center justify-center font-bold text-xs rounded-xl transition-all cursor-pointer ${
                      jobCurrentPage === i + 1
                        ? 'bg-blue-600 text-white shadow-3xs'
                        : 'bg-white border border-gray-200 text-gray-600 hover:bg-gray-50'
                    }`}
                  >
                    {i + 1}
                  </button>
                ))}
                <button
                  disabled={jobCurrentPage === totalJobPages}
                  onClick={() => setJobCurrentPage(prev => Math.min(prev + 1, totalJobPages))}
                  className="px-2.5 py-1.5 bg-gray-50 border border-gray-200 hover:bg-gray-100 disabled:opacity-50 disabled:hover:bg-gray-50 text-gray-600 font-bold text-xs rounded-xl transition-all cursor-pointer"
                >
                  下一页
                </button>
              </div>
            </div>
          )}

        </div>
      ) : (

        // =======================================================
        // CASE B: DETAILED POSITION CANDIDATE SCREENING PAGE
        // =======================================================
        <div className="space-y-6">

          {/* Header with Job Meta and Synchronizer Operations */}
          <div className="flex flex-col xl:flex-row xl:items-center xl:justify-between bg-white border border-gray-150 p-5 rounded-2xl shadow-xs gap-4 animate-fade-in">

            <div className="flex items-start space-x-3.5">
              <button
                onClick={() => setSelectedPositionId(null)}
                className="p-1.5 hover:bg-gray-100 rounded-lg transition-colors cursor-pointer text-gray-500 hover:text-black shrink-0 mt-0.5"
                title="返回岗位管理"
              >
                <ArrowLeft className="h-4.5 w-4.5" />
              </button>
              <div className="h-7 w-px bg-gray-200 shrink-0 mt-1" />

              <div className="space-y-1">
                <div className="flex items-center space-x-2">
                  <span className="text-xs bg-blue-50 text-blue-700 font-bold px-1.8 py-0.5 rounded border border-blue-100 uppercase tracking-wider">
                    {activePosition?.department || '研发中心'}
                  </span>
                  <h2 className="text-base font-bold text-gray-950 tracking-tight">
                    {activePosition?.title || '全站简历筛选中心'}
                  </h2>
                </div>
                <p className="text-xs text-gray-400 font-semibold">
                  招聘人数：<strong className="text-gray-700">{activePosition?.headcount ?? 2} 人</strong> | 薪资带宽：<strong className="text-blue-600">{activePosition?.salary ?? '20k-35k'}</strong> | 更新日期：{activePosition?.updateTime ?? '今日 12:30'}
                </p>
              </div>
            </div>

            {/* Sub metric counters bar */}
            <div className="flex flex-wrap gap-2 text-center text-xs font-bold">
              <div className="bg-gray-50 p-2 rounded-xl border border-gray-150">
                <span className="text-gray-400 block">简历总数</span>
                <span className="text-gray-900 block mt-0.5 font-mono text-xs">{filteredCandidates.length}份</span>
              </div>
              <div className="bg-blue-50/30 p-2 rounded-xl border border-blue-100/30 text-blue-700">
                <span className="text-blue-500 block">待筛选</span>
                <span className="block mt-0.5 font-mono text-xs">{filteredCandidates.filter(c => c.status === 'resume_review').length}份</span>
              </div>
              <div className="bg-emerald-50/30 p-2 rounded-xl border border-emerald-100/30 text-emerald-700">
                <span className="text-emerald-500 block">AI 推荐</span>
                <span className="block mt-0.5 font-mono text-xs">{activePosition?.aiRecommendedCount ?? 4}人</span>
              </div>
              <div className="bg-rose-50/30 p-2 rounded-xl border border-rose-100/30 text-rose-700">
                <span className="text-rose-500 block">疑似重复</span>
                <span className="block mt-0.5 font-mono text-xs">{activePosition?.suspectedDuplicateCount ?? 1}份</span>
              </div>
            </div>

            {/* Right Buttons - Only keeping Job Settings and Run AI Matching, Styled blue */}
            <div className="flex items-center space-x-1.5 shrink-0 self-end xl:self-auto">
              <button
                onClick={() => activePosition && handleOpenSettings(activePosition)}
                className="bg-blue-50 hover:bg-blue-100 border border-blue-200 text-blue-700 font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer transition-all shadow-3xs"
              >
                <Settings2 className="h-3.5 w-3.5" />
                <span>岗位设置与流转配置</span>
              </button>
              <button
                onClick={handleRunAiMatching}
                className="bg-blue-600 hover:bg-blue-700 text-white font-bold text-xs px-3.5 py-2 rounded-xl flex items-center gap-1.5 cursor-pointer transition-all shadow-sm"
              >
                <Sparkles className="h-3.5 w-3.5 animate-pulse" />
                <span>运行本岗位 AI 智筛</span>
              </button>
            </div>
          </div>

          {/* Collapsible JD info panel */}
          <div className="bg-blue-50/20 border border-blue-100/70 rounded-2xl p-4 text-xs text-gray-700">
            <div className="flex items-center justify-between">
              <div className="flex items-center space-x-2">
                <Briefcase className="h-4 w-4 text-blue-600" />
                <span className="font-bold text-gray-950">岗位职责与具体任职要求</span>
              </div>
              <button
                onClick={() => setShowJdDetail(!showJdDetail)}
                className="text-blue-600 hover:text-blue-800 font-bold flex items-center space-x-1 cursor-pointer bg-blue-50 px-2.5 py-1 rounded-lg transition-colors border border-blue-100"
              >
                <span>{showJdDetail ? '隐藏岗位要求' : '展开岗位要求'}</span>
                <ChevronDown className={`h-3.5 w-3.5 transform transition-transform ${showJdDetail ? 'rotate-180' : ''}`} />
              </button>
            </div>
            {showJdDetail && (
              <div className="mt-3 pt-3 border-t border-blue-100/50 space-y-3 font-medium leading-relaxed text-gray-600">
                <div>
                  <p className="font-bold text-gray-900">【核心岗位描述】：</p>
                  <p className="mt-1 leading-relaxed bg-white/70 p-2.5 rounded-xl border border-gray-100">{activePosition?.jdText || '全面主导核心产品线的研发、重构与发布。'}</p>
                </div>
                {activePosition?.requirements && activePosition.requirements.length > 0 && (
                  <div>
                    <p className="font-bold text-gray-900">【岗位任职资格】：</p>
                    <ul className="list-disc pl-5 mt-1 space-y-1">
                      {activePosition.requirements.map((req, idx) => (
                        <li key={idx} className="text-gray-700 font-bold">{req}</li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* DYNAMIC MULTI-LEVEL FILTERS GROUP AREA (PARITY WITH CORPORATE TALENT POOL) */}
          <div className="bg-white border border-gray-150 p-4.5 rounded-2xl shadow-xs space-y-3.5 select-none">

            {/* Header row: Search input + AND/OR Match Toggle + Show/Hide panels */}
            <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3.5">

              {/* Keywords multi-tag text input */}
              <div className="relative flex-1">
                <Search className="absolute left-3.5 top-2.8 h-4 w-4 text-gray-400" />
                <input
                  type="text"
                  placeholder="检索简历文本 (空格/逗号分隔多个关键词，如: Java, 硕士, 示例企业14)..."
                  value={keywordsQuery}
                  onChange={(e) => setKeywordsQuery(e.target.value)}
                  className="w-full bg-gray-50 border border-gray-200 focus:border-black rounded-xl pl-9.5 pr-4 py-2.2 text-xs font-semibold focus:outline-none"
                />
                {keywordsQuery && (
                  <button
                    onClick={() => setKeywordsQuery('')}
                    className="absolute right-3 top-2.5 hover:bg-gray-200 p-0.5 rounded-full transition-colors text-gray-400 hover:text-black cursor-pointer"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>

              {/* Match Mode Switches (AND / OR) */}
              <div className="flex items-center space-x-0.5 bg-gray-100 p-0.8 rounded-xl shrink-0 text-xs font-black w-max">
                <button
                  type="button"
                  onClick={() => setKeywordsMatchMode('AND')}
                  className={`px-3 py-1.5 rounded-lg transition-all cursor-pointer ${
                    keywordsMatchMode === 'AND'
                      ? 'bg-white text-blue-700 shadow-3xs'
                      : 'text-gray-500 hover:text-black'
                  }`}
                >
                  AND (且)
                </button>
                <button
                  type="button"
                  onClick={() => setKeywordsMatchMode('OR')}
                  className={`px-3 py-1.5 rounded-lg transition-all cursor-pointer ${
                    keywordsMatchMode === 'OR'
                      ? 'bg-white text-blue-700 shadow-3xs'
                      : 'text-gray-500 hover:text-black'
                  }`}
                >
                  OR (或)
                </button>
              </div>

              {/* Collapsible Panel Triggers */}
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => setShowBasicFilters(!showBasicFilters)}
                  className={`px-3.5 py-2 border rounded-xl text-xs font-black flex items-center space-x-1 cursor-pointer transition-all ${
                    showBasicFilters || activeBasicFilterCount > 0
                      ? 'border-blue-500 text-blue-700 bg-blue-50/20'
                      : 'border-gray-200 text-gray-600 hover:border-black'
                  }`}
                >
                  <Filter className="h-3.5 w-3.5" />
                  <span>基本筛选</span>
                  {activeBasicFilterCount > 0 && (
                    <span className="bg-blue-600 text-white rounded-full text-xs h-4.5 w-4.5 flex items-center justify-center font-bold">
                      {activeBasicFilterCount}
                    </span>
                  )}
                </button>

                <button
                  type="button"
                  onClick={() => setShowMoreFilters(!showMoreFilters)}
                  className={`px-3.5 py-2 border rounded-xl text-xs font-black flex items-center space-x-1 cursor-pointer transition-all ${
                    showMoreFilters || activeAdvancedFilterCount > 0
                      ? 'border-blue-500 text-blue-700 bg-blue-50/20'
                      : 'border-gray-200 text-gray-600 hover:border-black'
                  }`}
                >
                  <SlidersHorizontal className="h-3.5 w-3.5" />
                  <span>高级筛选</span>
                  {activeAdvancedFilterCount > 0 && (
                    <span className="bg-blue-600 text-white rounded-full text-xs h-4.5 w-4.5 flex items-center justify-center font-bold">
                      {activeAdvancedFilterCount}
                    </span>
                  )}
                </button>

                {/* Reset button */}
                {(activeBasicFilterCount > 0 || activeAdvancedFilterCount > 0 || keywordsQuery !== '') && (
                  <button
                    type="button"
                    onClick={() => {
                      setKeywordsQuery('');
                      setKeywordsMatchMode('OR');
                      setChannelFilter([]);
                      setJobSeekingStatusFilter([]);
                      setRecentActivityFilter('all');
                      setRecentUpdateFilter('all');
                      setExpectedCityFilter([]);
                      setCurrentCityFilter([]);
                      setExperienceFilter([]);
                      setPositionQuery('');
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
                      setFlowStatusFilter([]);
                      setDupCheckFilter([]);
                      setDegreeFilterArray([]);
                      setParseStatusFilter('all');
                      setConclusionFilter('all');
                      setIsContactedFilter(null);
                      setIsRecommendedFilter(null);
                      setHasInterviewHistoryFilter(null);
                      setAgeFilter([]);
                      setGenderFilter(null);
                      setSchoolTagFilter([]);
                      setIsAiSorting(false);
                      setHasAiEvaluated(false);
                      setDynamicAIEvaluations({});
                    }}
                    className="p-2 border border-gray-200 hover:border-rose-400 hover:text-rose-600 rounded-xl transition-all text-gray-400 cursor-pointer"
                    title="清空所有筛选项"
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>

            </div>

            {/* Keyword Index Tag Hint row */}
            {keywordsList.length > 0 && (
              <div className="flex items-center gap-2 select-none animate-fade-in">
                <span className="text-xs text-gray-400 font-bold uppercase tracking-wider shrink-0">命中的检索词：</span>
                <div className="flex flex-wrap gap-1">
                  {keywordsList.map((kw, i) => (
                    <span key={i} className="bg-blue-50 text-blue-700 border border-blue-100 text-xs px-2 py-0.5 rounded-lg font-bold flex items-center gap-1">
                      <span>{kw}</span>
                    </span>
                  ))}
                  <span className="text-xs text-gray-400 ml-1 self-center font-semibold">
                    ({keywordsMatchMode === 'AND' ? '且关系: 必须全部命中' : '或关系: 命中任意即可'})
                  </span>
                </div>
              </div>
            )}

            {/* A. Collapsible Basic Filters Group */}
            {showBasicFilters && (
              <div className="p-4 bg-gray-50/50 border border-gray-150 rounded-2xl grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-4 animate-fade-in text-[10.5px]">

                {/* Working Years MultiSelect */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">工作年限</span>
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
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Expected City MultiSelect */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">期望工作城市</span>
                  <div className="flex flex-wrap gap-1">
                    {['北京', '上海', '深圳', '广州', '杭州', '成都'].map(city => {
                      const isSel = expectedCityFilter.includes(city);
                      return (
                        <button
                          key={city}
                          type="button"
                          onClick={() => setExpectedCityFilter(prev => prev.includes(city) ? prev.filter(c => c !== city) : [...prev, city])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {city}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Current City MultiSelect */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">当前现居城市</span>
                  <div className="flex flex-wrap gap-1">
                    {['北京', '上海', '深圳', '广州', '杭州', '成都'].map(city => {
                      const isSel = currentCityFilter.includes(city);
                      return (
                        <button
                          key={city}
                          type="button"
                          onClick={() => setCurrentCityFilter(prev => prev.includes(city) ? prev.filter(c => c !== city) : [...prev, city])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {city}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Source Channels MultiSelect */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">来源渠道</span>
                  <div className="flex flex-wrap gap-1">
                    {['世纪云猎', '手动录入', '批量导入'].map(channel => {
                      const isSel = channelFilter.includes(channel);
                      return (
                        <button
                          key={channel}
                          type="button"
                          onClick={() => setChannelFilter(prev => prev.includes(channel) ? prev.filter(c => c !== channel) : [...prev, channel])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {channel.replace('世纪云猎', '云猎')}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Job Seeking Status MultiSelect */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">求职意向状态</span>
                  <div className="flex flex-wrap gap-1">
                    {['积极找工作', '在职-考虑机会', '暂无跳槽打算', '已经到岗'].map(status => {
                      const isSel = jobSeekingStatusFilter.includes(status);
                      return (
                        <button
                          key={status}
                          type="button"
                          onClick={() => setJobSeekingStatusFilter(prev => prev.includes(status) ? prev.filter(s => s !== status) : [...prev, status])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold text-center transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {status.replace('在职-考虑机会', '在职看机会')}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Target / Intended Job position query */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">期望/任职岗位</span>
                  <input
                    type="text"
                    placeholder="职位名关键字 (如: 架构师/产品经理)..."
                    value={positionQuery}
                    onChange={(e) => setPositionQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-black rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Active time filter */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">活跃时间筛查</span>
                  <select
                    value={recentActivityFilter}
                    onChange={(e) => setRecentActivityFilter(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 rounded-lg text-[10.5px] font-bold text-gray-700 focus:border-black focus:outline-none cursor-pointer"
                  >
                    <option value="all">不限活跃时间</option>
                    <option value="today">今天在线</option>
                    <option value="3days">3天内活跃</option>
                    <option value="1week">1周内活跃</option>
                    <option value="1month">1个月内活跃</option>
                  </select>
                </div>

                {/* Resume update filter */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">简历更新时间</span>
                  <select
                    value={recentUpdateFilter}
                    onChange={(e) => setRecentUpdateFilter(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 rounded-lg text-[10.5px] font-bold text-gray-700 focus:border-black focus:outline-none cursor-pointer"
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

            {/* B. Collapsible Advanced Filters Group */}
            {showMoreFilters && (
              <div className="p-4 bg-blue-50/10 border border-blue-100/30 rounded-2xl grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-4 animate-fade-in text-[10.5px]">

                {/* Recent Company name */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">最近雇主名称</span>
                  <input
                    type="text"
                    placeholder="当前或最近上家公司 (如示例企业03/示例企业14)..."
                    value={lastCompanyQuery}
                    onChange={(e) => setLastCompanyQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* History employment company */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">曾就职履历公司</span>
                  <input
                    type="text"
                    placeholder="履历里曾服务过的公司 (如示例企业15)..."
                    value={historyCompanyQuery}
                    onChange={(e) => setHistoryCompanyQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Position Level MultiSelect */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">目标人才职级</span>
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
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Expected involved Industry */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">涉及行业领域</span>
                  <input
                    type="text"
                    placeholder="期望或包含行业 (如电商/金融/新能源)..."
                    value={industryFilter}
                    onChange={(e) => setIndustryFilter(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Management Background Switcher */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">管理工作经历</span>
                  <div className="flex items-center space-x-0.5 bg-gray-100 p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setManagementExperienceFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${managementExperienceFilter === null ? 'bg-white text-black shadow-3xs' : 'text-gray-500 hover:text-black'}`}
                    >
                      全部
                    </button>
                    <button
                      type="button"
                      onClick={() => setManagementExperienceFilter(true)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${managementExperienceFilter === true ? 'bg-white text-emerald-700 shadow-3xs' : 'text-gray-500 hover:text-black'}`}
                    >
                      有经验
                    </button>
                    <button
                      type="button"
                      onClick={() => setManagementExperienceFilter(false)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${managementExperienceFilter === false ? 'bg-white text-gray-700 shadow-3xs' : 'text-gray-500 hover:text-black'}`}
                    >
                      无经验
                    </button>
                  </div>
                </div>

                {/* Skills tags keywords */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">专长技能要点</span>
                  <input
                    type="text"
                    placeholder="专长或技能词 (如: SpringBoot/K8s)..."
                    value={skillsQuery}
                    onChange={(e) => setSkillsQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Project keywords */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">项目背景/参与词</span>
                  <input
                    type="text"
                    placeholder="项目名称或模块描述词 (如: 高并发/重构)..."
                    value={projectQuery}
                    onChange={(e) => setProjectQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Certificates */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">持有荣誉资质证书</span>
                  <input
                    type="text"
                    placeholder="专业资质名或证书 (如: PMP/一级建造)..."
                    value={certificatesQuery}
                    onChange={(e) => setCertificatesQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Language skills */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">外语及水平等级</span>
                  <input
                    type="text"
                    placeholder="外语专长或证书 (如: 英语/六级/日语)..."
                    value={languageQuery}
                    onChange={(e) => setLanguageQuery(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 focus:border-blue-500 rounded-lg text-[10.5px] font-semibold text-gray-700 focus:outline-none"
                  />
                </div>

                {/* Salary interval (K) */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">期望月薪区间 (K / 千元)</span>
                  <div className="flex items-center space-x-1">
                    <input
                      type="number"
                      placeholder="最低薪资"
                      value={salaryMin}
                      onChange={(e) => setSalaryMin(e.target.value === '' ? '' : parseInt(e.target.value))}
                      className="w-full px-2 py-1.5 bg-white border border-gray-200 rounded-lg text-[10.5px] font-semibold text-gray-700 outline-none focus:border-blue-500"
                    />
                    <span className="text-gray-400 font-bold">-</span>
                    <input
                      type="number"
                      placeholder="最高薪资"
                      value={salaryMax}
                      onChange={(e) => setSalaryMax(e.target.value === '' ? '' : parseInt(e.target.value))}
                      className="w-full px-2 py-1.5 bg-white border border-gray-200 rounded-lg text-[10.5px] font-semibold text-gray-700 outline-none focus:border-blue-500"
                    />
                  </div>
                </div>

                {/* Availability */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">到岗就绪时间</span>
                  <div className="flex flex-wrap gap-1">
                    {['随时', '2周内', '1个月内', '待定'].map(time => {
                      const isSel = availabilityFilter.includes(time);
                      return (
                        <button
                          key={time}
                          type="button"
                          onClick={() => setAvailabilityFilter(prev => prev.includes(time) ? prev.filter(t => t !== time) : [...prev, time])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {time}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Flow Process status multi select */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">流程流转环节</span>
                  <div className="flex flex-wrap gap-1">
                    {[
                      { id: 'resume_review', label: '待初筛' },
                      { id: 'interview', label: '面试中' },
                      { id: 'offer', label: 'Offer' },
                      { id: 'onboarded', label: '已入职' },
                      { id: 'rejected', label: '已淘汰' },
                      { id: 'archived', label: '人才储备' }
                    ].map(item => {
                      const isSel = flowStatusFilter.includes(item.id);
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setFlowStatusFilter(prev => prev.includes(item.id) ? prev.filter(i => i !== item.id) : [...prev, item.id])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Dedup status checks multi select */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">重复状态筛查</span>
                  <div className="flex flex-wrap gap-1">
                    {[
                      { id: 'no_repeat', label: '安全无重复' },
                      { id: 'suspected', label: '疑似重复' },
                      { id: 'duplicate', label: '已处理归并' }
                    ].map(item => {
                      const isSel = dupCheckFilter.includes(item.id);
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setDupCheckFilter(prev => prev.includes(item.id) ? prev.filter(i => i !== item.id) : [...prev, item.id])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Degree backgrounds multi select */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">学历等级背景</span>
                  <div className="flex flex-wrap gap-1">
                    {['本科', '硕士', '博士', '大专'].map(degree => {
                      const isSel = degreeFilterArray.includes(degree);
                      return (
                        <button
                          key={degree}
                          type="button"
                          onClick={() => setDegreeFilterArray(prev => prev.includes(degree) ? prev.filter(d => d !== degree) : [...prev, degree])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {degree}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Resume parse status */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">简历解析状态</span>
                  <select
                    value={parseStatusFilter}
                    onChange={(e) => setParseStatusFilter(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 rounded-lg text-[10.5px] font-bold text-gray-700 focus:border-black focus:outline-none cursor-pointer"
                  >
                    <option value="all">全部状态</option>
                    <option value="success">解析成功</option>
                    <option value="failed">解析失败</option>
                    <option value="parsing">正在解析</option>
                  </select>
                </div>

                {/* Recommendation conclusion */}
                <div className="space-y-1">
                  <span className="text-gray-400 font-bold block">AI 推荐结论筛选</span>
                  <select
                    value={conclusionFilter}
                    onChange={(e) => setConclusionFilter(e.target.value)}
                    className="w-full px-2.5 py-1.8 bg-white border border-gray-200 rounded-lg text-[10.5px] font-bold text-gray-700 focus:border-black focus:outline-none cursor-pointer"
                  >
                    <option value="all">不限结论</option>
                    <option value="fit">推荐面试</option>
                    <option value="review">待考量</option>
                    <option value="unfit">不推荐</option>
                  </select>
                </div>

                {/* School Tags */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">院校资质</span>
                  <div className="flex flex-wrap gap-1">
                    {['985', '211', '双一流', '海外院校'].map(tag => {
                      const isSel = schoolTagFilter.includes(tag);
                      return (
                        <button
                          key={tag}
                          type="button"
                          onClick={() => setSchoolTagFilter(prev => prev.includes(tag) ? prev.filter(t => t !== tag) : [...prev, tag])}
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white font-black' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {tag}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Age filter */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">年龄区间</span>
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
                          className={`text-[9.5px] px-2 py-1 rounded-lg border font-bold transition-all cursor-pointer ${
                            isSel ? 'bg-blue-600 border-blue-600 text-white font-black' : 'bg-white border-gray-200 text-gray-600 hover:border-blue-300'
                          }`}
                        >
                          {item.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Gender filter */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">性别倾向</span>
                  <div className="flex items-center space-x-0.5 bg-gray-100 p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setGenderFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${genderFilter === null ? 'bg-white text-black shadow-3xs' : 'text-gray-500 hover:text-black'}`}
                    >
                      不限
                    </button>
                    <button
                      type="button"
                      onClick={() => setGenderFilter('male')}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${genderFilter === 'male' ? 'bg-blue-600 text-white shadow-3xs font-black' : 'text-gray-500 hover:text-blue-600'}`}
                    >
                      男
                    </button>
                    <button
                      type="button"
                      onClick={() => setGenderFilter('female')}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${genderFilter === 'female' ? 'bg-blue-600 text-white shadow-3xs font-black' : 'text-gray-500 hover:text-blue-600'}`}
                    >
                      女
                    </button>
                  </div>
                </div>

                {/* Contacted filter */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">沟通状态</span>
                  <div className="flex items-center space-x-0.5 bg-gray-100 p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setIsContactedFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${isContactedFilter === null ? 'bg-white text-black shadow-3xs' : 'text-gray-500 hover:text-black'}`}
                    >
                      全部
                    </button>
                    <button
                      type="button"
                      onClick={() => setIsContactedFilter(true)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${isContactedFilter === true ? 'bg-blue-600 text-white shadow-3xs font-black' : 'text-gray-500 hover:text-blue-600'}`}
                    >
                      已建联
                    </button>
                    <button
                      type="button"
                      onClick={() => setIsContactedFilter(false)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${isContactedFilter === false ? 'bg-blue-600 text-white shadow-3xs font-black' : 'text-gray-500 hover:text-blue-600'}`}
                    >
                      未建联
                    </button>
                  </div>
                </div>

                {/* Interview history filter */}
                <div className="space-y-1.5">
                  <span className="text-gray-400 font-bold block">历史面试记录</span>
                  <div className="flex items-center space-x-0.5 bg-gray-100 p-0.8 rounded-lg select-none w-max">
                    <button
                      type="button"
                      onClick={() => setHasInterviewHistoryFilter(null)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${hasInterviewHistoryFilter === null ? 'bg-white text-black shadow-3xs' : 'text-gray-500 hover:text-black'}`}
                    >
                      全部
                    </button>
                    <button
                      type="button"
                      onClick={() => setHasInterviewHistoryFilter(true)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${hasInterviewHistoryFilter === true ? 'bg-blue-600 text-white shadow-3xs font-black' : 'text-gray-500 hover:text-blue-600'}`}
                    >
                      有面试
                    </button>
                    <button
                      type="button"
                      onClick={() => setHasInterviewHistoryFilter(false)}
                      className={`px-2 py-1 rounded-md text-[9.5px] font-bold transition-all cursor-pointer ${hasInterviewHistoryFilter === false ? 'bg-blue-600 text-white shadow-3xs font-black' : 'text-gray-500 hover:text-blue-600'}`}
                    >
                      无面试
                    </button>
                  </div>
                </div>

              </div>
            )}

          </div>

          {/* AI PROMPT SCREEN FILTER AREA */}
          <div className="bg-[#F8F9FD] border border-blue-150 p-4.5 rounded-2xl shadow-xs space-y-3.5">
            <div className="flex justify-between items-center">
              <div className="flex items-center space-x-1.5 text-blue-800">
                <Sparkle className="h-4 w-4 text-blue-600 animate-pulse" />
                <span className="font-bold text-xs">AI 智筛条件输入及动态匹配重算</span>
              </div>
              <span className="text-xs text-gray-400 font-bold">按需检索、动态排序</span>
            </div>

            <div className="flex flex-col md:flex-row gap-3">
              <textarea
                value={aiPromptFilterValue}
                onChange={(e) => setAiPromptFilterValue(e.target.value)}
                placeholder="请输入本岗位的筛选重点，例如“优先筛选3年以上Java后端经验、做过SaaS系统、有微服务经验、稳定性较高的候选人”"
                rows={2}
                className="flex-1 bg-white border border-gray-200 focus:border-blue-500 rounded-xl p-3 text-xs focus:outline-none leading-relaxed font-medium"
              />
              <div className="flex md:flex-col gap-2 shrink-0 justify-end md:justify-center">
                <button
                  onClick={handleRunAiMatching}
                  disabled={isAiFiltering}
                  className="bg-black hover:bg-neutral-800 text-white font-bold text-xs px-4 py-2.5 rounded-xl flex items-center gap-1.5 cursor-pointer shadow-xs active:scale-98"
                >
                  <Sparkles className={`h-3.5 w-3.5 text-blue-400 ${isAiFiltering ? 'animate-spin' : ''}`} />
                  <span>使用 AI 筛选</span>
                </button>
                <button
                  onClick={() => {
                    setIsAiSorting(!isAiSorting);
                    alert(isAiSorting ? "已取消匹配度降序，恢复至同步默认排序。" : "已执行排序！将优先推荐与高分契合度的候选人前置。");
                  }}
                  className={`border font-bold text-xs px-4 py-2.5 rounded-xl flex items-center justify-center gap-1.5 cursor-pointer transition-all ${
                    isAiSorting ? 'bg-blue-50 border-blue-300 text-blue-700 font-black' : 'bg-white border-gray-200 hover:border-black text-gray-700'
                  }`}
                >
                  <TrendingUp className="h-3.5 w-3.5" />
                  <span>{isAiSorting ? '已按 AI 评分排序' : '按 AI 评分排序'}</span>
                </button>
              </div>
            </div>
            {badCasePrompt?.prompt && (
              <div className="rounded-xl border border-rose-100 bg-rose-50/60 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <p className="text-xs font-black text-rose-800">简历不通过样本已回流到 AI 简历筛选</p>
                    <p className="mt-0.5 text-xs text-rose-600">本批次 {badCasePrompt.sourceEventIds?.length || 0} 份HR/业务简历不通过样本会在点击“使用 AI 筛选”时自动附加到系统提示词，不覆盖你手工输入的岗位筛选条件。</p>
                  </div>
                  <button type="button" onClick={() => setAiPromptFilterValue(value => value.includes(badCasePrompt.prompt) ? value : [value.trim(), badCasePrompt.prompt].filter(Boolean).join('\n\n'))} className="rounded-lg border border-rose-200 bg-white px-3 py-1.5 text-xs font-bold text-rose-700">展开到可编辑提示词</button>
                </div>
              </div>
            )}
          </div>

          {selectedScreenCandidateIds.length > 0 && (
            <div className="sticky top-2 z-30 flex flex-wrap items-center gap-2 rounded-2xl bg-slate-950 px-4 py-3 text-white shadow-xl">
              <span className="mr-2 text-xs font-black">已选择 {selectedScreenCandidateIds.length} 位候选人</span>
              <button onClick={openUnifiedInterview} className="inline-flex items-center gap-1.5 rounded-xl bg-violet-600 px-4 py-2 text-xs font-bold hover:bg-violet-500"><Video className="h-4 w-4"/>统一推进面试</button>
              <button onClick={withdrawUnifiedInterview} className="inline-flex items-center gap-1.5 rounded-xl border border-white/20 bg-white/10 px-4 py-2 text-xs font-bold hover:bg-white/15"><RotateCcw className="h-4 w-4"/>撤回推进</button>
              <span className="text-xs text-white/60">当前岗位筛选场景下默认使用当前岗位；统一推进后每位候选人仍有独立选时链接。</span>
              <button onClick={() => setSelectedScreenCandidateIds([])} className="ml-auto rounded-xl border border-white/15 px-3 py-2 text-xs font-bold">取消选择</button>
            </div>
          )}

          {/* HIGH-FIDELITY CANDIDATES EXCEL TABLE */}
          <div className="bg-white border border-gray-150 rounded-2xl shadow-xs overflow-hidden">
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs border-collapse">
                <thead>
                  <tr className="bg-gray-50 border-b border-gray-150 text-gray-400 font-bold text-[9.5px] uppercase tracking-wider select-none">
                    <th className="w-10 p-4 text-center"><input type="checkbox" checked={displayedCandidates.length > 0 && displayedCandidates.every((candidate) => selectedScreenCandidateIds.includes(candidate.id))} onChange={(event) => setSelectedScreenCandidateIds(event.target.checked ? displayedCandidates.map((candidate) => candidate.id) : [])} className="h-3.5 w-3.5 accent-blue-600"/></th>
                    <th className="p-4 pl-2">候选人姓名</th>
                    <th className="p-4">最近任职公司</th>
                    <th className="p-4">当前职位</th>
                    <th className="p-4">学历背景</th>
                    <th className="p-4">城市</th>
                    <th className="p-4 text-center">工作年限</th>
                    <th className="p-4">渠道</th>
                    <th className="p-4 text-center">排重率</th>
                    <th className="p-4 text-center">AI 评分</th>
                    <th className="p-4 text-center">匹配度</th>
                    <th className="p-4">AI 推荐结论</th>
                    <th className="p-4">流程状态</th>
                    <th className="p-4">更新时间</th>
                    <th className="p-4 text-right pr-5">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-gray-100 font-bold text-gray-700">
                  {displayedCandidates.map((cand) => {
                    const dupRate = cand.duplicateRate ?? (cand.dedupStatus === 'suspected' ? 48 : 12);

                    // Use dynamic AI score and conclusion if evaluated
                    const hasEval = hasAiEvaluated && dynamicAIEvaluations[cand.id];
                    const activeScore = hasEval ? dynamicAIEvaluations[cand.id].score : cand.matchScore;
                    const activeConclusion = hasEval
                      ? dynamicAIEvaluations[cand.id].conclusion
                      : (cand.matchScore >= 90 ? '强烈推荐' : cand.matchScore >= 80 ? '推荐面试' : cand.matchScore >= 60 ? '待考量' : '不推荐');

                    const isFit = activeScore >= 80;
                    const isUnfit = activeScore < 60;

                    return (
                      <tr key={cand.id} className={`hover:bg-gray-50/30 transition-colors ${selectedScreenCandidateIds.includes(cand.id) ? 'bg-blue-50/30' : ''}`}>
                        <td className="w-10 p-4 text-center"><input type="checkbox" checked={selectedScreenCandidateIds.includes(cand.id)} onChange={(event) => setSelectedScreenCandidateIds((previous) => event.target.checked ? Array.from(new Set([...previous, cand.id])) : previous.filter((id) => id !== cand.id))} className="h-3.5 w-3.5 accent-blue-600"/></td>
                        <td className="p-4 pl-2">
                          <div className="flex items-center space-x-2.5">
                            <span className="h-7 w-7 bg-blue-600 text-white rounded-full flex items-center justify-center font-bold text-xs">
                              {cand.avatar}
                            </span>
                            <div>
                              <span className="font-bold text-gray-950 block hover:text-blue-600 transition-colors cursor-pointer" onClick={() => handleSelectCandidate(cand)}>
                                {cand.name}
                              </span>
                              {cand.reviewerNotes ? (
                                <span className="text-[9.5px] text-blue-600 block truncate max-w-[140px] font-semibold" title={cand.reviewerNotes}>
                                  📝 {cand.reviewerNotes}
                                </span>
                              ) : (
                                <button
                                  onClick={() => handleSelectCandidate(cand)}
                                  className="text-[8.5px] text-gray-400 hover:text-blue-600 transition-colors font-medium block"
                                >
                                  + 添加面试备注
                                </button>
                              )}
                            </div>
                          </div>
                        </td>
                        <td className="p-4 font-semibold text-gray-600 truncate max-w-[120px]" title={cand.lastCompany}>
                          {cand.lastCompany}
                        </td>
                        <td className="p-4 text-gray-800 font-semibold truncate max-w-[120px]" title={cand.position}>
                          {cand.currentPosition ?? cand.position}
                        </td>
                        <td className="p-4 font-semibold text-gray-600">{cand.education.split(' · ')[1] || cand.education}</td>
                        <td className="p-4 font-semibold text-gray-600">{cand.city || '北京'}</td>
                        <td className="p-4 text-center font-mono text-gray-500">{cand.workYears || 3}年</td>
                        <td className="p-4">
                          <span className={`px-2 py-0.5 rounded text-xs font-bold border ${
                            cand.channel === '世纪云猎' ? 'bg-blue-50 text-blue-700 border-blue-100' : 'bg-gray-50 text-gray-600 border-gray-150'
                          }`}>
                            {cand.channel}
                          </span>
                        </td>
                        <td className="p-4 text-center font-mono">
                          <span className={`px-2 py-0.5 rounded text-xs font-bold ${
                            dupRate <= 30 ? 'bg-emerald-50 text-emerald-700' :
                            dupRate <= 70 ? 'bg-amber-50 text-amber-700' :
                            'bg-rose-50 text-rose-700 border border-rose-100'
                          }`}>
                            {dupRate}%
                          </span>
                        </td>
                        <td className="p-4 text-center font-mono text-gray-900">{activeScore}分</td>
                        <td className="p-4 text-center">
                          <div className="flex items-center justify-center space-x-1">
                            <span className={`h-1.5 w-1.5 rounded-full ${isFit ? 'bg-emerald-500' : isUnfit ? 'bg-rose-400' : 'bg-amber-400'}`} />
                            <span className="font-mono text-gray-800">{activeScore}%</span>
                          </div>
                        </td>
                        <td className="p-4">
                          <span className={`px-2 py-0.5 rounded text-xs font-bold ${
                            activeConclusion === '强烈推荐' || activeConclusion === '推荐面试'
                              ? 'bg-emerald-50 text-emerald-700 border border-emerald-100'
                              : activeConclusion === '不推荐'
                              ? 'bg-rose-50 text-rose-700 border border-rose-100'
                              : 'bg-gray-50 text-gray-500 border-gray-150'
                          }`}>
                            {activeConclusion}
                          </span>
                        </td>
                        <td className="p-4">
                          <span className={`px-2 py-0.5 rounded text-xs font-bold ${
                            cand.status === 'rejected' ? 'bg-rose-50 text-rose-700 border border-rose-100' :
                            cand.status === 'onboarded' ? 'bg-emerald-50 text-emerald-700 border border-emerald-100' :
                            cand.status === 'interview' ? 'bg-blue-50 text-blue-700 border border-blue-100 animate-pulse' :
                            'bg-amber-50 text-amber-705 border border-amber-100'
                          }`}>
                            {cand.status === 'resume_review' && '待初筛'}
                            {cand.status === 'interview' && '面试中'}
                            {cand.status === 'offer' && 'Offer'}
                            {cand.status === 'onboarded' && '已入职'}
                            {cand.status === 'rejected' && '已淘汰'}
                            {cand.status === 'archived' && '人才库储备'}
                            {cand.status === 'pending_review' && '新回流'}
                          </span>
                        </td>
                        <td className="p-4 font-mono text-gray-400 text-xs">{cand.updateTime}</td>
                        <td className="p-4 text-right pr-5">
                          <div className="flex items-center justify-end space-x-1.5">
                            <button
                              onClick={() => handleSelectCandidate(cand)}
                              className="px-2.5 py-1.5 bg-neutral-950 hover:bg-black text-white text-xs font-bold rounded-lg cursor-pointer transition-all"
                            >
                              查看详情
                            </button>
                            <button
                              onClick={() => handleRouteCandidate(cand.id, 'fit')}
                              className="p-1.5 bg-emerald-50 text-emerald-700 border border-emerald-100 rounded-lg cursor-pointer transition-all hover:bg-emerald-100"
                              title="标记合适"
                            >
                              <Check className="h-3.5 w-3.5" />
                            </button>
                            <button
                              onClick={() => handleRouteCandidate(cand.id, 'unfit')}
                              className="p-1.5 bg-rose-50 text-rose-700 border border-rose-100 rounded-lg cursor-pointer transition-all hover:bg-rose-100"
                              title="标记不合适"
                            >
                              <X className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        </td>
                      </tr>
                    );
                  })}

                  {displayedCandidates.length === 0 && (
                    <tr>
                      <td colSpan={15} className="p-12 text-center text-gray-400">
                        <AlertCircle className="h-6 w-6 text-gray-300 mx-auto mb-2" />
                        <p className="font-bold text-xs">暂无符合当前过滤条件的高契合候选人</p>
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>

        </div>
      )}

      {/* ======================================================= */}
      {/* POS SETTINGS DRAWER OVERLAY (岗位设置侧滑抽屉或弹窗) */}
      {/* ======================================================= */}
      {activeSettingsPos && (
        <div className="fixed inset-0 bg-black/45 backdrop-blur-xs flex items-center justify-end z-100 animate-fade-in">
          <div className="bg-white w-full max-w-2xl h-full shadow-2xl flex flex-col animate-slide-in-right border-l border-gray-150">

            {/* Drawer Header */}
            <div className="p-5 border-b border-gray-150 flex justify-between items-center bg-gray-50">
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
            <div className="px-5 border-b border-gray-150 flex space-x-4 bg-white overflow-x-auto select-none scrollbar-none">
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
                  className={`py-3.5 text-xs font-bold border-b-2 transition-all cursor-pointer whitespace-nowrap ${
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
                      value={activeSettingsPos.jdText || '全面主导核心产品线的研发与发布。'}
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
                        <span>双一流本科及以上学府，计算机软件科学相关专业。</span>
                      </div>
                      <div>
                        <span className="font-bold text-gray-900 block">硬核技术标签：</span>
                        <span>Java / Spring Cloud / Redis / Kafka / 查重算法 / 容灾扩算</span>
                      </div>
                      <div>
                        <span className="font-bold text-gray-900 block">理想业务经历：</span>
                        <span>具备大流量中台、高复杂微服务集群高抗压底层攻坚调优重构经历，前司稳定性大于2年。</span>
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
                      <li className="p-2.5 bg-rose-50/50 text-rose-800 rounded-xl border border-rose-100 flex items-center gap-2">
                        <X className="h-4 w-4 stroke-[3]" />
                        <span>近2年内换过 3 次及以上工作（跳槽过频，自动扣分预警）</span>
                      </li>
                      <li className="p-2.5 bg-rose-50/50 text-rose-800 rounded-xl border border-rose-100 flex items-center gap-2">
                        <X className="h-4 w-4 stroke-[3]" />
                        <span>学历背景不属于统招全日制本科及同等学力（自动降级）</span>
                      </li>
                    </ul>
                  </div>

                  <div className="space-y-2">
                    <label className="text-gray-950 block">加分策略条件 (Bonus Points)</label>
                    <ul className="space-y-2">
                      <li className="p-2.5 bg-emerald-50/50 text-emerald-800 rounded-xl border border-emerald-100 flex items-center gap-2">
                        <Check className="h-4 w-4 stroke-[3]" />
                        <span>拥有知名一线大厂背景或主导过千万级日活微服务重构项目</span>
                      </li>
                      <li className="p-2.5 bg-emerald-50/50 text-emerald-800 rounded-xl border border-emerald-100 flex items-center gap-2">
                        <Check className="h-4 w-4 stroke-[3]" />
                        <span>掌握高抗压查重排重底层哈希分桶演进算法</span>
                      </li>
                    </ul>
                  </div>
                </div>
              )}

              {/* Tab 4: AI Prompt */}
              {settingsTab === 'prompts' && (
                <div className="space-y-3.5 text-xs font-bold text-gray-700">
                  <div className="space-y-1.5">
                    <label>本岗位专享 AI 分析自定义 Prompt 模板</label>
                    <textarea
                      className="w-full h-48 border border-gray-200 rounded-xl p-3 font-medium text-gray-600 leading-relaxed focus:outline-none focus:border-black font-mono"
                      value={activeSettingsPos.promptTemplate || '重点提取微服务高可用底层攻坚经历，排查由于跳槽频繁或多平台投递可能引起的高冲突锁。'}
                      onChange={(e) => setActiveSettingsPos({ ...activeSettingsPos, promptTemplate: e.target.value })}
                    />
                  </div>
                  <p className="text-xs text-gray-400 font-medium">配置后，模型在大批量解析本岗位求职简历时，会重点关注并在亮点列表中首要抛出 Prompt 中提及的特征词汇。</p>
                </div>
              )}

              {/* Tab 5: Recruiting flow and resume template mapping */}
              {settingsTab === 'process' && (
                <div className="space-y-5 text-xs font-bold text-gray-700">
                  <div className="rounded-2xl border border-blue-100 bg-blue-50/60 p-4">
                    <div className="flex items-center gap-2"><GitBranch className="h-4 w-4 text-blue-600"/><h4 className="text-sm font-black text-gray-950">招聘流程模板</h4></div>
                    <p className="mt-1 font-medium leading-5 text-gray-500">选择后，该岗位下所有候选人按这套流程推进。</p>
                    <select value={selectedFlowTemplateId} onChange={(event) => {
                      const template = flowTemplates.find((item) => item.id === event.target.value);
                      setSelectedFlowTemplateId(event.target.value);
                      if (template) setActiveSettingsPos({ ...activeSettingsPos, recruitingFlowTemplateId: template.id, recruitingStages: template.stages.slice(), recruitingStageConfigs: normalizeRecruitingStageConfigs(template.stages, template.stageConfigs) });
                    }} className="mt-3 h-11 w-full rounded-xl border border-blue-200 bg-white px-3 font-bold text-gray-800">
                      {flowTemplates.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                    </select>
                    <div className="mt-3 flex flex-wrap items-center gap-1.5">{(activeSettingsPos.recruitingStages || []).map((stage, index, array) => <React.Fragment key={`${stage}-${index}`}><span className="rounded-lg border border-blue-100 bg-white px-2 py-1 text-blue-700">{stage}</span>{index < array.length - 1 && <ChevronRight className="h-3 w-3 text-blue-300"/>}</React.Fragment>)}</div>
                  </div>
                  <div className="rounded-2xl border border-indigo-100 bg-indigo-50/60 p-4">
                    <div className="flex items-center gap-2"><Layers className="h-4 w-4 text-indigo-600"/><h4 className="text-sm font-black text-gray-950">简历模板</h4></div>
                    <p className="mt-1 font-medium leading-5 text-gray-500">决定候选人档案的内容结构和优先展示模块。</p>
                    <select value={selectedResumeTemplateId} onChange={(event) => {
                      const template = resumeTemplates.find((item) => item.id === event.target.value);
                      setSelectedResumeTemplateId(event.target.value);
                      setActiveSettingsPos({ ...activeSettingsPos, resumeTemplateId: event.target.value, resumeTemplateName: template?.name });
                    }} className="mt-3 h-11 w-full rounded-xl border border-indigo-200 bg-white px-3 font-bold text-gray-800">
                      {resumeTemplates.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                    </select>
                  </div>
                  <button type="button" onClick={() => setShowTemplateLibrary(true)} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-gray-200 bg-white px-4 text-xs font-bold text-gray-700 hover:border-blue-200 hover:text-blue-700"><Settings2 className="h-4 w-4"/>管理流程与模板库</button>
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

      {/* ======================================================= */}
      {/* MODAL: SINGLE RESUME UPLOAD */}
      {/* ======================================================= */}
      {showSingleUpload && (
        <div className="fixed inset-0 bg-black/60 backdrop-blur-xs flex items-center justify-center z-50 p-4">
          <div className="bg-white rounded-3xl border border-gray-150 max-w-lg w-full overflow-hidden shadow-2xl animate-scale-up">
            <div className="px-6 py-4.5 border-b border-gray-100 flex justify-between items-center bg-gray-50/50">
              <h3 className="font-bold text-sm text-gray-900 tracking-tight flex items-center gap-1.5">
                <Upload className="h-4.5 w-4.5 text-blue-600" />
                <span>手动录入简历要素并运行 AI 解析</span>
              </h3>
              <button
                onClick={() => {
                  onSetSingleUpload(false);
                  setUploadState('idle');
                  setUploadedName('');
                }}
                className="p-1 hover:bg-gray-200 rounded-lg transition-colors cursor-pointer text-gray-400 hover:text-black"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <form onSubmit={handleSingleSubmit} className="p-6 space-y-5 text-xs text-gray-600">
              {uploadState === 'idle' ? (
                <>
                  <div className="border-2 border-dashed border-gray-200 hover:border-blue-500 rounded-2xl p-8 text-center bg-gray-50/50 hover:bg-blue-50/10 cursor-pointer transition-all">
                    <input
                      type="file"
                      onChange={(e) => {
                        const file = e.target.files?.[0];
                        if (file) setUploadedName(file.name);
                      }}
                      className="hidden"
                      id="single_file"
                    />
                    <label htmlFor="single_file" className="cursor-pointer block space-y-2.5">
                      <div className="h-11 w-11 bg-blue-50 text-blue-600 rounded-xl flex items-center justify-center mx-auto font-bold">
                        <Upload className="h-5.5 w-5.5" />
                      </div>
                      <div>
                        <p className="font-bold text-gray-800 font-sans">点击或拖拽上传简历</p>
                        <p className="text-xs text-gray-400 mt-1">支持 PDF, DOCX (最大 10MB)</p>
                      </div>
                    </label>
                  </div>

                  <div className="space-y-1.5">
                    <span className="font-bold text-xs text-gray-400 uppercase tracking-wider block">快捷载入系统演示预设：</span>
                    <button
                      type="button"
                      onClick={() => setUploadedName('样例14_示例院校02.pdf')}
                      className={`w-full p-2.5 rounded-xl border text-left cursor-pointer transition-all font-semibold text-xs ${
                        uploadedName.includes('样例14') ? 'border-neutral-900 bg-neutral-900 text-white' : 'border-gray-200 hover:border-gray-300 bg-white'
                      }`}
                    >
                      样例14_示例院校02.pdf
                    </button>
                  </div>

                  <div className="flex justify-end gap-3 pt-4 border-t border-gray-100">
                    <button
                      type="button"
                      onClick={() => onSetSingleUpload(false)}
                      className="px-4 py-2 border border-gray-200 text-gray-700 font-semibold rounded-xl cursor-pointer hover:bg-gray-50"
                    >
                      取消
                    </button>
                    <button
                      type="submit"
                      disabled={!uploadedName}
                      className="px-6 py-2 bg-neutral-950 hover:bg-black text-white font-bold rounded-xl cursor-pointer disabled:opacity-40 shadow-xs"
                    >
                      运行 AI 结构化导入
                    </button>
                  </div>
                </>
              ) : (
                <div className="py-8 text-center space-y-6">
                  <div className="relative h-20 w-20 mx-auto flex items-center justify-center">
                    <div className="animate-spin rounded-full h-16 w-16 border-b-2 border-neutral-900" />
                    <Sparkles className="h-5 w-5 text-blue-500 absolute animate-pulse" />
                  </div>

                  <div className="space-y-1">
                    <p className="font-bold text-gray-900 text-sm">
                      {uploadState === 'uploading' && '简历数据同步传输中...'}
                      {uploadState === 'parsing' && '正在匹配岗位 AI 模版并结构化字段...'}
                      {uploadState === 'success' && '成功！已归档并在岗位看板显示'}
                    </p>
                    <p className="text-xs text-gray-400 font-medium">
                      {uploadState === 'parsing' && '正在提取核心特长、工作、教育履历，排重无重复锁中...'}
                    </p>
                  </div>

                  {uploadState === 'success' && (
                    <button
                      type="button"
                      onClick={() => {
                        onSetSingleUpload(false);
                        setUploadState('idle');
                        setUploadedName('');
                      }}
                      className="px-6 py-2 bg-neutral-950 text-white font-bold rounded-xl"
                    >
                      返回职位控制中心
                    </button>
                  )}
                </div>
              )}
            </form>
          </div>
        </div>
      )}

      {/* ======================================================= */}
      {/* MODAL: BULK RESUMES UPLOAD */}
      {/* ======================================================= */}
      {showBulkUpload && (
        <div className="fixed inset-0 bg-black/60 backdrop-blur-xs flex items-center justify-center z-50 p-4">
          <div className="bg-white rounded-3xl border border-gray-150 max-w-xl w-full overflow-hidden shadow-2xl animate-scale-up">
            <div className="px-6 py-4.5 border-b border-gray-100 flex justify-between items-center bg-gray-50/50">
              <h3 className="font-bold text-sm text-gray-900 tracking-tight flex items-center gap-1.5">
                <Layers className="h-4.5 w-4.5 text-blue-600" />
                <span>批量简历高并发智能导入队列</span>
              </h3>
              <button
                onClick={() => {
                  onSetBulkUpload(false);
                  // Only clear queue if we are not actively processing in the background!
                  if (!isBulkProcessing) {
                    onSetBulkQueue([]);
                  }
                }}
                className="p-1 hover:bg-gray-200 rounded-lg transition-colors cursor-pointer text-gray-400 hover:text-black"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <div className="p-6 space-y-5 text-xs text-gray-600">
              {/* 是否选择AI分析选项 */}
              <div className="p-4 bg-blue-50/40 border border-blue-100/50 rounded-2xl flex items-center justify-between">
                <div className="space-y-0.5">
                  <div className="flex items-center gap-1.5 text-gray-950 font-bold">
                    <Sparkles className="h-4 w-4 text-blue-600" />
                    <span>是否启用 AI 智能分析评估</span>
                  </div>
                  <p className="text-xs text-gray-400 font-medium">开启后，批量导入时将自动运行大模型对候选人进行多维评分 and 总结画像。</p>
                </div>
                <button
                  type="button"
                  onClick={() => onSetIsAiAnalysisEnabled(!isAiAnalysisEnabled)}
                  className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none ${
                    isAiAnalysisEnabled ? 'bg-blue-600' : 'bg-gray-200'
                  }`}
                >
                  <span
                    className={`pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow-xs ring-0 transition duration-200 ease-in-out ${
                      isAiAnalysisEnabled ? 'translate-x-5' : 'translate-x-0'
                    }`}
                  />
                </button>
              </div>

              {bulkQueue.length === 0 ? (
                <div className="border-2 border-dashed border-gray-200 hover:border-blue-500 rounded-2xl p-10 text-center bg-gray-50/50 cursor-pointer">
                  <div className="h-11 w-11 bg-blue-50 text-blue-600 rounded-xl flex items-center justify-center mx-auto font-bold mb-3">
                    <Layers className="h-5.5 w-5.5" />
                  </div>
                  <p className="font-bold text-gray-800">拖拽多份简历文件包到此处</p>
                  <p className="text-xs text-gray-400 mt-1">支持一次性拖拽最大50份 PDF/DOCX (AI 并发解析)</p>

                  <div className="pt-4 max-w-xs mx-auto">
                    <button
                      onClick={() => handleAddBulkQueue([
                        '样例06_示例院校07_后端专家.pdf',
                        '样例03_示例院校06_高重合.docx',
                        '样例07_示例院校03.docx'
                      ])}
                      className="bg-white border border-gray-200 hover:border-gray-300 font-bold p-2 text-xs rounded-lg text-gray-700 w-full cursor-pointer"
                    >
                      加载 Demo 批量上传队列演示 (3份)
                    </button>
                  </div>
                </div>
              ) : (
                <div className="space-y-4">
                  <div className="max-h-60 overflow-y-auto space-y-2 pr-1">
                    {bulkQueue.map((item, idx) => (
                      <div key={idx} className="bg-gray-50 border border-gray-150 p-3 rounded-xl flex justify-between items-center text-xs font-semibold">
                        <div className="flex items-center space-x-2.5">
                          <FileText className="h-4.5 w-4.5 text-gray-400" />
                          <div>
                            <p className="text-gray-800">{item.name}</p>
                            <p className="text-xs text-gray-400 font-mono mt-0.5">{item.size}</p>
                          </div>
                        </div>

                        <div className="flex items-center space-x-3 text-right">
                          <span className={`text-xs font-bold ${
                            item.status === 'success' ? 'text-emerald-600' :
                            item.status === 'parsing' ? 'text-blue-600' :
                            item.status === 'uploading' ? 'text-amber-600' :
                            'text-gray-400'
                          }`}>
                            {item.status === 'waiting' && '等待排队'}
                            {item.status === 'uploading' && '传输中'}
                            {item.status === 'parsing' && 'AI 提取中'}
                            {item.status === 'success' && '同步建档'}
                          </span>
                          <div className="w-16 bg-gray-200 h-1 rounded-full overflow-hidden">
                            <div className="h-full bg-neutral-900 transition-all duration-300" style={{ width: `${item.progress}%` }} />
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>

                  <div className="flex justify-between items-center pt-3 border-t border-gray-100">
                    <span className="font-bold text-gray-400 text-xs">队列状态: {isBulkProcessing ? '并发线程提取中 (后台运行)...' : '排队空闲'}</span>
                    <div className="flex space-x-2">
                      <button
                        onClick={() => {
                          onSetBulkQueue([]);
                          onSetIsBulkProcessing(false);
                        }}
                        disabled={isBulkProcessing}
                        className="px-4 py-2 border border-gray-200 text-gray-700 font-semibold rounded-xl cursor-pointer hover:bg-gray-50 disabled:opacity-30"
                      >
                        清空
                      </button>
                      <button
                        onClick={handleStartBulkProcess}
                        disabled={isBulkProcessing}
                        className="px-6 py-2 bg-neutral-950 text-white font-bold rounded-xl cursor-pointer hover:bg-black disabled:opacity-40"
                      >
                        {isBulkProcessing ? '正在后台运行' : '开始批量高并发导入'}
                      </button>
                    </div>
                  </div>
                  {isBulkProcessing && (
                    <p className="text-xs text-amber-600 font-semibold bg-amber-50 border border-amber-100 p-2.5 rounded-xl text-center">
                      💡 提示：批量导入已转入后台线程高并发运行（不占用主页面，您可以关闭此弹窗或浏览其他页面，顶部及岗位管理栏可实时查看传输进度）。
                    </p>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {showTemplateLibrary && (
        <div className="fixed inset-0 z-[180] flex items-center justify-center bg-slate-950/45 p-4 backdrop-blur-sm">
          <button className="absolute inset-0" onClick={() => setShowTemplateLibrary(false)} aria-label="关闭流程与模板库" />
          <section className="relative flex max-h-[94vh] w-full max-w-7xl flex-col overflow-hidden rounded-3xl bg-white shadow-2xl">
            <header className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-6 py-4">
              <div><h3 className="text-lg font-black text-slate-950">岗位流程与模板库</h3><p className="mt-1 text-xs text-slate-500">统一维护可复用模板；新建或编辑岗位时可直接选择并完成匹配。</p></div>
              <button onClick={() => setShowTemplateLibrary(false)} className="rounded-xl border border-slate-200 p-2 text-slate-500 hover:bg-slate-50"><X className="h-4 w-4"/></button>
            </header>
            <div className="min-h-0 flex-1 overflow-auto p-6"><RecruitingFlowTemplateSettings /></div>
          </section>
        </div>
      )}

      {/* ======================================================= */}
      {/* POPUP: ADD NEW POSITION FORM */}
      {/* ======================================================= */}
      {isAddingPosition && (
        <div className="fixed inset-0 bg-black/60 backdrop-blur-xs flex items-center justify-center z-50 p-4">
          <div className="bg-white rounded-3xl border border-gray-150 max-w-2xl w-full overflow-hidden shadow-2xl animate-scale-up">
            <div className="px-6 py-4.5 border-b border-gray-100 flex justify-between items-center bg-gray-50/50">
              <h3 className="font-bold text-sm text-gray-900 tracking-tight flex items-center gap-1.5">
                <FolderPlus className="h-4.5 w-4.5 text-blue-600" />
                <span>新建企业招聘岗位</span>
              </h3>
              <button onClick={() => setIsAddingPosition(false)} className="p-1 hover:bg-gray-200 rounded-lg text-gray-400 hover:text-black">
                <X className="h-5 w-5" />
              </button>
            </div>

            <form onSubmit={handleAddPositionSubmit} className="p-6 space-y-4 text-xs text-gray-600">
              <div className="space-y-1.5">
                <label className="font-bold text-gray-700">招聘岗位名称 (JD title)</label>
                <input
                  type="text"
                  placeholder="如：资深Java研发专家 (高并发、多线程方向)"
                  value={newPosTitle}
                  onChange={(e) => setNewPosTitle(e.target.value)}
                  className="w-full bg-gray-50 border border-gray-200 focus:border-black rounded-xl p-3 text-xs font-semibold focus:outline-none"
                  required
                />
              </div>

              <div className="space-y-1.5">
                <label className="font-bold text-gray-700">所属部门</label>
                <select
                  value={newPosDept}
                  onChange={(e) => setNewPosDept(e.target.value)}
                  className="w-full bg-gray-50 border border-gray-200 rounded-xl p-3 font-semibold text-xs text-gray-700 focus:outline-none"
                >
                  <option value="研发中心">研发中心 (R&D)</option>
                  <option value="高级产品组">高级产品组 (Product)</option>
                  <option value="核心架构演进部">核心架构演进部 (Architecture)</option>
                  <option value="商务运营中台">商务运营中台 (Operations)</option>
                </select>
              </div>

              <div className="grid grid-cols-2 gap-4">
                <div className="space-y-1.5">
                  <label className="font-bold text-gray-700">招聘人数</label>
                  <input
                    type="number"
                    placeholder="例如: 2"
                    value={newPosHeadcount}
                    onChange={(e) => setNewPosHeadcount(e.target.value)}
                    className="w-full bg-gray-50 border border-gray-200 focus:border-black rounded-xl p-3 text-xs font-semibold focus:outline-none"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="font-bold text-gray-700">薪资带宽</label>
                  <input
                    type="text"
                    placeholder="例如: 25k - 40k"
                    value={newPosSalary}
                    onChange={(e) => setNewPosSalary(e.target.value)}
                    className="w-full bg-gray-50 border border-gray-200 focus:border-black rounded-xl p-3 text-xs font-semibold focus:outline-none"
                  />
                </div>
              </div>

              <div className="grid gap-4 border-t border-gray-100 pt-4 md:grid-cols-2">
                <div className="space-y-1.5">
                  <label className="flex items-center gap-1.5 font-bold text-gray-700"><GitBranch className="h-3.5 w-3.5 text-blue-600"/>招聘流程模板</label>
                  <select value={newFlowTemplateId} onChange={(event) => setNewFlowTemplateId(event.target.value)} className="w-full rounded-xl border border-blue-200 bg-blue-50/40 p-3 text-xs font-bold text-gray-800">
                    {flowTemplates.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                  </select>
                </div>
                <div className="space-y-1.5">
                  <label className="flex items-center gap-1.5 font-bold text-gray-700"><Layers className="h-3.5 w-3.5 text-indigo-600"/>简历模板</label>
                  <select value={newResumeTemplateId} onChange={(event) => setNewResumeTemplateId(event.target.value)} className="w-full rounded-xl border border-indigo-200 bg-indigo-50/40 p-3 text-xs font-bold text-gray-800">
                    {resumeTemplates.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                  </select>
                </div>
              </div>

              <div className="flex justify-end gap-3 pt-4 border-t border-gray-100">
                <button
                  type="button"
                  onClick={() => setIsAddingPosition(false)}
                  className="px-4 py-2 border border-gray-200 text-gray-700 font-semibold rounded-xl cursor-pointer hover:bg-gray-50"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="px-6 py-2 bg-neutral-950 hover:bg-black text-white font-bold rounded-xl cursor-pointer shadow-xs"
                >
                  创建并启用岗位
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {showUnifiedInterviewModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-xs">
          <section className="w-full max-w-xl overflow-hidden rounded-3xl border border-gray-100 bg-white shadow-2xl">
            <div className="flex items-center justify-between bg-gradient-to-r from-violet-700 to-indigo-800 p-5 text-white">
              <div className="flex items-center gap-2.5"><Video className="h-5 w-5"/><div><h3 className="text-base font-extrabold">岗位管理统一推进面试</h3><p className="mt-0.5 text-xs text-white/70">当前岗位筛选结果会默认使用正在查看的岗位。</p></div></div>
              <button onClick={() => setShowUnifiedInterviewModal(false)} className="rounded-lg p-1 text-white/70 hover:bg-white/10 hover:text-white"><X className="h-5 w-5"/></button>
            </div>
            <div className="space-y-4 p-6 text-xs">
              <div className="rounded-2xl border border-blue-100 bg-blue-50 p-3 leading-5 text-blue-800">
                已选择 <b>{selectedScreenCandidateIds.length}</b> 位候选人。岗位管理本身已经处在岗位上下文中，因此系统默认绑定当前岗位；如果需要改到其他岗位，可以在下方重新选择。
              </div>
              <div>
                <label className="mb-1.5 block font-bold text-gray-700">推进岗位</label>
                <select value={unifiedTargetPositionId} onChange={(event) => setUnifiedTargetPositionId(event.target.value)} className="w-full rounded-xl border border-gray-250 bg-white p-3 font-bold text-gray-800 outline-none focus:border-violet-500">
                  <option value="">请选择岗位</option>
                  {positions.filter((position) => position.status !== '已结束').map((position) => <option key={position.id} value={position.id}>{position.title} · {position.department}</option>)}
                </select>
              </div>
              {unifiedTargetPositionId && (() => {
                const target = positions.find((position) => position.id === unifiedTargetPositionId);
                if (!target) return null;
                const flow = target.recruitingStages || [];
                return <div className="rounded-2xl border border-slate-200 bg-slate-50 p-3"><p className="font-black text-slate-900">按岗位招聘流程推进</p><div className="mt-2 flex flex-wrap items-center gap-1.5">{flow.map((stage, index) => <React.Fragment key={`${stage}-${index}`}><span className="rounded-lg border border-slate-200 bg-white px-2 py-1 font-bold text-slate-700">{stage}</span>{index < flow.length - 1 && <ChevronRight className="h-3 w-3 text-slate-300"/>}</React.Fragment>)}</div></div>;
              })()}
              <div className="rounded-2xl border border-gray-200 p-3 text-gray-600">
                确认后会统一完成：<b className="text-gray-900">绑定岗位 → 标记简历筛选通过 → 进入该岗位第一个面试节点</b>。每位候选人的选时链接仍然独立生成；如误推进，可多选后点击“撤回推进”。
              </div>
              <div className="flex justify-end gap-3 border-t border-gray-100 pt-3">
                <button onClick={() => setShowUnifiedInterviewModal(false)} className="rounded-xl bg-gray-100 px-4 py-2 font-bold text-gray-700">取消</button>
                <button onClick={confirmUnifiedInterview} disabled={!unifiedTargetPositionId} className="inline-flex items-center gap-1.5 rounded-xl bg-violet-600 px-5 py-2 font-extrabold text-white hover:bg-violet-700 disabled:bg-gray-300"><Video className="h-3.5 w-3.5"/>确认统一推进面试</button>
              </div>
            </div>
          </section>
        </div>
      )}

      {/* Transfer to Talent Pool Modal */}
      {showTransferModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-xs select-none">
          <div className="bg-white rounded-3xl border border-gray-150 p-6 w-full max-w-md shadow-2xl animate-scale-in">
            <div className="flex items-center space-x-2.5 pb-4 border-b border-gray-150">
              <div className="h-9 w-9 bg-blue-50 text-blue-600 rounded-xl flex items-center justify-center">
                <Folder className="h-5 w-5 text-blue-500" />
              </div>
              <div>
                <h3 className="font-black text-sm text-gray-950">转入企业人才备存库</h3>
                <p className="text-xs text-gray-400 font-semibold mt-0.5 font-sans">请选择细分的目标人才库类别</p>
              </div>
            </div>

            <div className="py-5 space-y-4">
              <div className="p-3 bg-gray-50 rounded-2xl border border-gray-200 flex items-center space-x-3">
                <span className="h-8 w-8 bg-blue-600 text-white rounded-full flex items-center justify-center font-bold text-xs">
                  {candidateToTransfer?.name ? candidateToTransfer.name.substring(0, 1) : '👤'}
                </span>
                <div>
                  <p className="font-bold text-xs text-gray-950">{candidateToTransfer?.name}</p>
                  <p className="text-xs text-gray-400 font-semibold mt-0.5">意向岗位：{candidateToTransfer?.position}</p>
                </div>
              </div>

              <div className="space-y-2">
                <label className="text-[10.5px] text-gray-500 font-black uppercase tracking-wider block">可选择的目标分类层级：</label>
                <div className="max-h-52 overflow-y-auto space-y-1.5 pr-1">
                  {getTalentPoolFolders().map((folder: any) => {
                    const isSelected = selectedFolderId === folder.id;
                    return (
                      <button
                        key={folder.id}
                        type="button"
                        onClick={() => setSelectedFolderId(folder.id)}
                        className={`w-full flex items-center justify-between p-3 rounded-xl border text-left transition-all cursor-pointer ${
                          isSelected
                            ? 'border-blue-600 bg-blue-50 text-blue-700 font-bold'
                            : 'border-gray-200 bg-white text-gray-700 hover:border-gray-400'
                        }`}
                      >
                        <span className="text-xs truncate font-bold">{folder.name}</span>
                        <span className={`text-xs px-2 py-0.5 rounded-full font-bold ${
                          isSelected ? 'bg-blue-600 text-white' : 'bg-gray-100 text-gray-500'
                        }`}>
                          {folder.id === 'all' ? '默认' : '特定'}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>
            </div>

            <div className="flex items-center justify-end space-x-2 border-t border-gray-150 pt-4">
              <button
                type="button"
                onClick={() => {
                  setShowTransferModal(false);
                  setCandidateToTransfer(null);
                }}
                className="px-4 py-2 bg-gray-50 hover:bg-gray-100 text-gray-700 text-xs font-bold rounded-xl border border-gray-200 transition-all cursor-pointer"
              >
                取消
              </button>
              <button
                type="button"
                onClick={handleConfirmTransfer}
                className="px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white text-xs font-black rounded-xl transition-all shadow-sm cursor-pointer"
              >
                确认转移并归档
              </button>
            </div>
          </div>
        </div>
      )}

    </div>
  );
}
