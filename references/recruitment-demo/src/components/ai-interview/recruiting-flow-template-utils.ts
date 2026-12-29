import type { RecruitingStageConfig } from '../../types';
export interface RecruitingFlowTemplate {
  id: string;
  name: string;
  description: string;
  /**
   * 只保存系统固定节点名称。HR/业务面试可以重复出现；
   * 展示时系统会按整条招聘流程中的人工面试顺序自动标记一面、二面、三面……
   */
  stages: string[];
  /** 与 stages 按索引对应，保存该节点的线上/线下、选时与面试官分配规则。 */
  stageConfigs?: RecruitingStageConfig[];
  builtin?: boolean;
  updatedAt: string;
}

export interface RecruitingStageOption {
  id: string;
  label: string;
  description: string;
  category: 'resume' | 'interview' | 'decision';
}

export const FIXED_RECRUITING_STAGE_OPTIONS: RecruitingStageOption[] = [
  { id: 'hr_resume_screen', label: 'HR简历筛选', description: 'HR确认候选人简历是否进入后续招聘流程', category: 'resume' },
  { id: 'ai_interview', label: 'AI面试', description: '由AI面试官执行标准化面试与评价', category: 'interview' },
  { id: 'hr_interview', label: 'HR面试', description: 'HR执行面试；重复添加时系统自动标记面试轮次', category: 'interview' },
  { id: 'business_resume_screen', label: '业务部门简历筛选', description: '业务部门确认候选人简历是否通过', category: 'resume' },
  { id: 'business_interview', label: '业务部门面试', description: '用人部门执行面试；重复添加时系统自动标记面试轮次', category: 'interview' },
  { id: 'offer', label: 'Offer', description: '录用审批、Offer发送与候选人确认', category: 'decision' },
  { id: 'pending_onboard', label: '待入职', description: 'Offer确认后进入待入职管理', category: 'decision' }
];

export const FIXED_RECRUITING_STAGE_LABELS = FIXED_RECRUITING_STAGE_OPTIONS.map(item => item.label);

export const RECRUITING_FLOW_TEMPLATES_STORAGE_KEY = 's_recruiting_flow_templates_v2';
export const DEFAULT_RECRUITING_FLOW_TEMPLATE_STORAGE_KEY = 's_default_recruiting_flow_template_v2';
export const RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT = 's-recruiting-flow-templates:changed';

