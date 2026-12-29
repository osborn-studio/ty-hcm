import React, { useState } from 'react';
import { Download, Expand, FileText, X, Sparkles, Paperclip } from 'lucide-react';
import { Candidate } from '../../types';

interface Props { candidate: Candidate; compact?: boolean; templateName?: string; }

// 打印页保留模板结构，表单内容只显示为文本。
function escapePrint(value: unknown) {
  const node = document.createElement('span');
  node.textContent = String(value ?? '');
  return node.innerHTML;
}

function printResume(candidate: Candidate){
  const win=window.open('','_blank','width=900,height=900'); if(!win)return;
  const work=(candidate.workHistory||[]).map(item=>`<h3>${escapePrint(item.company)} · ${escapePrint(item.position)}</h3><p>${escapePrint(item.period)}</p><p>${escapePrint(item.desc||'')}</p>`).join('');
  const projects=(candidate.projectHistory||[]).map(item=>`<h3>${escapePrint(item.name)} · ${escapePrint(item.role)}</h3><p>${escapePrint(item.period)}</p><p>${escapePrint(item.desc||'')}</p>`).join('');
  win.document.write(`<html><head><title>${escapePrint(candidate.name)}-标准简历</title><style>body{font-family:Arial,"Microsoft YaHei",sans-serif;padding:40px;color:#111827;line-height:1.65}h1{font-size:26px}h2{margin-top:24px;border-bottom:1px solid #e5e7eb;padding-bottom:8px}h3{margin-bottom:4px}p{margin:4px 0}.meta{color:#64748b}</style></head><body><h1>${escapePrint(candidate.name)}</h1><p class="meta">${escapePrint(candidate.position)} · ${escapePrint(candidate.phone)} · ${escapePrint(candidate.email)}</p><h2>个人概览</h2><p>${escapePrint(candidate.aiSummary||candidate.experience||'暂无概览')}</p><h2>工作经历</h2>${work||'<p>暂无</p>'}<h2>项目经历</h2>${projects||'<p>暂无</p>'}<h2>教育经历</h2><p>${escapePrint(candidate.education||'暂无')}</p><h2>技能</h2><p>${escapePrint((candidate.skills||[]).join('、'))}</p></body></html>`);win.document.close();win.focus();setTimeout(()=>win.print(),200);
}

function ResumeBody({candidate,compact=false}:{candidate:Candidate;compact?:boolean}){
  return <div className={compact?'space-y-4':'space-y-5'}>
    <div className="grid gap-3 md:grid-cols-4">
      {[
        ['当前岗位',candidate.position],['联系方式',candidate.phone||candidate.email],['学历',candidate.education||candidate.degree||'—'],['工作年限',candidate.workYears!=null?`${candidate.workYears} 年`:'—']
      ].map(([label,value])=><div key={label} className="rounded-xl bg-slate-50 p-3"><p className="text-xs font-medium text-slate-400">{label}</p><p className="mt-1 text-sm font-bold text-slate-800">{value}</p></div>)}
    </div>
    <section><h4 className="text-sm font-black text-slate-900">个人概览</h4><p className="mt-2 text-sm leading-7 text-slate-600">{candidate.aiSummary||candidate.experience||'暂无概览信息'}</p></section>
    <section><h4 className="text-sm font-black text-slate-900">工作经历</h4><div className="mt-2 space-y-3">{(candidate.workHistory||[]).map((item,index)=><div key={index} className="rounded-xl border border-slate-200 p-3"><div className="flex justify-between gap-3"><p className="text-sm font-bold text-slate-900">{item.company} · {item.position}</p><span className="text-xs text-slate-400">{item.period}</span></div><p className="mt-2 text-sm leading-6 text-slate-600">{item.desc}</p>{item.achievements&&<p className="mt-1 text-xs text-blue-600">成果：{item.achievements}</p>}</div>)}{!(candidate.workHistory||[]).length&&<p className="text-sm text-slate-400">暂无结构化工作经历</p>}</div></section>
    <section><h4 className="text-sm font-black text-slate-900">项目经历</h4><div className="mt-2 space-y-3">{(candidate.projectHistory||[]).map((item,index)=><div key={index} className="rounded-xl border border-slate-200 p-3"><div className="flex justify-between gap-3"><p className="text-sm font-bold text-slate-900">{item.name} · {item.role}</p><span className="text-xs text-slate-400">{item.period}</span></div><p className="mt-2 text-sm leading-6 text-slate-600">{item.desc}</p></div>)}{!(candidate.projectHistory||[]).length&&<p className="text-sm text-slate-400">暂无结构化项目经历</p>}</div></section>
    <section><h4 className="text-sm font-black text-slate-900">技能与证书</h4><div className="mt-2 flex flex-wrap gap-2">{[...(candidate.skills||[]),...(candidate.certificates||[])].map(item=><span key={item} className="rounded-full bg-blue-50 px-3 py-1.5 text-xs font-bold text-blue-700">{item}</span>)}</div></section>
  </div>;
}

