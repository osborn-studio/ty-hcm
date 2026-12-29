export interface ResumeTemplate {
  id: string;
  name: string;
  description: string;
  sections: string[];
  builtin?: boolean;
  updatedAt: string;
  sourceType?: 'system' | 'uploaded' | 'ai-generated';
  sourceFileName?: string;
  sourceFileSize?: number;
  sourceFileType?: string;
  styleSummary?: string;
  formatRequirements?: string[];
  generatedStyleName?: string;
  analyzedAt?: string;
}

export const RESUME_SECTION_OPTIONS = [
  '基本信息', '求职意向', '教育经历', '工作经历', '项目经历', '技能/证书', '作品集/链接', '自我评价'
];

export const RESUME_TEMPLATES_STORAGE_KEY = 's_resume_templates_v1';
export const DEFAULT_RESUME_TEMPLATE_STORAGE_KEY = 's_default_resume_template_v1';
export const RESUME_TEMPLATES_CHANGED_EVENT = 's-resume-templates:changed';

export const BUILTIN_RESUME_TEMPLATES: ResumeTemplate[] = [
  { id:'resume-standard', name:'通用标准简历样式', description:'系统示例：标准单栏布局，适用于多数岗位。', sections:['基本信息','求职意向','教育经历','工作经历','项目经历','技能/证书'], builtin:true, sourceType:'system', styleSummary:'标准单栏 · 信息层级清晰 · 工作经历优先', formatRequirements:['单栏A4版式','经历按时间倒序','标题与正文层级明确'], updatedAt:'2026-08-17T00:00:00.000Z' },
  { id:'resume-tech', name:'研发技术简历样式', description:'系统示例：突出技术栈、工程实践和项目复杂度。', sections:['基本信息','教育经历','工作经历','项目经历','技能/证书','作品集/链接'], builtin:true, sourceType:'system', styleSummary:'技术项目优先 · 技能标签集中 · 作品链接突出', formatRequirements:['项目经历优先展示','技术栈使用标签呈现','保留GitHub/作品链接'], updatedAt:'2026-08-17T00:00:00.000Z' },
  { id:'resume-product', name:'产品/运营简历样式', description:'系统示例：突出业务结果、数据指标和项目成果。', sections:['基本信息','求职意向','教育经历','工作经历','项目经历','作品集/链接'], builtin:true, sourceType:'system', styleSummary:'业务成果优先 · 数据指标突出 · 项目案例清晰', formatRequirements:['成果使用量化指标','项目说明按背景-动作-结果','控制在2页内'], updatedAt:'2026-08-17T00:00:00.000Z' }
];

function canUseStorage(){ return typeof window!=='undefined' && typeof window.localStorage!=='undefined'; }
function normalize(items:ResumeTemplate[]){
  const seen=new Set<string>();
  return (items||[])
    .filter(item=>item?.id&&!seen.has(item.id)&&seen.add(item.id))
    .map(item=>({
      ...item,
      sourceType:item.sourceType || (item.builtin?'system':'uploaded'),
      sections:(item.sections||[]).filter(section=>RESUME_SECTION_OPTIONS.includes(section)),
      formatRequirements:Array.isArray(item.formatRequirements)?item.formatRequirements.filter(Boolean):[]
    }));
}
export function readResumeTemplates(){ if(!canUseStorage())return BUILTIN_RESUME_TEMPLATES; try{const raw=window.localStorage.getItem(RESUME_TEMPLATES_STORAGE_KEY);const stored=raw?normalize(JSON.parse(raw)):[];const storedIds=new Set(stored.map(item=>item.id));const merged=normalize([...stored,...BUILTIN_RESUME_TEMPLATES.filter(item=>!storedIds.has(item.id))]);window.localStorage.setItem(RESUME_TEMPLATES_STORAGE_KEY,JSON.stringify(merged));return merged;}catch{return BUILTIN_RESUME_TEMPLATES;} }
export function writeResumeTemplates(items:ResumeTemplate[]){ if(!canUseStorage())return;window.localStorage.setItem(RESUME_TEMPLATES_STORAGE_KEY,JSON.stringify(normalize(items)));window.dispatchEvent(new CustomEvent(RESUME_TEMPLATES_CHANGED_EVENT)); }
export function readDefaultResumeTemplateId(){ if(!canUseStorage())return 'resume-standard';return window.localStorage.getItem(DEFAULT_RESUME_TEMPLATE_STORAGE_KEY)||'resume-standard'; }
export function writeDefaultResumeTemplateId(id:string){ if(!canUseStorage())return;window.localStorage.setItem(DEFAULT_RESUME_TEMPLATE_STORAGE_KEY,id);window.dispatchEvent(new CustomEvent(RESUME_TEMPLATES_CHANGED_EVENT)); }
export function getDefaultResumeTemplate(){ const templates=readResumeTemplates();return templates.find(item=>item.id===readDefaultResumeTemplateId())||templates[0]||BUILTIN_RESUME_TEMPLATES[0]; }
export function resetResumeTemplates(){ if(!canUseStorage())return;window.localStorage.setItem(RESUME_TEMPLATES_STORAGE_KEY,JSON.stringify(BUILTIN_RESUME_TEMPLATES));window.localStorage.setItem(DEFAULT_RESUME_TEMPLATE_STORAGE_KEY,'resume-standard');window.dispatchEvent(new CustomEvent(RESUME_TEMPLATES_CHANGED_EVENT)); }
