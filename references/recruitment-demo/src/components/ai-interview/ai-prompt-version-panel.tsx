import React, { useMemo, useState } from 'react';
import { CheckCircle2, Eye, History, Save, ShieldCheck, Sparkles } from 'lucide-react';
import { JobPosition } from '../../types';

export const AI_PROMPT_VERSIONS_STORAGE_KEY = 's_ai_prompt_versions_v2';

interface PromptVersion {
  id: string;
  positionId: string;
  positionTitle: string;
  version: string;
  goal: string;
  prompt: string;
  followupRule: string;
  forbiddenTopics: string;
  rubric: string;
  status: 'draft' | 'published';
  createdAt: string;
}

interface Props { positions: JobPosition[]; }

function readVersions(): PromptVersion[] {
  try { return JSON.parse(localStorage.getItem(AI_PROMPT_VERSIONS_STORAGE_KEY) || '[]') as PromptVersion[]; }
  catch { return []; }
}

function nextVersion(items: PromptVersion[], positionId: string) {
  const count = items.filter(item => item.positionId === positionId && item.status === 'published').length + 1;
  const date = new Date().toISOString().slice(0, 10).replaceAll('-', '');
  return `P-${date}-${String(count).padStart(2, '0')}`;
}

export default function AiPromptVersionPanel({ positions }: Props) {
  const enabledPositions = positions.filter(position => position.status !== '已结束');
  const [positionId, setPositionId] = useState(enabledPositions[0]?.id || positions[0]?.id || '');
  const position = positions.find(item => item.id === positionId);
  const [versions, setVersions] = useState<PromptVersion[]>(readVersions);
  const [goal, setGoal] = useState('验证候选人的核心项目经验、岗位能力与真实贡献。');
  const [prompt, setPrompt] = useState(position?.aiInterviewPrompt || '你是专业面试官。请结合岗位要求和候选人简历提问，每次只提一个问题。');
  const [followupRule, setFollowupRule] = useState('回答含糊时追问背景、个人行动、量化结果与复盘；单题最多追问 2 次。');
  const [forbiddenTopics, setForbiddenTopics] = useState('婚育、家庭计划、疾病史、宗教信仰、政治立场等与岗位无关的敏感信息。');
  const [rubric, setRubric] = useState('岗位能力 40%，项目复杂度 25%，结果贡献 20%，表达与逻辑 15%。');
  const [preview, setPreview] = useState<string[]>([]);
  const [message, setMessage] = useState('');
  const positionVersions = useMemo(() => versions.filter(item => item.positionId === positionId), [versions, positionId]);

  const generatePreview = () => {
    setPreview([
      `请用 2 分钟介绍一个最能体现你与「${position?.title || '当前岗位'}」匹配度的项目。`,
      '这个项目最关键的目标和约束是什么？',
      '你个人具体负责哪些决策和交付？',
      '最终结果如何量化，哪个数据最能证明贡献？',
      '如果重新做一次，你会改变哪个决策？'
    ]);
    setMessage('已根据当前提示词生成预览；未影响已发布版本和进行中会话。');
  };

  const publish = () => {
    if (!position || !goal.trim() || !prompt.trim() || !rubric.trim()) {
      setMessage('请先选择岗位并完成面试目标、提示词和评分标准。');
      return;
    }
    const item: PromptVersion = {
      id: `prompt-${Date.now()}`,
      positionId,
      positionTitle: position.title,
      version: nextVersion(versions, positionId),
      goal: goal.trim(), prompt: prompt.trim(), followupRule: followupRule.trim(),
      forbiddenTopics: forbiddenTopics.trim(), rubric: rubric.trim(),
      status: 'published', createdAt: new Date().toISOString()
    };
    const next = [item, ...versions];
    setVersions(next);
    localStorage.setItem(AI_PROMPT_VERSIONS_STORAGE_KEY, JSON.stringify(next));
    window.dispatchEvent(new CustomEvent('s-ai-interview:prompt-version-published', { detail: item }));
    setMessage(`已发布 ${item.version}；之后创建的 AI 面试会话将快照该版本。`);
  };

  return <div className="space-y-5">
    <div className="flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 pb-4">
      <div><h3 className="text-base font-black text-gray-950">AI 面试题目与提示词</h3><p className="mt-1 text-xs text-gray-500">按岗位维护题目生成规则；仅当岗位招聘流程包含 AI 面试节点时生效。</p></div>
      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-3 py-1.5 text-xs font-black text-emerald-700"><ShieldCheck className="h-3.5 w-3.5"/>版本化生效</span>
    </div>
    <div className="rounded-2xl border border-blue-100 bg-blue-50/60 p-4 text-xs leading-5 text-blue-800"><b>生效规则：</b>发布新版本后，仅影响新创建的 AI 面试会话；进行中会话继续使用入场时的 promptVersion 快照，HR 不能在观察页临时改题。</div>
    <div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_360px]">
      <section className="space-y-4 rounded-2xl border border-gray-200 p-4">
        <label className="block text-xs font-black text-gray-700">选择岗位<select value={positionId} onChange={event => { const id=event.target.value; setPositionId(id); const selected=positions.find(item=>item.id===id); if(selected?.aiInterviewPrompt)setPrompt(selected.aiInterviewPrompt); }} className="mt-1.5 h-10 w-full rounded-xl border border-gray-200 bg-white px-3 text-sm outline-none">{enabledPositions.map(item=><option key={item.id} value={item.id}>{item.title} · {item.department}</option>)}</select></label>
        <label className="block text-xs font-black text-gray-700">面试目标<textarea value={goal} onChange={event=>setGoal(event.target.value)} rows={2} className="mt-1.5 w-full rounded-xl border border-gray-200 p-3 text-sm leading-5 outline-none"/></label>
        <label className="block text-xs font-black text-gray-700">核心提示词<textarea value={prompt} onChange={event=>setPrompt(event.target.value)} rows={5} className="mt-1.5 w-full rounded-xl border border-gray-200 p-3 text-sm leading-5 outline-none"/></label>
        <div className="grid gap-3 lg:grid-cols-2"><label className="block text-xs font-black text-gray-700">追问规则<textarea value={followupRule} onChange={event=>setFollowupRule(event.target.value)} rows={3} className="mt-1.5 w-full rounded-xl border border-gray-200 p-3 text-sm leading-5 outline-none"/></label><label className="block text-xs font-black text-gray-700">禁止话题<textarea value={forbiddenTopics} onChange={event=>setForbiddenTopics(event.target.value)} rows={3} className="mt-1.5 w-full rounded-xl border border-gray-200 p-3 text-sm leading-5 outline-none"/></label></div>
        <label className="block text-xs font-black text-gray-700">评分标准<textarea value={rubric} onChange={event=>setRubric(event.target.value)} rows={2} className="mt-1.5 w-full rounded-xl border border-gray-200 p-3 text-sm leading-5 outline-none"/></label>
        <div className="flex flex-wrap justify-end gap-2"><button onClick={generatePreview} className="inline-flex h-10 items-center gap-2 rounded-xl border border-blue-200 px-4 text-sm font-black text-blue-700"><Eye className="h-4 w-4"/>预览本版本面试问题</button><button onClick={publish} className="inline-flex h-10 items-center gap-2 rounded-xl bg-blue-600 px-5 text-sm font-black text-white"><Save className="h-4 w-4"/>发布并应用于新会话</button></div>
        {message&&<div className="flex items-start gap-2 rounded-xl bg-slate-950 px-3 py-2.5 text-xs font-bold text-white"><CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400"/>{message}</div>}
      </section>
      <aside className="space-y-4">
        <div className="rounded-2xl border border-violet-100 bg-violet-50/40 p-4"><div className="flex items-center gap-2"><Sparkles className="h-4 w-4 text-violet-600"/><b className="text-sm text-violet-900">题目预览</b></div>{preview.length?<ol className="mt-3 space-y-2">{preview.map((item,index)=><li key={item} className="rounded-xl bg-white p-3 text-xs leading-5 text-slate-700"><b className="mr-1 text-violet-600">{index+1}.</b>{item}</li>)}</ol>:<p className="mt-3 text-xs leading-5 text-violet-700">点击“预览本版本面试问题”后展示模拟题目，不直接发布。</p>}</div>
        <div className="rounded-2xl border border-gray-200 p-4"><div className="flex items-center gap-2"><History className="h-4 w-4 text-gray-500"/><b className="text-sm text-gray-900">已发布版本</b></div><div className="mt-3 space-y-2">{positionVersions.length?positionVersions.map(item=><div key={item.id} className="rounded-xl bg-gray-50 p-3"><div className="flex items-center justify-between gap-2"><b className="text-xs text-gray-900">{item.version}</b><span className="rounded-full bg-emerald-100 px-2 py-0.5 text-xs font-black text-emerald-700">已发布</span></div><p className="mt-1 text-xs text-gray-500">{new Date(item.createdAt).toLocaleString()}</p></div>):<p className="rounded-xl bg-gray-50 p-3 text-xs text-gray-400">当前岗位尚无发布版本。</p>}</div></div>
      </aside>
    </div>
  </div>;
}