export default function CandidateResumePanel({candidate,compact=false,templateName}:Props){
  const [expanded,setExpanded]=useState(false); const [original,setOriginal]=useState(false);
  return <>
    <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
      <div className="flex flex-wrap items-center justify-between gap-3"><div className="flex items-center gap-2"><FileText className="h-4 w-4 text-blue-600"/><div><h3 className="text-base font-black text-slate-950">候选人简历</h3><p className="text-xs text-slate-400">{templateName?`当前岗位模板：${templateName}`:'与候选人档案使用同一份标准化简历数据'}</p></div></div><div className="flex gap-2"><button onClick={()=>setOriginal(true)} className="rounded-lg border border-slate-200 px-3 py-2 text-xs font-bold text-slate-600">查看原始简历</button><button onClick={()=>printResume(candidate)} className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-3 py-2 text-xs font-bold text-slate-600"><Download className="h-3.5 w-3.5"/>导出标准PDF</button><button onClick={()=>setExpanded(true)} className="inline-flex items-center gap-1 rounded-lg bg-slate-950 px-3 py-2 text-xs font-bold text-white"><Expand className="h-3.5 w-3.5"/>放大查看</button></div></div>
      <div className="mt-4"><ResumeBody candidate={candidate} compact={compact}/></div>
    </section>
    {expanded&&<div className="fixed inset-0 z-[310] flex items-center justify-center bg-slate-950/55 p-5"><button className="absolute inset-0" onClick={()=>setExpanded(false)}/><div className="relative max-h-[92vh] w-full max-w-5xl overflow-auto rounded-3xl bg-white p-6 shadow-2xl"><button onClick={()=>setExpanded(false)} className="absolute right-4 top-4 rounded-full bg-slate-100 p-2"><X className="h-4 w-4"/></button><div className="mb-5 flex items-center gap-2"><Sparkles className="h-5 w-5 text-blue-600"/><h2 className="text-xl font-black">{candidate.name} · 标准化简历</h2></div><ResumeBody candidate={candidate}/></div></div>}
    {original&&<div className="fixed inset-0 z-[315] flex items-center justify-center bg-slate-950/55 p-5"><button className="absolute inset-0" onClick={()=>setOriginal(false)}/><div className="relative max-h-[88vh] w-full max-w-4xl overflow-auto rounded-3xl bg-white p-6 shadow-2xl"><button onClick={()=>setOriginal(false)} className="absolute right-4 top-4 rounded-full bg-slate-100 p-2"><X className="h-4 w-4"/></button><div className="flex items-center gap-2"><Paperclip className="h-5 w-5 text-slate-500"/><h2 className="text-lg font-black">原始简历</h2></div><pre className="mt-4 whitespace-pre-wrap rounded-2xl bg-slate-50 p-5 text-sm leading-7 text-slate-700">{candidate.resumeText||candidate.standardResumeText||`${candidate.name}\n${candidate.position}\n${candidate.education}\n${candidate.experience}`}</pre></div></div>}
  </>;
}
