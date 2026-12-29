import React, { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowDown, ArrowUp, Copy, FileText, GitBranch, Plus, Save, Sparkles, Star, Trash2, UploadCloud, WandSparkles, X } from 'lucide-react';
import {
  FIXED_RECRUITING_STAGE_OPTIONS,
  RecruitingFlowTemplate,
  defaultRecruitingStageConfig,
  normalizeRecruitingStageConfigs,
  readDefaultRecruitingFlowTemplateId,
  readRecruitingFlowTemplates,
  RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT,
  writeDefaultRecruitingFlowTemplateId,
  writeRecruitingFlowTemplates
} from './recruiting-flow-template-utils';
import {
  RESUME_SECTION_OPTIONS,
  RESUME_TEMPLATES_CHANGED_EVENT,
  ResumeTemplate,
  readDefaultResumeTemplateId,
  readResumeTemplates,
  writeDefaultResumeTemplateId,
  writeResumeTemplates
} from './resume-template-utils';

type TemplateTab = 'flow' | 'resume';

function newFlowTemplate(): RecruitingFlowTemplate {
  return {
    id: `flow-custom-${Date.now()}`,
    name: '新招聘流程模板',
    description: 'HR 自定义岗位招聘流程',
    stages: ['HR简历筛选', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职'],
    stageConfigs: normalizeRecruitingStageConfigs(['HR简历筛选', 'HR面试', '业务部门简历筛选', '业务部门面试', 'Offer', '待入职']),
    updatedAt: new Date().toISOString()
  };
}

function roundName(n:number){ return ['一面','二面','三面','四面','五面','六面','七面','八面','九面','十面'][n-1] || `第${n}面`; }
function flowStageDisplay(stages:string[], index:number){
  let round=0;
  for(let i=0;i<=index;i+=1){ if(stages[i]==='HR面试'||stages[i]==='业务部门面试') round+=1; }
  const stage=stages[index];
  return stage==='HR面试'||stage==='业务部门面试' ? `${stage} · ${roundName(round)}` : stage;
}
function fileSizeLabel(size?:number){ if(!size)return ''; return size>1024*1024?`${(size/1024/1024).toFixed(1)} MB`:`${Math.max(1,Math.round(size/1024))} KB`; }
function sourceLabel(item:ResumeTemplate){ return item.sourceType==='uploaded'||item.sourceType==='ai-generated'?'用户上传':'系统示例'; }
function analyzeUploadedTemplate(file:File): Pick<ResumeTemplate,'sections'|'styleSummary'|'formatRequirements'|'generatedStyleName'> {
  const name=file.name.toLowerCase();
  const tech=/tech|研发|技术|开发|java|算法|工程/.test(name);
  const product=/产品|运营|product|operation/.test(name);
  const sections=tech
    ? ['基本信息','教育经历','工作经历','项目经历','技能/证书','作品集/链接']
    : product
      ? ['基本信息','求职意向','教育经历','工作经历','项目经历','作品集/链接']
      : ['基本信息','求职意向','教育经历','工作经历','项目经历','技能/证书'];
  return {
    sections,
    styleSummary: tech?'已识别为技术型单栏模板：项目经历与技术栈优先。':product?'已识别为业务型简历：成果指标与项目案例优先。':'已识别为标准商务简历：结构清晰、经历按时间倒序。',
    formatRequirements: tech?['A4单栏布局','技术栈使用标签展示','项目经历突出技术难点与结果']:product?['A4单栏布局','业务结果尽量量化','项目采用背景-动作-结果结构']:['A4单栏布局','经历按时间倒序','重点成果使用项目符号'],
    generatedStyleName:`${file.name.replace(/\.[^.]+$/,'')} · AI样式`
  };
}

export default function RecruitingFlowTemplateSettings() {
  const [tab,setTab]=useState<TemplateTab>('flow');
  const [templates, setTemplates] = useState<RecruitingFlowTemplate[]>(() => readRecruitingFlowTemplates());
  const [defaultId, setDefaultId] = useState(() => readDefaultRecruitingFlowTemplateId());
  const [selectedId, setSelectedId] = useState(() => readDefaultRecruitingFlowTemplateId());
  const [draft, setDraft] = useState<RecruitingFlowTemplate>(() => readRecruitingFlowTemplates().find(item=>item.id===readDefaultRecruitingFlowTemplateId()) || readRecruitingFlowTemplates()[0]);
  const [addStage,setAddStage]=useState('HR面试');

  const [resumeTemplates,setResumeTemplates]=useState<ResumeTemplate[]>(()=>readResumeTemplates());
  const [defaultResumeId,setDefaultResumeId]=useState(()=>readDefaultResumeTemplateId());
  const [selectedResumeId,setSelectedResumeId]=useState(()=>readDefaultResumeTemplateId());
  const [resumeDraft,setResumeDraft]=useState<ResumeTemplate>(()=>readResumeTemplates().find(item=>item.id===readDefaultResumeTemplateId())||readResumeTemplates()[0]);
  const [analyzing,setAnalyzing]=useState(false);
  const [toast, setToast] = useState('');
  const uploadRef=useRef<HTMLInputElement|null>(null);

  useEffect(() => {
    const syncFlow = () => { const next = readRecruitingFlowTemplates(); setTemplates(next); setDefaultId(readDefaultRecruitingFlowTemplateId()); };
    const syncResume = () => { const next=readResumeTemplates(); setResumeTemplates(next); setDefaultResumeId(readDefaultResumeTemplateId()); };
    window.addEventListener(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, syncFlow);
    window.addEventListener(RESUME_TEMPLATES_CHANGED_EVENT,syncResume);
    return () => { window.removeEventListener(RECRUITING_FLOW_TEMPLATES_CHANGED_EVENT, syncFlow); window.removeEventListener(RESUME_TEMPLATES_CHANGED_EVENT,syncResume); };
  }, []);

  const selected = useMemo(() => templates.find(item => item.id === selectedId), [templates, selectedId]);
  useEffect(() => { if (selected) setDraft({ ...selected, stages: selected.stages.slice(), stageConfigs: normalizeRecruitingStageConfigs(selected.stages, selected.stageConfigs) }); }, [selectedId]);
  const selectedResume=useMemo(()=>resumeTemplates.find(item=>item.id===selectedResumeId),[resumeTemplates,selectedResumeId]);
  useEffect(()=>{if(selectedResume)setResumeDraft({...selectedResume,sections:selectedResume.sections.slice(),formatRequirements:[...(selectedResume.formatRequirements||[])]});},[selectedResumeId]);

  const saveDraft = () => {
    if (!draft.name.trim() || draft.stages.length < 2) { setToast('模板名称不能为空，流程至少保留 2 个节点'); return; }
    const configs = normalizeRecruitingStageConfigs(draft.stages, draft.stageConfigs);
    const invalidOffline = configs.find(config => (config.stage === 'HR面试' || config.stage === '业务部门面试') && config.meetingMode === 'offline' && !config.offlineAddress?.trim());
    if (invalidOffline) { setToast(`${invalidOffline.stage}选择线下时必须填写面试地址`); return; }
    const next = templates.map(item => item.id === draft.id ? { ...draft, stageConfigs: configs, name: draft.name.trim(), updatedAt: new Date().toISOString() } : item);
    writeRecruitingFlowTemplates(next); setTemplates(next); setToast('招聘流程模板已保存');
  };
  const addTemplate = () => { const item = newFlowTemplate(); const next = [...templates, item]; writeRecruitingFlowTemplates(next); setTemplates(next); setSelectedId(item.id); setDraft(item); };
  const duplicate = () => { const item = { ...draft, id: `flow-copy-${Date.now()}`, name: `${draft.name} - 副本`, builtin: false, updatedAt: new Date().toISOString(), stages: draft.stages.slice(), stageConfigs: normalizeRecruitingStageConfigs(draft.stages, draft.stageConfigs).map(config=>({...config})) }; const next=[...templates,item]; writeRecruitingFlowTemplates(next); setTemplates(next); setSelectedId(item.id); setDraft(item); setToast('已复制为新的流程模板'); };
  const remove = () => { if (draft.builtin) { setToast('系统内置模板不可删除，可以复制后修改'); return; } if (!window.confirm(`确定删除流程模板“${draft.name}”吗？`)) return; const next=templates.filter(item=>item.id!==draft.id); writeRecruitingFlowTemplates(next); setTemplates(next); const fallback=next[0]; if(defaultId===draft.id&&fallback){writeDefaultRecruitingFlowTemplateId(fallback.id);setDefaultId(fallback.id);} if(fallback){setSelectedId(fallback.id);setDraft({...fallback,stages:fallback.stages.slice(),stageConfigs:normalizeRecruitingStageConfigs(fallback.stages,fallback.stageConfigs)});} };
  const setDefault = () => { writeDefaultRecruitingFlowTemplateId(draft.id); setDefaultId(draft.id); setToast(`“${draft.name}”已设为新建岗位默认招聘流程`); };
  const updateStage = (index:number,value:string) => setDraft(prev=>{ const stages=prev.stages.map((item,i)=>i===index?value:item); const configs=normalizeRecruitingStageConfigs(prev.stages,prev.stageConfigs); configs[index]=defaultRecruitingStageConfig(value); return {...prev,stages,stageConfigs:normalizeRecruitingStageConfigs(stages,configs)}; });
  const updateStageConfig=(index:number, patch:Record<string,unknown>)=>setDraft(prev=>{const configs=normalizeRecruitingStageConfigs(prev.stages,prev.stageConfigs);configs[index]={...configs[index],...patch,stage:prev.stages[index]};return {...prev,stageConfigs:configs};});
  const move = (index:number,delta:number) => setDraft(prev=>{ const stages=prev.stages.slice(); const configs=normalizeRecruitingStageConfigs(prev.stages,prev.stageConfigs).map(item=>({...item})); const target=index+delta; if(target<0||target>=stages.length)return prev; [stages[index],stages[target]]=[stages[target],stages[index]]; [configs[index],configs[target]]=[configs[target],configs[index]]; return {...prev,stages,stageConfigs:configs.map((config,i)=>({...config,stage:stages[i]}))}; });

  const saveResume=()=>{
    if(!resumeDraft.name.trim()||resumeDraft.sections.length<2){setToast('简历模板名称不能为空，至少保留 2 个内容模块');return;}
    const next=resumeTemplates.map(item=>item.id===resumeDraft.id?{...resumeDraft,name:resumeDraft.name.trim(),updatedAt:new Date().toISOString()}:item);
    writeResumeTemplates(next);setResumeTemplates(next);setToast('简历模板已保存');
  };
  const duplicateResume=()=>{const item={...resumeDraft,id:`resume-copy-${Date.now()}`,name:`${resumeDraft.name} - 副本`,builtin:false,sourceType:'ai-generated' as const,updatedAt:new Date().toISOString(),sections:resumeDraft.sections.slice(),formatRequirements:[...(resumeDraft.formatRequirements||[])]};const next=[...resumeTemplates,item];writeResumeTemplates(next);setResumeTemplates(next);setSelectedResumeId(item.id);setResumeDraft(item);setToast('已复制为新的简历模板');};
  const removeResume=()=>{if(resumeDraft.builtin){setToast('系统示例不可删除，可以上传自己的模板或复制后修改');return;}if(!window.confirm(`确定删除简历模板“${resumeDraft.name}”吗？`))return;const next=resumeTemplates.filter(item=>item.id!==resumeDraft.id);writeResumeTemplates(next);setResumeTemplates(next);const fallback=next[0];if(defaultResumeId===resumeDraft.id&&fallback){writeDefaultResumeTemplateId(fallback.id);setDefaultResumeId(fallback.id);}if(fallback){setSelectedResumeId(fallback.id);setResumeDraft({...fallback,sections:fallback.sections.slice(),formatRequirements:[...(fallback.formatRequirements||[])]});}};
  const uploadResume=(file?:File)=>{
    if(!file)return;
    const ext=(file.name.split('.').pop()||'').toLowerCase();
    if(!['pdf','doc','docx'].includes(ext)){setToast('请上传 PDF、DOC 或 DOCX 简历模板');return;}
    setAnalyzing(true);
    const analysis=analyzeUploadedTemplate(file);
    const item:ResumeTemplate={
      id:`resume-upload-${Date.now()}`,
      name:file.name.replace(/\.[^.]+$/,''),
      description:'由 HR 上传原始模板，AI 已提取内容结构与版式要求，可继续调整后用于岗位。',
      sections:analysis.sections,
      sourceType:'uploaded',
      sourceFileName:file.name,
      sourceFileSize:file.size,
      sourceFileType:file.type||ext,
      styleSummary:analysis.styleSummary,
      formatRequirements:analysis.formatRequirements,
      generatedStyleName:analysis.generatedStyleName,
      analyzedAt:new Date().toISOString(),
      updatedAt:new Date().toISOString()
    };
    window.setTimeout(()=>{
      const next=[...resumeTemplates,item];
      writeResumeTemplates(next);setResumeTemplates(next);setSelectedResumeId(item.id);setResumeDraft(item);setAnalyzing(false);setToast('模板上传完成，AI 已生成结构与样式建议');
    },450);
  };
  const regenerateStyle=()=>{
    const base=resumeDraft.sourceFileName||resumeDraft.name;
    setResumeDraft(prev=>({...prev,sourceType:prev.builtin?'system':'ai-generated',styleSummary:`AI 已根据“${base}”重新整理版式：保留原模板视觉层级，统一标题、间距和项目符号，并按所选模块生成标准简历。`,generatedStyleName:`${prev.name} · AI生成样式`,analyzedAt:new Date().toISOString()}));
    setToast('已重新生成简历样式建议，保存后即可复用');
  };

  return <div className="space-y-6 text-sm text-slate-700">
    <div className="flex flex-col gap-4 border-b border-slate-100 pb-5 xl:flex-row xl:items-end xl:justify-between">
      <div>
        <div className="flex items-center gap-2"><GitBranch className="h-5 w-5 text-blue-600"/><h3 className="text-xl font-black text-slate-950">岗位流程与模板</h3></div>
        <p className="mt-2 max-w-4xl leading-6 text-slate-500">模板统一归入岗位管理。创建或编辑岗位时可直接选择招聘流程和简历模板，并保存岗位匹配关系。</p>
      </div>
      <div className="inline-flex w-fit rounded-xl bg-slate-100 p-1">
        <button onClick={()=>setTab('flow')} className={`rounded-lg px-4 py-2 font-bold ${tab==='flow'?'bg-white text-blue-700 shadow-sm':'text-slate-500'}`}><span className="inline-flex items-center gap-2"><GitBranch className="h-4 w-4"/>招聘流程</span></button>
        <button onClick={()=>setTab('resume')} className={`rounded-lg px-4 py-2 font-bold ${tab==='resume'?'bg-white text-blue-700 shadow-sm':'text-slate-500'}`}><span className="inline-flex items-center gap-2"><FileText className="h-4 w-4"/>简历模板</span></button>
      </div>
    </div>

    {tab==='flow' ? <>
      <section className="rounded-2xl bg-blue-50/70 p-5 ring-1 ring-blue-100">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between"><div><p className="text-xs font-black text-blue-700">默认岗位招聘流程</p><p className="mt-1 text-lg font-black text-slate-950">{templates.find(item=>item.id===defaultId)?.name || '标准岗位招聘流程'}</p><p className="mt-1 text-sm text-slate-500">新建岗位默认带入，创建岗位时仍可改选。</p></div><select value={defaultId} onChange={e=>{writeDefaultRecruitingFlowTemplateId(e.target.value);setDefaultId(e.target.value);setSelectedId(e.target.value);setToast('默认岗位流程已更新');}} className="h-11 min-w-[280px] rounded-xl border border-blue-200 bg-white px-3 text-sm font-bold text-slate-700">{templates.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select></div>
      </section>
      <div className="grid gap-5 xl:grid-cols-[320px_1fr]">
        <aside className="space-y-2 rounded-2xl bg-slate-50 p-3 ring-1 ring-slate-200/70"><div className="flex items-center justify-between px-2 py-1"><p className="text-xs font-black text-slate-500">已保存流程</p><button onClick={addTemplate} className="inline-flex items-center gap-1 rounded-lg bg-slate-950 px-2.5 py-1.5 text-xs font-bold text-white"><Plus className="h-3.5 w-3.5"/>新增</button></div>{templates.map(item=><button key={item.id} onClick={()=>setSelectedId(item.id)} className={`w-full rounded-xl p-3 text-left transition ${selectedId===item.id?'bg-white shadow-sm ring-1 ring-blue-200':'bg-white/60 hover:bg-white'}`}><div className="flex items-center justify-between gap-2"><p className="font-black text-slate-900">{item.name}</p>{defaultId===item.id&&<span className="inline-flex items-center gap-1 rounded-full bg-amber-50 px-2 py-1 text-xs font-bold text-amber-700"><Star className="h-3 w-3"/>默认</span>}</div><p className="mt-1 text-xs leading-5 text-slate-500">{item.description}</p><p className="mt-2 text-xs font-bold text-slate-400">{item.stages.length} 个节点 · {item.builtin?'系统模板':'自定义模板'}</p></button>)}</aside>
        <section className="rounded-2xl bg-white p-5 ring-1 ring-slate-200/80">
          <div className="flex flex-col gap-4 border-b border-slate-100 pb-5 lg:flex-row lg:items-start lg:justify-between"><div className="flex-1"><label className="text-xs font-black text-slate-500">模板名称</label><input value={draft.name} onChange={e=>setDraft(prev=>({...prev,name:e.target.value}))} className="mt-1 h-11 w-full max-w-xl rounded-xl border border-slate-200 px-3 text-base font-black text-slate-900"/><textarea value={draft.description} onChange={e=>setDraft(prev=>({...prev,description:e.target.value}))} rows={2} className="mt-2 w-full max-w-2xl resize-none rounded-xl border border-slate-200 p-3 text-sm text-slate-600"/></div><div className="flex flex-wrap gap-2"><button onClick={setDefault} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-amber-200 bg-amber-50 px-3 text-xs font-bold text-amber-700"><Star className="h-3.5 w-3.5"/>设为默认</button><button onClick={duplicate} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-slate-200 px-3 text-xs font-bold"><Copy className="h-3.5 w-3.5"/>复制</button><button onClick={remove} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-rose-200 bg-rose-50 px-3 text-xs font-bold text-rose-700"><Trash2 className="h-3.5 w-3.5"/>删除</button></div></div>
          <div className="mt-3 space-y-3">{draft.stages.map((stage,index)=>{const config=normalizeRecruitingStageConfigs(draft.stages,draft.stageConfigs)[index];const human=stage==='HR面试'||stage==='业务部门面试';const interview=human||stage==='AI面试';return <div key={`${draft.id}-${index}`} className="rounded-2xl bg-slate-50 p-3 ring-1 ring-slate-200"><div className="flex items-start gap-2"><span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-white text-xs font-black text-slate-500 ring-1 ring-slate-200">{index+1}</span><div className="min-w-[150px] flex-1"><select value={stage} onChange={e=>updateStage(index,e.target.value)} className="h-10 w-full rounded-lg border border-slate-200 bg-white px-3 text-sm font-bold text-slate-800">{FIXED_RECRUITING_STAGE_OPTIONS.map(item=><option key={item.id} value={item.label}>{item.label}</option>)}</select></div><button onClick={()=>move(index,-1)} disabled={index===0} className="rounded-lg border border-slate-200 bg-white p-2.5 disabled:opacity-30"><ArrowUp className="h-4 w-4"/></button><button onClick={()=>move(index,1)} disabled={index===draft.stages.length-1} className="rounded-lg border border-slate-200 bg-white p-2.5 disabled:opacity-30"><ArrowDown className="h-4 w-4"/></button><button onClick={()=>setDraft(prev=>{const stages=prev.stages.filter((_,i)=>i!==index);const configs=normalizeRecruitingStageConfigs(prev.stages,prev.stageConfigs).filter((_,i)=>i!==index);return {...prev,stages,stageConfigs:normalizeRecruitingStageConfigs(stages,configs)};})} disabled={draft.stages.length<=2} className="rounded-lg border border-rose-100 bg-white p-2.5 text-rose-500 disabled:opacity-30"><X className="h-4 w-4"/></button></div>{interview&&<div className="ml-12 mt-3 rounded-xl border border-blue-100 bg-white p-3">{stage==='AI面试'?<div className="flex flex-wrap items-center gap-2 text-xs"><span className="rounded-full bg-violet-50 px-2.5 py-1 font-bold text-violet-700">在线视频</span><span className="text-slate-500">AI面试固定使用系统在线面试间，不占用人工面试官日历。</span></div>:<><div className="grid gap-3 lg:grid-cols-3"><label className="text-xs font-bold text-slate-600">面试方式<select value={config.meetingMode||'online'} onChange={e=>updateStageConfig(index,{meetingMode:e.target.value,offlineAddress:e.target.value==='online'?'':config.offlineAddress||''})} className="mt-1 h-9 w-full rounded-lg border border-slate-200 bg-white px-2 font-bold"><option value="online">在线视频</option><option value="offline">线下面试</option></select></label><label className="text-xs font-bold text-slate-600">预约时间<select value={config.bookingMode||'candidate-select'} onChange={e=>updateStageConfig(index,{bookingMode:e.target.value})} className="mt-1 h-9 w-full rounded-lg border border-slate-200 bg-white px-2 font-bold"><option value="candidate-select">候选人自主选时</option><option value="hr-schedule">HR/业务直接排期</option></select></label><label className="text-xs font-bold text-slate-600">面试官分配<select value={config.interviewerAssignment||'auto-pool'} onChange={e=>updateStageConfig(index,{interviewerAssignment:e.target.value})} className="mt-1 h-9 w-full rounded-lg border border-slate-200 bg-white px-2 font-bold"><option value="auto-pool">按空闲面试官自动分配</option><option value="manual">HR指定面试官</option></select></label></div>{config.meetingMode==='offline'&&<label className="mt-3 block text-xs font-bold text-slate-600">线下面试地址<input value={config.offlineAddress||''} onChange={e=>updateStageConfig(index,{offlineAddress:e.target.value})} placeholder="例如：虚构园区会议室A" className="mt-1 h-10 w-full rounded-lg border border-amber-200 bg-amber-50/40 px-3 text-sm outline-none focus:border-amber-400"/></label>}<div className="mt-3 grid gap-3 rounded-xl bg-slate-50 p-3 md:grid-cols-2"><div><p className="text-xs font-bold text-slate-600">通知候选人</p><div className="mt-2 flex flex-wrap gap-2">{[['sms','短信'],['email','邮件'],['system','系统通知']].map(([value,label])=>{const active=(config.candidateNoticeChannels||['sms','email','system']).includes(value as any);return <button key={value} type="button" onClick={()=>{const current=config.candidateNoticeChannels||['sms','email','system'];updateStageConfig(index,{candidateNoticeChannels:active?current.filter(item=>item!==value):[...current,value]});}} className={`rounded-lg border px-2.5 py-1.5 text-xs font-bold ${active?'border-blue-200 bg-blue-50 text-blue-700':'border-slate-200 bg-white text-slate-400'}`}>{label}</button>;})}</div></div><div><p className="text-xs font-bold text-slate-600">通知面试官</p><div className="mt-2 flex flex-wrap gap-2">{[['sms','短信'],['email','邮件'],['system','系统通知']].map(([value,label])=>{const active=(config.interviewerNoticeChannels||['email','system']).includes(value as any);return <button key={value} type="button" onClick={()=>{const current=config.interviewerNoticeChannels||['email','system'];updateStageConfig(index,{interviewerNoticeChannels:active?current.filter(item=>item!==value):[...current,value]});}} className={`rounded-lg border px-2.5 py-1.5 text-xs font-bold ${active?'border-amber-200 bg-amber-50 text-amber-700':'border-slate-200 bg-white text-slate-400'}`}>{label}</button>;})}</div></div></div><div className="mt-3 flex flex-wrap gap-2 text-xs font-bold text-slate-600"><span className="rounded-md bg-slate-100 px-2 py-1">{config.bookingMode==='hr-schedule'?'人工排期':'候选人选时'}</span><span className="rounded-md bg-slate-100 px-2 py-1">{config.interviewerAssignment==='manual'?'指定面试官':'自动分配面试官'}</span><span className="rounded-md bg-slate-100 px-2 py-1">{config.meetingMode==='offline'?'线下面试':'在线视频'}</span></div></>}</div>}</div>;})}</div>
          <div className="mt-5 flex justify-end"><button onClick={saveDraft} className="inline-flex h-11 items-center gap-2 rounded-xl bg-blue-600 px-5 text-sm font-bold text-white"><Save className="h-4 w-4"/>保存流程模板</button></div>
        </section>
      </div>
    </> : <>
      <section className="rounded-2xl border border-indigo-100 bg-gradient-to-r from-indigo-50 to-violet-50 p-5">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div><div className="flex items-center gap-2"><WandSparkles className="h-5 w-5 text-violet-600"/><p className="font-black text-slate-950">上传公司简历模板，AI生成可复用简历样式</p></div></div>
          <div><input ref={uploadRef} type="file" accept=".pdf,.doc,.docx,application/pdf,application/msword,application/vnd.openxmlformats-officedocument.wordprocessingml.document" onChange={e=>{uploadResume(e.target.files?.[0]);e.currentTarget.value='';}} className="hidden"/><button disabled={analyzing} onClick={()=>uploadRef.current?.click()} className="inline-flex h-11 items-center gap-2 rounded-xl bg-violet-600 px-5 text-sm font-black text-white shadow-sm disabled:opacity-60"><UploadCloud className="h-4 w-4"/>{analyzing?'AI解析中…':'上传简历模板'}</button></div>
        </div>
      </section>
      <section className="rounded-2xl bg-indigo-50/50 p-4 ring-1 ring-indigo-100"><div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between"><div><p className="text-xs font-black text-indigo-700">新建岗位默认简历模板</p><p className="mt-1 text-base font-black text-slate-950">{resumeTemplates.find(item=>item.id===defaultResumeId)?.name || '通用标准简历样式'}</p></div><select value={defaultResumeId} onChange={e=>{writeDefaultResumeTemplateId(e.target.value);setDefaultResumeId(e.target.value);setSelectedResumeId(e.target.value);setToast('默认简历模板已更新');}} className="h-11 min-w-[280px] rounded-xl border border-indigo-200 bg-white px-3 text-sm font-bold text-slate-700">{resumeTemplates.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select></div></section>
      <div className="grid gap-5 xl:grid-cols-[320px_1fr]">
        <aside className="space-y-2 rounded-2xl bg-slate-50 p-3 ring-1 ring-slate-200/70"><p className="px-2 py-1 text-xs font-black text-slate-500">简历模板库</p>{resumeTemplates.map(item=><button key={item.id} onClick={()=>setSelectedResumeId(item.id)} className={`w-full rounded-xl p-3 text-left transition ${selectedResumeId===item.id?'bg-white shadow-sm ring-1 ring-indigo-200':'bg-white/60 hover:bg-white'}`}><div className="flex items-center justify-between gap-2"><p className="truncate font-black text-slate-900">{item.name}</p>{defaultResumeId===item.id&&<span className="shrink-0 rounded-full bg-amber-50 px-2 py-1 text-xs font-bold text-amber-700">默认</span>}</div><p className="mt-1 line-clamp-2 text-xs leading-5 text-slate-500">{item.description}</p><div className="mt-2 flex items-center gap-2 text-xs font-bold text-slate-400"><span>{sourceLabel(item)}</span>{item.sourceFileName&&<span className="truncate">· {item.sourceFileName}</span>}</div></button>)}</aside>
        <section className="rounded-2xl bg-white p-5 ring-1 ring-slate-200/80">
          <div className="flex flex-col gap-4 border-b border-slate-100 pb-5 lg:flex-row lg:items-start lg:justify-between"><div className="min-w-0 flex-1"><div className="flex items-center gap-2"><span className={`rounded-full px-2.5 py-1 text-xs font-bold ${resumeDraft.sourceType==='system'?'bg-slate-100 text-slate-600':'bg-violet-50 text-violet-700'}`}>{sourceLabel(resumeDraft)}</span>{resumeDraft.sourceFileName&&<span className="truncate text-xs text-slate-400">{resumeDraft.sourceFileName} {fileSizeLabel(resumeDraft.sourceFileSize)}</span>}</div><input value={resumeDraft.name} onChange={e=>setResumeDraft(prev=>({...prev,name:e.target.value}))} className="mt-3 h-11 w-full max-w-xl rounded-xl border border-slate-200 px-3 text-base font-black text-slate-900"/><textarea value={resumeDraft.description} onChange={e=>setResumeDraft(prev=>({...prev,description:e.target.value}))} rows={2} className="mt-2 w-full max-w-2xl resize-none rounded-xl border border-slate-200 p-3 text-sm text-slate-600"/></div><div className="flex flex-wrap gap-2"><button onClick={()=>{writeDefaultResumeTemplateId(resumeDraft.id);setDefaultResumeId(resumeDraft.id);setToast(`“${resumeDraft.name}”已设为默认简历模板`);}} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-amber-200 bg-amber-50 px-3 text-xs font-bold text-amber-700"><Star className="h-3.5 w-3.5"/>设为默认</button><button onClick={duplicateResume} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-slate-200 px-3 text-xs font-bold"><Copy className="h-3.5 w-3.5"/>复制</button><button onClick={removeResume} className="inline-flex h-10 items-center gap-1.5 rounded-xl border border-rose-200 bg-rose-50 px-3 text-xs font-bold text-rose-700"><Trash2 className="h-3.5 w-3.5"/>删除</button></div></div>

          <div className="mt-5 grid gap-4 lg:grid-cols-2">
            <div className="rounded-2xl border border-violet-100 bg-violet-50/40 p-4"><div className="flex items-center justify-between gap-3"><div className="flex items-center gap-2"><Sparkles className="h-4 w-4 text-violet-600"/><p className="font-black text-violet-950">AI解析与生成样式</p></div><button onClick={regenerateStyle} className="inline-flex items-center gap-1.5 rounded-lg bg-violet-600 px-3 py-2 text-xs font-bold text-white"><WandSparkles className="h-3.5 w-3.5"/>重新生成</button></div><p className="mt-3 text-sm leading-6 text-violet-900/80">{resumeDraft.styleSummary||'上传模板后，AI会在这里展示识别出的版式、层级和重点结构。'}</p>{resumeDraft.generatedStyleName&&<div className="mt-3 rounded-xl bg-white px-3 py-2 text-xs font-bold text-violet-700">生成样式：{resumeDraft.generatedStyleName}</div>}</div>
            <div className="rounded-2xl border border-slate-200 p-4"><p className="font-black text-slate-950">格式要求</p><textarea rows={5} value={(resumeDraft.formatRequirements||[]).join('\n')} onChange={e=>setResumeDraft(prev=>({...prev,formatRequirements:e.target.value.split('\n').map(item=>item.trim()).filter(Boolean)}))} placeholder="例如：A4单栏布局
经历按时间倒序
重点成果使用项目符号" className="mt-3 w-full resize-none rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs leading-6 text-slate-700 outline-none focus:border-indigo-300 focus:bg-white"/></div>
          </div>

          <div className="mt-5 rounded-2xl border border-slate-200 bg-slate-50/70 p-4"><div className="flex items-center gap-2"><FileText className="h-4 w-4 text-indigo-600"/><p className="font-black text-slate-950">AI样式预览</p></div><div className="mt-3 mx-auto max-w-2xl rounded-xl border border-slate-200 bg-white p-5 shadow-sm"><div className="border-b border-slate-900 pb-3"><div className="h-3 w-28 rounded bg-slate-900"/><div className="mt-2 h-2 w-44 rounded bg-slate-200"/></div><div className="mt-4 grid gap-3 sm:grid-cols-2">{resumeDraft.sections.slice(0,6).map((section,index)=><div key={section} className={index<2?'sm:col-span-2':''}><p className="text-xs font-black text-indigo-700">{section}</p><div className="mt-1.5 space-y-1.5"><div className="h-2 w-full rounded bg-slate-100"/><div className="h-2 w-4/5 rounded bg-slate-100"/></div></div>)}</div></div></div>

          <div className="mt-5"><p className="font-black text-slate-950">生成简历时使用的内容模块</p><div className="mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-4">{RESUME_SECTION_OPTIONS.map(section=>{const checked=resumeDraft.sections.includes(section);return <button key={section} onClick={()=>setResumeDraft(prev=>({...prev,sections:checked?prev.sections.filter(item=>item!==section):[...prev.sections,section]}))} className={`rounded-xl p-4 text-left ring-1 transition ${checked?'bg-indigo-50 text-indigo-800 ring-indigo-200':'bg-slate-50 text-slate-500 ring-slate-200 hover:bg-white'}`}><p className="font-black">{section}</p><p className="mt-1 text-xs">{checked?'生成时保留':'点击加入'}</p></button>;})}</div></div>
          <div className="mt-5 flex justify-end"><button onClick={saveResume} className="inline-flex h-11 items-center gap-2 rounded-xl bg-indigo-600 px-5 text-sm font-bold text-white"><Save className="h-4 w-4"/>保存并用于岗位</button></div>
        </section>
      </div>
    </>}
    {toast&&<button onClick={()=>setToast('')} className="fixed bottom-6 right-6 z-[300] rounded-2xl bg-slate-950 px-4 py-3 text-sm font-bold text-white shadow-2xl">{toast}</button>}
  </div>;
}