export function defaultRecruitingStageConfig(stage: string): RecruitingStageConfig {
  const canonical = canonicalizeRecruitingStage(stage) || stage;
  if (canonical === 'AI面试') {
    return { stage: canonical, meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool', candidateNoticeChannels: ['sms', 'email', 'system'], interviewerNoticeChannels: [] };
  }
  if (canonical === 'HR面试' || canonical === '业务部门面试') {
    return { stage: canonical, meetingMode: 'online', bookingMode: 'candidate-select', interviewerAssignment: 'auto-pool', offlineAddress: '', candidateNoticeChannels: ['sms', 'email', 'system'], interviewerNoticeChannels: ['email', 'system'] };
  }
  return { stage: canonical };
}

export function normalizeRecruitingStageConfigs(stages: string[], configs?: RecruitingStageConfig[]) {
  const normalizedStages = normalizeRecruitingStages(stages);
  return normalizedStages.map((stage, index) => {
    const old = configs?.[index];
    const base = defaultRecruitingStageConfig(stage);
    if (!old) return base;
    const next: RecruitingStageConfig = { ...base, ...old, stage };
    if (stage === 'AI面试') {
      next.meetingMode = 'online';
      next.bookingMode = 'candidate-select';
      next.interviewerAssignment = 'auto-pool';
      next.offlineAddress = '';
      next.candidateNoticeChannels = next.candidateNoticeChannels?.length ? next.candidateNoticeChannels : ['sms', 'email', 'system'];
      next.interviewerNoticeChannels = [];
    }
    if (stage === 'HR面试' || stage === '业务部门面试') {
      next.candidateNoticeChannels = next.candidateNoticeChannels?.length ? next.candidateNoticeChannels : ['sms', 'email', 'system'];
      next.interviewerNoticeChannels = next.interviewerNoticeChannels?.length ? next.interviewerNoticeChannels : ['email', 'system'];
    }
    if (stage !== 'HR面试' && stage !== '业务部门面试' && stage !== 'AI面试') {
      return { stage };
    }
    return next;
  });
}

export function stageConfigForRuntimeLabel(stages: string[], configs: RecruitingStageConfig[] | undefined, runtimeLabel: string) {
  const runtime = expandRecruitingStagesForRuntime(stages);
  const index = runtime.indexOf(runtimeLabel);
  const normalized = normalizeRecruitingStageConfigs(stages, configs);
  if (index >= 0) return normalized[index];
  const canonical = canonicalizeRecruitingStage(runtimeLabel);
  const fallbackIndex = normalizeRecruitingStages(stages).findIndex(stage => stage === canonical);
  return normalized[Math.max(0, fallbackIndex)] || defaultRecruitingStageConfig(canonical);
}

export const BUILTIN_RECRUITING_FLOW_TEMPLATES: RecruitingFlowTemplate[] = [
  {
    id: 'flow-standard',
    name: '标准岗位招聘流程',
    description: '适合产品、运营、职能等多数岗位：HR筛选 → AI面试 → HR面试 → 业务筛选 → 业务面试 → Offer。',
    stages: ['HR简历筛选', 'AI面试', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职'],
    builtin: true,
    updatedAt: '2026-08-17T00:00:00.000Z'
  },
  {
    id: 'flow-tech',
    name: '研发技术岗位流程',
    description: '适合研发、架构、算法岗位：业务面试重复两次，系统自动显示为二面、三面。',
    stages: ['HR简历筛选', 'AI面试', 'HR面试', '业务部门简历筛选', '业务部门面试', '业务部门面试', 'Offer', '待入职'],
    builtin: true,
    updatedAt: '2026-08-17T00:00:00.000Z'
  },
  {
    id: 'flow-fast',
    name: '精简快速招聘流程',
    description: '适合急招或低轮次岗位：HR筛选 → HR面试 → 业务筛选 → Offer。',
    stages: ['HR简历筛选', 'HR面试', '业务部门简历筛选', 'Offer', '待入职'],
    builtin: true,
    updatedAt: '2026-08-17T00:00:00.000Z'
  }
];

function canUseStorage() {
  return typeof window !== 'undefined' && typeof window.localStorage !== 'undefined';
}

function stripRoundSuffix(value: string) {
  return (value || '')
    .replace(/^\s*\d+[\.、]\s*/, '')
    .replace(/\s*[（(](?:一|二|三|四|五|六|七|八|九|十|\d+)面[）)]\s*$/, '')
    .trim();
}

/** 把历史版本中的自由文本节点迁移为系统固定节点。 */
export function canonicalizeRecruitingStage(value: string): string {
  const raw = stripRoundSuffix(value);
  const lower = raw.toLowerCase();
  if (!raw) return '';
  if (/待入职|入职待办|onboard/.test(lower)) return '待入职';
  if (/offer|录用|发放/.test(lower)) return 'Offer';
  if (/业务.*简历.*(确认|筛选)|部门.*简历.*(确认|筛选)|业务部门简历确认|业务确认/.test(raw)) return '业务部门简历筛选';
  if (/ai/.test(lower) && /面试|面/.test(raw)) return 'AI面试';
  if (/技术.*(面|复试)|专业.*(面|复试)|业务.*(面试|一面|二面|三面|复试|终面)|部门.*(面试|一面|二面|三面|复试|终面)/.test(raw)) return '业务部门面试';
  if (/hr.*(面|初试)|一面|电话面|hr面试|hr一面|hr二面/.test(lower)) return 'HR面试';
  if (/简历筛选|简历初筛|hr初筛|筛选通过/.test(raw)) return 'HR简历筛选';
  if (FIXED_RECRUITING_STAGE_LABELS.includes(raw)) return raw;
  // 旧流程里“技术一面/技术二面”等已经在上面迁移；其余无法识别的面试文本统一归为业务部门面试，避免AI状态机出现自由文本节点。
  if (/面试|一面|二面|三面|复试|终面/.test(raw)) return '业务部门面试';
  return '';
}

export function normalizeRecruitingStages(stages: string[]) {
  const normalized = (stages || []).map(canonicalizeRecruitingStage).filter(Boolean);
  return normalized.length >= 2 ? normalized : BUILTIN_RECRUITING_FLOW_TEMPLATES[0].stages.slice();
}

const ROUND_NAMES = ['一面', '二面', '三面', '四面', '五面', '六面', '七面', '八面', '九面', '十面'];

/**
 * 底层仍然是固定节点；只在UI和候选人运行态中生成唯一的轮次标签。
 * AI面试不占人工面试轮次，HR面试/业务部门面试共同累计一面、二面、三面……
 */
export function expandRecruitingStagesForRuntime(stages: string[]) {
  let humanInterviewRound = 0;
  return normalizeRecruitingStages(stages).map(stage => {
    if (stage === 'HR面试' || stage === '业务部门面试') {
      humanInterviewRound += 1;
      const round = ROUND_NAMES[humanInterviewRound - 1] || `第${humanInterviewRound}面`;
      return `${stage}（${round}）`;
    }
    return stage;
  });
}

export function recruitingStageDisplayLabel(stage: string, stages: string[], index: number) {
  return expandRecruitingStagesForRuntime(stages)[index] || stage;
}

function normalizeTemplates(items: RecruitingFlowTemplate[]) {
  const seen = new Set<string>();
  return items.filter(item => {
    if (!item?.id || seen.has(item.id)) return false;
    seen.add(item.id);
    return Array.isArray(item.stages) && item.stages.length > 0;
  }).map(item => { const stages = normalizeRecruitingStages(item.stages); return { ...item, stages, stageConfigs: normalizeRecruitingStageConfigs(stages, item.stageConfigs) }; });
}

export function readRecruitingFlowTemplates(): RecruitingFlowTemplate[] {
  if (!canUseStorage()) return BUILTIN_RECRUITING_FLOW_TEMPLATES;
  try {
    // 兼容旧版本本地数据，并在读取时自动迁移成固定节点。
    const raw = window.localStorage.getItem(RECRUITING_FLOW_TEMPLATES_STORAGE_KEY)
      || window.localStorage.getItem('s_recruiting_flow_templates_v1');
    const stored = raw ? normalizeTemplates(JSON.parse(raw) as RecruitingFlowTemplate[]) : [];
    const storedById = new Map(stored.map(item => [item.id, item]));
    const merged = [
      ...BUILTIN_RECRUITING_FLOW_TEMPLATES.map(item => storedById.has(item.id) && !storedById.get(item.id)?.builtin ? storedById.get(item.id)! : item),
      ...stored.filter(item => !BUILTIN_RECRUITING_FLOW_TEMPLATES.some(builtin => builtin.id === item.id))
    ];
    const normalized = normalizeTemplates(merged);
    window.localStorage.setItem(RECRUITING_FLOW_TEMPLATES_STORAGE_KEY, JSON.stringify(normalized));
    return normalized;
  } catch {
    return BUILTIN_RECRUITING_FLOW_TEMPLATES;
  }
}

export function writeRecruitingFlowTemplates(items: RecruitingFlowTemplate[]) {
  if (!canUseStorage()) return;
  const normalized = normalizeTemplates(items);
  window.localStorage.setItem(RECRUITING_FLOW_TEMPLATES_STORAGE_KEY, JSON.stringify(normalized));
  window.dispatchEvent(new CustomEvent(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT));
}

export function readDefaultRecruitingFlowTemplateId() {
  if (!canUseStorage()) return 'flow-standard';
  return window.localStorage.getItem(DEFAULT_RECRUITING_FLOW_TEMPLATE_STORAGE_KEY)
    || window.localStorage.getItem('s_default_recruiting_flow_template_v1')
    || 'flow-standard';
}

export function writeDefaultRecruitingFlowTemplateId(id: string) {
  if (!canUseStorage()) return;
  window.localStorage.setItem(DEFAULT_RECRUITING_FLOW_TEMPLATE_STORAGE_KEY, id);
  window.dispatchEvent(new CustomEvent(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT));
}

export function getDefaultRecruitingFlowStages() {
  const templates = readRecruitingFlowTemplates();
  const id = readDefaultRecruitingFlowTemplateId();
  return normalizeRecruitingStages((templates.find(item => item.id === id) || templates[0] || BUILTIN_RECRUITING_FLOW_TEMPLATES[0]).stages);
}

export function getDefaultRecruitingFlowStageConfigs() {
  const templates = readRecruitingFlowTemplates();
  const id = readDefaultRecruitingFlowTemplateId();
  const template = templates.find(item => item.id === id) || templates[0] || BUILTIN_RECRUITING_FLOW_TEMPLATES[0];
  return normalizeRecruitingStageConfigs(template.stages, template.stageConfigs);
}

export function resetRecruitingFlowTemplates() {
  if (!canUseStorage()) return;
  window.localStorage.setItem(RECRUITING_FLOW_TEMPLATES_STORAGE_KEY, JSON.stringify(BUILTIN_RECRUITING_FLOW_TEMPLATES));
  window.localStorage.setItem(DEFAULT_RECRUITING_FLOW_TEMPLATE_STORAGE_KEY, 'flow-standard');
  window.dispatchEvent(new CustomEvent(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT));
}
