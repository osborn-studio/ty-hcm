/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';
import { motion, AnimatePresence } from 'motion/react';
import {
  Phone,
  Mail,
  Building2,
  User,
  ArrowRight,
  CheckCircle2,
  ShieldCheck,
  Plus,
  Lock,
  HelpCircle,
  Briefcase,
  Layers,
  Sparkles
} from 'lucide-react';
import { UserAccount, Enterprise } from '../types';

interface LoginScreenProps {
  onLoginSuccess: (user: UserAccount, activeCompany: Enterprise, allUserCompanies: Enterprise[]) => void;
  mockUsers: UserAccount[];
  mockCompanies: Enterprise[];
  onAddUser: (user: UserAccount) => void;
  onAddCompany: (company: Enterprise) => void;
}

export default function LoginScreen({
  onLoginSuccess,
  mockUsers,
  mockCompanies,
  onAddUser,
  onAddCompany
}: LoginScreenProps) {
  const [lang, setLang] = useState<'zh' | 'en'>('zh');
  const [activeTab, setActiveTab] = useState<'login' | 'register'>('login');
  const [showHunterModal, setShowHunterModal] = useState(false);

  // Login Form States
  const [loginPhone, setLoginPhone] = useState('10000000012');
  const [smsCode, setSmsCode] = useState('000000');
  const [smsCountdown, setSmsCountdown] = useState(0);
  const [isSmsSending, setIsSmsSending] = useState(false);

  // Headhunter Login Form States
  const [hunterPhone, setHunterPhone] = useState('10000000013');
  const [hunterSms, setHunterSms] = useState('000000');
  const [hunterErrors, setHunterErrors] = useState<{ [key: string]: string }>({});
  const [hunterSmsCountdown, setHunterSmsCountdown] = useState(0);
  const [isHunterSmsSending, setIsHunterSmsSending] = useState(false);
  const [focusHunterField, setFocusHunterField] = useState<string | null>(null);

  // Registration Form States
  const [regPhone, setRegPhone] = useState('');
  const [regEmail, setRegEmail] = useState('');
  const [regName, setRegName] = useState('');
  const [regSms, setRegSms] = useState('');
  const [hrRegistrationMode, setHrRegistrationMode] = useState<'create' | 'join'>('create');

  // Dynamic multi-enterprise fields on registration
  const [regCompanies, setRegCompanies] = useState<string[]>(['']);

  // UI Steps
  const [step, setStep] = useState<'input' | 'enterprise_select'>('input');
  const [matchedUser, setMatchedUser] = useState<UserAccount | null>(null);
  const [userCompanies, setUserCompanies] = useState<Enterprise[]>([]);

  // Input focuses for Apple visual states
  const [focusField, setFocusField] = useState<string | null>(null);
  const [errors, setErrors] = useState<{ [key: string]: string }>({});

  const t = {
    zh: {
      brandName: "世纪云猎",
      roleTag: "HR SaaS",
      solutions: "产品方案",
      hunterLogin: "猎头登录",
      hunterGatewayTitle: "专属猎头安全登录通道",
      hunterGatewayDesc: "供第三方受托猎头服务商、专家顾问安全交付人选及追踪进度使用。您可使用体验密码，或直接点击下方按钮一键以预设猎头顾问账号进入系统：",
      oneClickHunter: "一键以猎头账号(演示成员04)进入工作台",
      close: "关闭",
      mainBannerTitle1: "极简招聘，",
      mainBannerTitle2: "触手可得。",
      introText: "世纪云猎是一款极致简明、卓越专注的极简招聘管理系统。专为高效率的招聘团队与企业HR打造，提供无干扰的核心流程管理和极致流畅的工作台操作体验。",
      clientsNote: "仅供本地体验，页面中的企业与人员均为虚构",
      loginTitle: "账号登录",
      loginSub: "使用预填的虚构号码和演示码即可体验",
      regTitle: "极速注册入驻",
      phoneLabel: "手机号码",
      phonePlaceholder: "请输入 11 位手机号",
      smsLabel: "验证码",
      smsPlaceholder: "输入系统验证码",
      getSms: "获取验证码",
      isSending: "发送中...",
      sRemain: "s 后重发",
      formLinkBtn: "登录并选择企业",
      regNameLabel: "您的演示姓名",
      regNamePlaceholder: "请输入演示姓名",
      regPhoneLabel: "手机号码（唯一登入凭证）",
      regPhonePlaceholder: "输入中国大陆手机号",
      regEmailLabel: "极简工作邮箱",
      regEmailTip: "云端猎头用来自动发送面试提醒和应聘回执。",
      regEmailPlaceholder: "person13@example.invalid",
      regSmsLabel: "验证码",
      regSmsPlaceholder: "输入 000000 开通体验",
      regEntLabel: "您的公司实体/团队名称",
      regEntBtn: "+ 绑定更多实体",
      regEntPlaceholder: "公司实体全称 (例如：世纪云猎上海部)",
      confirmRegAndLogin: "创建企业并直接登入",
      phoneCheckOk: "手机号验证成功",
      selectEntTitle: "检测到关联企业",
      selectEntSub: "您的账户关联了以下协作主体，请选择进入：",
      adminRole: "系统管理员",
      jobsCount: "个职位在招",
      candidatesCount: "名候选人",
      addMoreEnt: "入驻并开通新的实体部门",
      confirmCreate: "立即开通并直登",
      cancel: "取消",
      enterNewEntPlaceholder: "输入要入驻的新公司/部门名称",
      goBackPhone: "返回修改验证手机",
      quickLoginTab: "手机快捷登录",
      joinTab: "注册入驻",
      rights: "世纪云猎（北京）科技有限公司 版权所有",
      privacy: "隐私条款",
      terms: "服务协议",
      icp: "虚构数据",
      invalidPhone: "请输入11位演示号码",
      emptyPhone: "请输入手机号码",
      emptyCode: "请输入验证码",
      codeLengthErr: "验证码应为6位数字",
      userNotFound: "该手机号未注册，请先选择“注册入驻”",
      regPhoneExists: "该手机号已注册，请直接登入",
      regEmailInvalid: "请输入有效的电子工作邮箱",
      regNameEmpty: "请输入演示姓名",
      regCodeEmpty: "请输入验证码",
      regEntEmpty: "请至少填写一个要在世纪云猎入驻的实体名称"
    },
    en: {
      brandName: "Century Cloud Hunt",
      roleTag: "HR SaaS",
      solutions: "Solutions",
      hunterLogin: "Headhunter Login",
      hunterGatewayTitle: "Secure Portal for Recruiters",
      hunterGatewayDesc: "Used by authorized third-party agency recruiters and executive talent agents to deliver candidates. You are welcome to simulate entry with our pre-set headhunter credential below:",
      oneClickHunter: "One-Click Headhunter (Demo) Quick Sign-in",
      close: "Close",
      mainBannerTitle1: "Minimalist ATS, ",
      mainBannerTitle2: "Redefined.",
      introText: "Century Cloud Hunt is an exceptionally clean, performance-focused, and robust minimalist recruitment management system. Engineered for high-velocity teams, it delivers workspace hygiene and absolute focus.",
      clientsNote: "Leading collaborative entities integrated on cloud",
      loginTitle: "Sign In",
      loginSub: "Minimalist Recruitment System · Simple & Laser-focused",
      regTitle: "Organization Enrollment",
      phoneLabel: "Mobile Number",
      phonePlaceholder: "Enter 11-digit mobile number",
      smsLabel: "Verification Code",
      smsPlaceholder: "Enter verification code",
      getSms: "Get Code",
      isSending: "Sending...",
      sRemain: "s delay",
      formLinkBtn: "Login & Choose Organization",
      regNameLabel: "Full Name",
      regNamePlaceholder: "Your full name",
      regPhoneLabel: "Mobile (Unique Identifier)",
      regPhonePlaceholder: "Enter phone number",
      regEmailLabel: "Work Email Address",
      regEmailTip: "Used for system interview automated invites & reports.",
      regEmailPlaceholder: "person13@example.invalid",
      regSmsLabel: "SMS Code",
      regSmsPlaceholder: "Enter 000000",
      regEntLabel: "Your Corporate Entity Name",
      regEntBtn: "+ Bind More Entities",
      regEntPlaceholder: "Entity name (e.g. Century Tech Ltd)",
      confirmRegAndLogin: "Enroll & Sign In Now",
      phoneCheckOk: "Verification Successful",
      selectEntTitle: "Select Organization",
      selectEntSub: "Your credential is associated with the following structures:",
      adminRole: "Administrator",
      jobsCount: "active jobs",
      candidatesCount: "candidates",
      addMoreEnt: "Link & Add New Department",
      confirmCreate: "Authorize & Open",
      cancel: "Cancel",
      enterNewEntPlaceholder: "Enter new company/department",
      goBackPhone: "Modify Phone Number",
      quickLoginTab: "SMS Login",
      joinTab: "Create Tenant",
      rights: "Century Cloud Hunt Co., Ltd. All Rights Reserved.",
      privacy: "Privacy Policy",
      terms: "Agreement",
      icp: "Fictional data",
      invalidPhone: "Invalid 11-digit mobile number format",
      emptyPhone: "Phone number is required",
      emptyCode: "SMS code is required",
      codeLengthErr: "Code must be 6 digits",
      userNotFound: "Account not found. Please click 'Join Us' to register.",
      regPhoneExists: "Phone is already registered. Please login.",
      regEmailInvalid: "Please enter a valid email address",
      regNameEmpty: "Full name is required",
      regCodeEmpty: "SMS verify code is required",
      regEntEmpty: "Please enter at least one tenant entity name"
    }
  };

  // SMS Timer Simulation
  const handleSendSMS = () => {
    setIsSmsSending(true);
    setTimeout(() => {
      setIsSmsSending(false);
      setSmsCountdown(60);
      const timer = setInterval(() => {
        setSmsCountdown((prev) => {
          if (prev <= 1) {
            clearInterval(timer);
            return 0;
          }
          return prev - 1;
        });
      }, 1000);
    }, 800);
  };

  const handleAddField = () => {
    setRegCompanies([...regCompanies, '']);
  };

  const handleCompanyChange = (index: number, val: string) => {
    const updated = [...regCompanies];
    updated[index] = val;
    setRegCompanies(updated);
  };

  const validatePhone = (num: string) => /^1[03-9]\d{9}$/.test(num.replace(/\s+/g, ''));
  const validateEmail = (email: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email);

  const handleLoginSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const newErrors: { [key: string]: string } = {};

    if (!loginPhone) {
      newErrors.loginPhone = t[lang].emptyPhone;
    } else if (!validatePhone(loginPhone)) {
      newErrors.loginPhone = t[lang].invalidPhone;
    }

    if (!smsCode) {
      newErrors.smsCode = t[lang].emptyCode;
    } else if (smsCode.length !== 6) {
      newErrors.smsCode = t[lang].codeLengthErr;
    }

    if (Object.keys(newErrors).length > 0) {
      setErrors(newErrors);
      return;
    }

    setErrors({});

    // Find user
    const foundUser = mockUsers.find(u => u.phone === loginPhone.replace(/\s+/g, ''));
    if (!foundUser) {
      setErrors({ loginPhone: t[lang].userNotFound });
      return;
    }

    // Load registered companies
    const matchedComps = mockCompanies.filter(c => foundUser.associatedEnterpriseIds.includes(c.id));

    setMatchedUser(foundUser);
    setUserCompanies(matchedComps);

    // Switch step to enterprise selector
    setStep('enterprise_select');
  };

  const handleRegisterSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const newErrors: { [key: string]: string } = {};

    if (!regPhone || !validatePhone(regPhone)) {
      newErrors.regPhone = t[lang].invalidPhone;
    } else if (mockUsers.some(u => u.phone === regPhone)) {
      newErrors.regPhone = t[lang].regPhoneExists;
    }

    if (!regEmail || !validateEmail(regEmail)) {
      newErrors.regEmail = t[lang].regEmailInvalid;
    }

    if (!regName.trim()) {
      newErrors.regName = t[lang].regNameEmpty;
    }

    if (!regSms || regSms.length !== 6) {
      newErrors.regSms = t[lang].regCodeEmpty;
    }

    // 首位 HR 创建企业，后续 HR 加入已有企业。
    const validComps = regCompanies.filter(name => name.trim() !== '');
    if (validComps.length === 0) {
      newErrors.regCompanies = t[lang].regEntEmpty;
    }
    const joiningCompany = hrRegistrationMode === 'join'
      ? mockCompanies.find(company => company.id === validComps[0]?.trim() || company.name === validComps[0]?.trim())
      : undefined;
    if (hrRegistrationMode === 'join' && !joiningCompany) {
      newErrors.regCompanies = '未找到该企业，请输入 HR 提供的企业 ID 或完整名称';
    }

    if (Object.keys(newErrors).length > 0) {
      setErrors(newErrors);
      return;
    }

    setErrors({});

    // Create companies
    const newCompIds: string[] = [];
    const colors = ['royal', 'emerald', 'amber', 'purple', 'rose', 'sky'];

    if (joiningCompany) {
      newCompIds.push(joiningCompany.id);
    } else validComps.forEach((compName) => {
      const randomColor = colors[Math.floor(Math.random() * colors.length)];
      const compId = 'comp_' + Math.random().toString(36).substr(2, 9);
      const newComp: Enterprise = {
        id: compId,
        tenantId: compId,
        name: compName,
        logoColor: randomColor,
        industry: lang === 'zh' ? '互联网/信息技术' : 'Information Technology',
        size: lang === 'zh' ? '15-50人' : '15-50 people',
        activePositions: 2,
        candidatesCount: 5,
        unprocessedResumes: 2,
        interviewRate: 80
      };
      onAddCompany(newComp);
      newCompIds.push(compId);
    });

    // Create user
    const userId = 'user_' + Math.random().toString(36).substr(2, 9);
    const newUser: UserAccount = {
      id: userId,
      name: regName,
      phone: regPhone,
      email: regEmail,
      associatedEnterpriseIds: newCompIds
      ,accountType: 'HR'
      ,tenantId: newCompIds[0]
      ,hrWorkspaceId: `hr-workspace-${userId}`
      ,status: 'active'
    };

    onAddUser(newUser);

    // Auto set for choice screen
    const resolvedComps = mockCompanies.filter(c => newCompIds.includes(c.id));
    const freshComps = joiningCompany ? [joiningCompany] : validComps.map((name, i) => ({
      id: newCompIds[i],
      name: name,
      logoColor: 'violet',
      industry: lang === 'zh' ? '互联网科技' : 'Cloud Tech',
      size: lang === 'zh' ? '少于50人' : 'Less than 50',
      activePositions: 1,
      candidatesCount: 0,
      unprocessedResumes: 0,
      interviewRate: 100
    })) as Enterprise[];

    setMatchedUser(newUser);
    setUserCompanies(resolvedComps.length ? resolvedComps : freshComps);
    setStep('enterprise_select');
  };

  const handleSelectCompanyAndLogin = (company: Enterprise) => {
    if (matchedUser) {
      onLoginSuccess(matchedUser, company, userCompanies);
    }
  };

  // Add new enterprise in Selector
  const [newCompanyInput, setNewCompanyInput] = useState('');
  const [isAddingNewCompInSelect, setIsAddingNewCompInSelect] = useState(false);

  const handleCreateCompanyInSelect = () => {
    if (!newCompanyInput.trim() || !matchedUser) return;

    const compId = 'comp_' + Math.random().toString(36).substr(2, 9);
    const newComp: Enterprise = {
      id: compId,
      name: newCompanyInput,
      logoColor: 'emerald',
      industry: lang === 'zh' ? '新增企业咨询' : 'Startup Advisory',
      size: '1-15人',
      activePositions: 0,
      candidatesCount: 0,
      unprocessedResumes: 0,
      interviewRate: 100
    };

    onAddCompany(newComp);

    // Update current matched user
    const updatedUser = {
      ...matchedUser,
      associatedEnterpriseIds: [...matchedUser.associatedEnterpriseIds, compId]
    };
    onAddUser(updatedUser); // Update in memory

    setMatchedUser(updatedUser);
    setUserCompanies([...userCompanies, newComp]);
    setNewCompanyInput('');
    setIsAddingNewCompInSelect(false);
  };

  // SMS Timer Simulation for Headhunter
  const handleSendHunterSMS = () => {
    setIsHunterSmsSending(true);
    setTimeout(() => {
      setIsHunterSmsSending(false);
      setHunterSmsCountdown(60);
      const timer = setInterval(() => {
        setHunterSmsCountdown((prev) => {
          if (prev <= 1) {
            clearInterval(timer);
          }
          return prev - 1;
        });
      }, 1000);
    }, 450);
  };

  // Headhunter login submit
  const handleHunterLoginSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const newErrors: { [key: string]: string } = {};

    if (!hunterPhone) {
      newErrors.hunterPhone = t[lang].emptyPhone;
    } else if (!validatePhone(hunterPhone)) {
      newErrors.hunterPhone = t[lang].invalidPhone;
    }

    if (!hunterSms) {
      newErrors.hunterSms = t[lang].emptyCode;
    } else if (hunterSms.length !== 6) {
      newErrors.hunterSms = t[lang].codeLengthErr;
    }

    if (Object.keys(newErrors).length > 0) {
      setHunterErrors(newErrors);
      return;
    }

    setHunterErrors({});

    // Find headhunter user
    const foundUser = mockUsers.find(u => u.phone === hunterPhone.replace(/\s+/g, ''));
    if (!foundUser) {
      setHunterErrors({ hunterPhone: t[lang].userNotFound });
      return;
    }

    // Associated company list
    const matchedComps = mockCompanies.filter(c => foundUser.associatedEnterpriseIds.includes(c.id));

    setMatchedUser(foundUser);
    setUserCompanies(matchedComps);
    setStep('enterprise_select');
    setShowHunterModal(false);
  };

  // Fast Headhunter Signin
  const handleFastHeadhunterLogin = () => {
    const demoHr = mockUsers.find(u => u.phone === '10000000013');
    if (demoHr) {
      const demoHrComps = mockCompanies.filter(c => demoHr.associatedEnterpriseIds.includes(c.id));
      const defaultComp = demoHrComps[0] || mockCompanies[2] || {
        id: 'comp_sample',
        name: '演示组织',
        logoColor: 'amber',
        industry: 'HR微服务研发总部',
        size: '500-999人',
        activePositions: 5,
        candidatesCount: 64,
        unprocessedResumes: 2,
        interviewRate: 79
      };
      onLoginSuccess(demoHr, defaultComp as Enterprise, demoHrComps.length ? demoHrComps : [defaultComp as Enterprise]);
    } else {
      // Fallback if not found
      const firstUser = mockUsers[0] || {
        id: 'user_demoHr',
        name: '演示成员04 (Headhunter Consultant)',
        phone: '10000000013',
        email: 'person14@example.invalid',
        associatedEnterpriseIds: ['comp_sample']
      };
      const firstComp = mockCompanies[1] || mockCompanies[0];
      onLoginSuccess(firstUser, firstComp, [firstComp]);
    }
    setShowHunterModal(false);
  };

  return (
    <div className="min-h-screen bg-[#F4F6F8] text-[#1D1D1F] flex flex-col justify-between items-center px-6 relative overflow-hidden font-sans">
      {/* Background Decorative Elements (Apple-style Gradients) */}
      <div className="absolute top-[10%] left-[10%] w-[400px] h-[400px] bg-blue-100/40 rounded-full blur-[100px] pointer-events-none"></div>
      <div className="absolute bottom-[10%] right-[10%] w-[300px] h-[300px] bg-[#9612D6]/10 rounded-full blur-[80px] pointer-events-none"></div>

      {/* Top Navigation Bar / Corporate header / Brand */}
      <div className="w-full max-w-7xl pt-6 flex items-center justify-between z-10">
        <div className="flex items-center space-x-3">
          <div className="h-10 w-10 bg-blue-600 rounded-xl flex items-center justify-center shadow-xs">
            <Sparkles className="h-5 w-5 text-white animate-pulse" />
          </div>
          <div className="flex items-center">
            <span className="font-bold text-2xl text-[#1D1D1F] tracking-tight font-sans">
              {t[lang].brandName}
            </span>
            {/* Enlarged HR SaaS badge */}
            <span className="ml-3.5 text-xs py-1.5 px-3 bg-blue-50 border border-blue-200/80 text-blue-600 rounded-full font-bold shadow-xs whitespace-nowrap">
              {t[lang].roleTag}
            </span>
          </div>
        </div>

        {/* Clean right align navigation containing Product Solutions link, Headhunter login & language code toggle */}
        <div className="flex items-center space-x-6">
          <span className="text-sm font-bold text-blue-700">离线演示 · 请勿输入真实资料</span>

          {/* HEADHUNTER SPECIAL ACCESS SIGNIN */}
          <button
            type="button"
            onClick={() => setShowHunterModal(true)}
            className="px-3 py-1.5 bg-neutral-900 text-white rounded-lg text-xs font-bold hover:bg-black transition-all shadow-xs cursor-pointer"
          >
            {t[lang].hunterLogin}
          </button>

          {/* Double language switch button */}
          <button
            type="button"
            onClick={() => setLang(lang === 'zh' ? 'en' : 'zh')}
            className="px-2.5 py-1 text-xs font-medium bg-white/80 backdrop-blur-md rounded-md hover:bg-white border border-gray-200 shadow-3xs cursor-pointer flex items-center gap-1.5"
          >
            <span>{lang === 'zh' ? 'English' : '中文'}</span>
          </button>
        </div>
      </div>

      {/* Main Content Area - Split Grid for Clean Minimalism Concept */}
      <div className="w-full max-w-5xl flex flex-col lg:flex-row items-center gap-12 lg:gap-16 z-10 py-12 my-auto">

        {/* Left Side: Value Proposition (Desktop View) */}
        <div className="flex-1 text-left hidden lg:block space-y-6">
          <h1 className="text-5xl font-bold leading-tight tracking-tight text-[#1D1D1F] font-sans">
            {t[lang].mainBannerTitle1}<br/>
            <span className="text-blue-600">{t[lang].mainBannerTitle2}</span>
          </h1>
          <p className="text-base text-gray-500 leading-relaxed max-w-md font-medium">
            {t[lang].introText}
          </p>
          <div className="flex items-center gap-4 pt-4 border-t border-gray-200/50 max-w-sm">
            <div className="flex -space-x-2">
              <div className="w-9 h-9 rounded-full border-2 border-white bg-blue-600 text-white flex items-center justify-center text-[10px] font-bold">C</div>
              <div className="w-9 h-9 rounded-full border-2 border-white bg-emerald-500 text-white flex items-center justify-center text-[10px] font-bold">T</div>
              <div className="w-9 h-9 rounded-full border-2 border-white bg-royal bg-purple-600 text-white flex items-center justify-center text-[10px] font-bold">B</div>
            </div>
            <p className="text-xs text-gray-400 font-semibold">{t[lang].clientsNote}</p>
          </div>
        </div>

        {/* Right Side: Login/Select Card */}
        <div className="w-full max-w-[440px] shrink-0">
          <AnimatePresence mode="wait">
            {step === 'input' ? (
              <motion.div
                key="input-stage"
                initial={{ opacity: 0, y: 15 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -15 }}
                transition={{ duration: 0.4, ease: [0.25, 0.1, 0.25, 1] }}
                className="bg-white/95 backdrop-blur-2xl border border-white rounded-[40px] p-8 sm:p-9 shadow-[0_25px_60px_rgba(0,0,0,0.05)]"
              >
                <div className="text-center mb-6">
                  <h2 className="text-2xl font-bold tracking-tight text-[#1D1D1F]">
                    {activeTab === 'login' ? t[lang].loginTitle : t[lang].regTitle}
                  </h2>
                  <p className="text-xs text-gray-400 mt-2 font-medium">
                    {t[lang].loginSub}
                  </p>
                </div>

                {/* Slider for login/register switcher */}
                <div className="bg-gray-100 p-1 rounded-xl flex relative mb-6">
                  <button
                    type="button"
                    onClick={() => { setActiveTab('login'); setErrors({}); }}
                    className={`w-1/2 py-2 text-xs font-semibold rounded-lg transition-all duration-300 relative z-10 ${
                      activeTab === 'login' ? 'text-gray-900' : 'text-gray-500'
                    }`}
                  >
                    {t[lang].quickLoginTab}
                    {activeTab === 'login' && (
                      <motion.div
                        layoutId="tab-highlight"
                        className="absolute inset-0 bg-white rounded-lg shadow-sm -z-10"
                        transition={{ type: "spring", stiffness: 300, damping: 30 }}
                      />
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={() => { setActiveTab('register'); setErrors({}); }}
                    className={`w-1/2 py-2 text-xs font-semibold rounded-lg transition-all duration-300 relative z-10 ${
                      activeTab === 'register' ? 'text-gray-900' : 'text-gray-500'
                    }`}
                  >
                    {t[lang].joinTab}
                    {activeTab === 'register' && (
                      <motion.div
                        layoutId="tab-highlight"
                        className="absolute inset-0 bg-white rounded-lg shadow-sm -z-10"
                        transition={{ type: "spring", stiffness: 300, damping: 30 }}
                      />
                    )}
                  </button>
                </div>

                {/* Login Form */}
                {activeTab === 'login' ? (
                  <form onSubmit={handleLoginSubmit} className="space-y-4">
                    <div className="space-y-1">
                      <label className="text-xs font-bold text-gray-400 uppercase tracking-wider px-1">
                        {t[lang].phoneLabel}
                      </label>
                      <div
                        className={`flex items-center bg-gray-50 border rounded-2xl px-4 py-3 h-14 transition-all duration-200 ${
                          focusField === 'loginPhone' ? 'border-blue-600 bg-white ring-4 ring-blue-100/50' : 'border-gray-200/80'
                        }`}
                      >
                        <Phone className="h-4.5 w-4.5 text-gray-400 mr-2.5" />
                        <input
                          type="tel"
                          value={loginPhone}
                          onChange={(e) => setLoginPhone(e.target.value)}
                          placeholder={t[lang].phonePlaceholder}
                          className="bg-transparent w-full focus:outline-none text-[15px] text-[#1D1D1F] tracking-wide font-semibold"
                          onFocus={() => setFocusField('loginPhone')}
                          onBlur={() => setFocusField(null)}
                        />
                      </div>
                      {errors.loginPhone && (
                        <span className="text-xs text-red-500 mt-1 block ml-1">{errors.loginPhone}</span>
                      )}
                    </div>

                    <div className="space-y-1">
                      <div className="flex justify-between items-center px-1">
                        <label className="text-xs font-bold text-gray-400 uppercase tracking-wider">
                          {t[lang].smsLabel}
                        </label>
                        <button
                          type="button"
                          onClick={handleSendSMS}
                          disabled={smsCountdown > 0 || isSmsSending}
                          className="text-xs text-blue-600 hover:text-blue-700 disabled:text-gray-400 font-bold transition-colors cursor-pointer"
                        >
                          {isSmsSending ? t[lang].isSending : smsCountdown > 0 ? `${smsCountdown}${t[lang].sRemain}` : t[lang].getSms}
                        </button>
                      </div>
                      <div
                        className={`flex items-center bg-gray-50 border rounded-2xl px-4 py-3 h-14 transition-all duration-200 ${
                          focusField === 'smsCode' ? 'border-blue-600 bg-white ring-4 ring-blue-100/50' : 'border-gray-200/80'
                        }`}
                      >
                        <ShieldCheck className="h-4.5 w-4.5 text-gray-400 mr-2.5" />
                        <input
                          type="text"
                          maxLength={6}
                          value={smsCode}
                          onChange={(e) => setSmsCode(e.target.value)}
                          placeholder={t[lang].smsPlaceholder}
                          className="bg-transparent w-full focus:outline-none text-[15px] text-[#1D1D1F] tracking-widest font-mono font-bold"
                          onFocus={() => setFocusField('smsCode')}
                          onBlur={() => setFocusField(null)}
                        />
                      </div>
                      {errors.smsCode && (
                        <span className="text-xs text-red-500 mt-1 block ml-1">{errors.smsCode}</span>
                      )}
                    </div>

                    <button
                      type="submit"
                      className="w-full h-14 bg-[#1D1D1F] text-white rounded-2xl font-bold text-sm hover:bg-black transition-all active:scale-[0.98] shadow-lg shadow-black/5 flex items-center justify-center space-x-1.5 cursor-pointer"
                    >
                      <span>{t[lang].formLinkBtn}</span>
                      <ArrowRight className="h-4 w-4" />
                    </button>
                  </form>
                ) : (
                  /* Registration Form */
                  <form onSubmit={handleRegisterSubmit} className="space-y-3.5">
                    <div className="space-y-1">
                      <label className="text-xs font-bold text-gray-400 uppercase tracking-wider px-1">
                        {t[lang].regNameLabel}
                      </label>
                      <div
                        className={`flex items-center bg-gray-50 border rounded-xl px-3.5 py-2.5 transition-all duration-200 ${
                          focusField === 'regName' ? 'border-blue-600 bg-white' : 'border-gray-200/80'
                        }`}
                      >
                        <User className="h-4 w-4 text-gray-400 mr-2" />
                        <input
                          type="text"
                          value={regName}
                          onChange={(e) => setRegName(e.target.value)}
                          placeholder={t[lang].regNamePlaceholder}
                          className="bg-transparent w-full focus:outline-none text-xs font-semibold text-gray-900"
                          onFocus={() => setFocusField('regName')}
                          onBlur={() => setFocusField(null)}
                        />
                      </div>
                      {errors.regName && (
                        <span className="text-[10px] text-red-500 block ml-1">{errors.regName}</span>
                      )}
                    </div>

                    <div className="space-y-1">
                      <label className="text-xs font-bold text-gray-400 uppercase tracking-wider px-1">
                        {t[lang].regPhoneLabel}
                      </label>
                      <div
                        className={`flex items-center bg-gray-50 border rounded-xl px-3.5 py-2.5 transition-all duration-200 ${
                          focusField === 'regPhone' ? 'border-blue-600 bg-white' : 'border-gray-200/80'
                        }`}
                      >
                        <Phone className="h-4 w-4 text-gray-400 mr-2" />
                        <input
                          type="tel"
                          value={regPhone}
                          onChange={(e) => setRegPhone(e.target.value)}
                          placeholder={t[lang].regPhonePlaceholder}
                          className="bg-transparent w-full focus:outline-none text-xs font-semibold text-gray-900"
                          onFocus={() => setFocusField('regPhone')}
                          onBlur={() => setFocusField(null)}
                        />
                      </div>
                      {errors.regPhone && (
                        <span className="text-[10px] text-red-500 block ml-1">{errors.regPhone}</span>
                      )}
                    </div>

                    <div className="space-y-1">
                      <div className="flex justify-between items-center px-1">
                        <label className="text-xs font-bold text-gray-400 uppercase tracking-wider">
                          {t[lang].regEmailLabel}
                        </label>
                      </div>
                      <div
                        className={`flex items-center bg-gray-50 border rounded-xl px-3.5 py-2.5 transition-all duration-200 ${
                          focusField === 'regEmail' ? 'border-blue-600 bg-white' : 'border-gray-200/80'
                        }`}
                      >
                        <Mail className="h-4 w-4 text-gray-400 mr-2" />
                        <input
                          type="email"
                          value={regEmail}
                          onChange={(e) => setRegEmail(e.target.value)}
                          placeholder={t[lang].regEmailPlaceholder}
                          className="bg-transparent w-full focus:outline-none text-xs font-semibold text-gray-900"
                          onFocus={() => setFocusField('regEmail')}
                          onBlur={() => setFocusField(null)}
                        />
                      </div>
                      <p className="text-[10px] text-gray-400 ml-1 leading-normal">
                        {t[lang].regEmailTip}
                      </p>
                      {errors.regEmail && (
                        <span className="text-[10px] text-red-500 block ml-1">{errors.regEmail}</span>
                      )}
                    </div>

                    <div className="space-y-1">
                      <div className="flex justify-between items-center px-1">
                        <label className="text-xs font-bold text-gray-400 uppercase tracking-wider">
                          {t[lang].smsLabel}
                        </label>
                        <button
                          type="button"
                          onClick={handleSendSMS}
                          disabled={smsCountdown > 0 || isSmsSending}
                          className="text-[11px] text-blue-600 font-bold"
                        >
                          {smsCountdown > 0 ? `${smsCountdown}s` : t[lang].getSms}
                        </button>
                      </div>
                      <div
                        className={`flex items-center bg-gray-50 border rounded-xl px-3.5 py-2.5 transition-all duration-200 ${
                          focusField === 'regSms' ? 'border-blue-600 bg-white' : 'border-gray-200/80'
                        }`}
                      >
                        <ShieldCheck className="h-4 w-4 text-gray-400 mr-2" />
                        <input
                          type="text"
                          maxLength={6}
                          value={regSms}
                          onChange={(e) => setRegSms(e.target.value)}
                          placeholder={t[lang].regSmsPlaceholder}
                          className="bg-transparent w-full focus:outline-none text-xs font-mono font-bold text-gray-900"
                          onFocus={() => setFocusField('regSms')}
                          onBlur={() => setFocusField(null)}
                        />
                      </div>
                      {errors.regSms && (
                        <span className="text-[10px] text-red-500 block ml-1">{errors.regSms}</span>
                      )}
                    </div>

                    {/* Company Creation Section */}
                    <div className="border-t border-gray-100 pt-3 mt-1 space-y-2">
                      <div className="grid grid-cols-2 rounded-xl bg-gray-100 p-1">
                        <button type="button" onClick={()=>{setHrRegistrationMode('create');setRegCompanies(['']);}} className={`h-9 rounded-lg text-[11px] font-black ${hrRegistrationMode==='create'?'bg-white text-blue-700 shadow-sm':'text-gray-500'}`}>创建新企业</button>
                        <button type="button" onClick={()=>{setHrRegistrationMode('join');setRegCompanies(['']);}} className={`h-9 rounded-lg text-[11px] font-black ${hrRegistrationMode==='join'?'bg-white text-blue-700 shadow-sm':'text-gray-500'}`}>加入已有企业</button>
                      </div>
                      <p className="rounded-xl bg-blue-50 px-3 py-2 text-[10px] leading-4 text-blue-700">{hrRegistrationMode==='create'?'首位 HR 创建企业空间和本人独立工作空间。':'后续 HR 加入同一企业：组织架构共享，岗位、简历、日历、AI 面试与报告按 HR 工作空间隔离。'}</p>
                      <div className="flex justify-between items-center px-1">
                        <label className="text-xs font-bold text-gray-700 flex items-center">
                          <Building2 className="h-3.5 w-3.5 mr-1 text-gray-500" />
                          <span>{hrRegistrationMode==='create'?t[lang].regEntLabel:'企业 ID / 企业完整名称'}</span>
                        </label>
                        {hrRegistrationMode==='create'&&<button
                          type="button"
                          onClick={handleAddField}
                          className="text-[10px] text-blue-600 hover:underline font-bold cursor-pointer"
                        >
                          {t[lang].regEntBtn}
                        </button>}
                      </div>

                      <div className="space-y-1.5 max-h-[110px] overflow-y-auto">
                        {regCompanies.map((comp, idx) => (
                          <div key={idx} className="flex items-center bg-gray-50 border border-gray-200/80 rounded-xl px-3 py-2">
                            <span className="text-[10px] text-gray-400 mr-1.5 font-mono">{idx + 1}.</span>
                            <input
                              type="text"
                              value={comp}
                              onChange={(e) => handleCompanyChange(idx, e.target.value)}
                              placeholder={hrRegistrationMode==='create'?t[lang].regEntPlaceholder:'输入企业 ID 或完整名称'}
                              className="bg-transparent w-full focus:outline-none text-xs text-gray-900 font-semibold"
                            />
                          </div>
                        ))}
                      </div>
                      {errors.regCompanies && (
                        <span className="text-[10px] text-red-500 block ml-1">{errors.regCompanies}</span>
                      )}
                    </div>

                    <button
                      type="submit"
                      className="w-full h-12 bg-black text-white hover:bg-neutral-900 rounded-xl font-bold text-xs transition-all active:scale-[0.98] shadow-xs cursor-pointer mt-4 flex items-center justify-center space-x-1"
                    >
                      <span>{hrRegistrationMode==='create'?t[lang].confirmRegAndLogin:'注册 HR 并加入企业'}</span>
                      <ArrowRight className="h-3.5 w-3.5" />
                    </button>
                  </form>
                )}
              </motion.div>
            ) : (
              /* Enterprise Selector UI */
              <motion.div
                key="enterprise-select-stage"
                initial={{ opacity: 0, scale: 0.98 }}
                animate={{ opacity: 1, scale: 1 }}
                exit={{ opacity: 0, scale: 0.98 }}
                className="bg-white/95 backdrop-blur-2xl border border-white rounded-[40px] p-8 shadow-[0_25px_60px_rgba(0,0,0,0.05)]"
              >
                <div className="mb-5">
                  <span className="text-[10px] bg-emerald-50 text-emerald-700 font-bold py-1 px-3 rounded-full inline-flex items-center mb-2.5">
                    <CheckCircle2 className="h-3 w-3 mr-1" /> {t[lang].phoneCheckOk}
                  </span>
                  <h3 className="text-xl font-bold text-[#1D1D1F] tracking-tight">
                    {t[lang].selectEntTitle}
                  </h3>
                  <p className="text-xs text-gray-400 mt-1 leading-relaxed">
                    {t[lang].selectEntSub}
                  </p>
                </div>

                <div className="space-y-2.5 max-h-[260px] overflow-y-auto pr-1">
                  {userCompanies.map((company) => {
                    const initials = company.name.substring(0, 1);
                    return (
                      <button
                        key={company.id}
                        type="button"
                        onClick={() => handleSelectCompanyAndLogin(company)}
                        className="w-full flex items-center justify-between p-3.5 bg-white border border-gray-100 rounded-2xl transition-all hover:border-blue-600 hover:bg-blue-50/20 group text-left cursor-pointer"
                      >
                        <div className="flex items-center space-x-3">
                          <div className="h-10 w-10 rounded-xl flex items-center justify-center text-blue-600 font-bold text-sm bg-blue-50 group-hover:bg-blue-100/60 shrink-0">
                            {initials}
                          </div>
                          <div className="truncate max-w-[170px]">
                            <h4 className="font-bold text-sm text-[#1D1D1F] truncate text-ellipsis">
                              {company.name}
                            </h4>
                            <span className="text-[10px] text-gray-400 block truncate leading-none mt-1">
                              {t[lang].adminRole} · {company.industry}
                            </span>
                          </div>
                        </div>
                        <div className="text-right shrink-0">
                          <div className="text-xs font-bold text-blue-600 font-sans">
                            {company.activePositions}{t[lang].jobsCount}
                          </div>
                          <div className="text-[9px] text-gray-400">
                            {company.candidatesCount}{t[lang].candidatesCount}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>

                {/* Create company directly */}
                <div className="mt-4 pt-3.5 border-t border-gray-100">
                  {isAddingNewCompInSelect ? (
                    <div className="space-y-2">
                      <div className="flex items-center bg-gray-50 border border-gray-200 rounded-xl px-3 py-2">
                        <Building2 className="h-4 w-4 text-gray-400 mr-1.5" />
                        <input
                          type="text"
                          value={newCompanyInput}
                          onChange={(e) => setNewCompanyInput(e.target.value)}
                          placeholder={t[lang].enterNewEntPlaceholder}
                          className="bg-transparent w-full focus:outline-none text-xs text-gray-900 font-semibold"
                          autoFocus
                        />
                      </div>
                      <div className="flex gap-2">
                        <button
                          type="button"
                          onClick={handleCreateCompanyInSelect}
                          disabled={!newCompanyInput.trim()}
                          className="flex-grow bg-black text-white text-xs py-2 rounded-lg font-bold hover:bg-neutral-800 disabled:opacity-40 cursor-pointer"
                        >
                          {t[lang].confirmCreate}
                        </button>
                        <button
                          type="button"
                          onClick={() => setIsAddingNewCompInSelect(false)}
                          className="px-3 bg-gray-100 text-gray-600 text-xs py-2 rounded-lg hover:bg-gray-200 cursor-pointer"
                        >
                          {t[lang].cancel}
                        </button>
                      </div>
                    </div>
                  ) : (
                    <button
                      type="button"
                      onClick={() => setIsAddingNewCompInSelect(true)}
                      className="w-full py-2.5 border border-dashed border-gray-200 hover:border-blue-500 hover:text-blue-600 text-xs font-semibold text-gray-500 rounded-2xl flex items-center justify-center space-x-1.5 transition-all cursor-pointer"
                    >
                      <Plus className="h-4 w-4" />
                      <span>{t[lang].addMoreEnt}</span>
                    </button>
                  )}
                </div>

                {/* Back to login option */}
                <div className="text-center mt-5">
                  <button
                    type="button"
                    onClick={() => {
                      setStep('input');
                      setMatchedUser(null);
                      setUserCompanies([]);
                    }}
                    className="text-xs text-gray-400 hover:text-gray-900 font-bold transition-colors cursor-pointer"
                  >
                    {t[lang].goBackPhone}
                  </button>
                </div>
              </motion.div>
            )}
          </AnimatePresence>
        </div>

      </div>

      {/* Footer in Apple Elegant style */}
      <div className="w-full max-w-7xl pb-6 text-center text-[11px] text-gray-400 font-medium flex flex-col sm:flex-row justify-between items-center sm:px-4 z-10 space-y-2 sm:space-y-0">
        <div>
          <span>© 2026 Century Cloud Hunt. {t[lang].rights}</span>
        </div>
        <div className="flex space-x-6">
          <span>{t[lang].icp}</span>
          <a href="#privacy" className="hover:text-gray-700 transition-colors">{t[lang].privacy}</a>
          <a href="#terms" className="hover:text-gray-700 transition-colors">{t[lang].terms}</a>
        </div>
      </div>

      {/* SECURE HEADHUNTER ACCESS MODAL */}
      <AnimatePresence>
        {showHunterModal && (
          <div className="fixed inset-0 bg-black/40 backdrop-blur-md flex items-center justify-center z-50 p-4">
            <motion.div
              initial={{ scale: 0.95, opacity: 0 }}
              animate={{ scale: 1, opacity: 1 }}
              exit={{ scale: 0.95, opacity: 0 }}
              className="bg-white/95 backdrop-blur-2xl border border-gray-100 rounded-3xl p-6 sm:p-8 max-w-md w-full shadow-2xl relative"
            >
              <h3 className="text-lg font-bold text-[#1D1D1F] flex items-center gap-2 mb-1.5">
                <Briefcase className="h-5 w-5 text-blue-600 animate-pulse" />
                {lang === 'zh' ? '猎头安全登录通道' : 'Recruiter Gateway'}
              </h3>

              <p className="text-xs text-gray-500 leading-relaxed mb-5 font-medium">
                {lang === 'zh' ? '本通道专供签约受托猎头机构及专家顾问进行登入。安全校验通过后即可进入世纪云猎协同工作台。' : 'Security gateway for contracted third-party agencies and senior recruiters.'}
              </p>

              <form onSubmit={handleHunterLoginSubmit} className="space-y-4">
                {/* Hunter Phone input */}
                <div className="space-y-1">
                  <label className="text-[10px] font-bold text-gray-400 uppercase tracking-wider px-1">
                    {t[lang].phoneLabel}
                  </label>
                  <div
                    className={`flex items-center bg-gray-50 border rounded-2xl px-4 py-2.5 h-12 transition-all duration-200 ${
                      focusHunterField === 'hunterPhone' ? 'border-blue-600 bg-white ring-4 ring-blue-100/50' : 'border-gray-200/80'
                    }`}
                  >
                    <input
                      type="tel"
                      value={hunterPhone}
                      onChange={(e) => setHunterPhone(e.target.value)}
                      placeholder={t[lang].phonePlaceholder}
                      className="bg-transparent w-full focus:outline-none text-xs text-[#1D1D1F] tracking-wide font-semibold"
                      onFocus={() => setFocusHunterField('hunterPhone')}
                      onBlur={() => setFocusHunterField(null)}
                    />
                  </div>
                  {hunterErrors.hunterPhone && (
                    <span className="text-[10px] text-red-500 block ml-1">{hunterErrors.hunterPhone}</span>
                  )}
                </div>

                {/* Hunter SMS verify input */}
                <div className="space-y-1">
                  <div className="flex justify-between items-center px-1">
                    <label className="text-[10px] font-bold text-gray-400 uppercase tracking-wider">
                      {t[lang].smsLabel}
                    </label>
                    <button
                      type="button"
                      onClick={handleSendHunterSMS}
                      disabled={isHunterSmsSending || hunterSmsCountdown > 0}
                      className="text-xs text-blue-600 hover:text-blue-700 disabled:text-gray-400 font-bold transition-colors cursor-pointer"
                    >
                      {isHunterSmsSending ? t[lang].isSending : hunterSmsCountdown > 0 ? `${hunterSmsCountdown}s` : t[lang].getSms}
                    </button>
                  </div>
                  <div
                    className={`flex items-center bg-gray-50 border rounded-2xl px-4 py-2.5 h-12 transition-all duration-200 ${
                      focusHunterField === 'hunterSms' ? 'border-blue-600 bg-white ring-4 ring-blue-100/50' : 'border-gray-200/80'
                    }`}
                  >
                    <input
                      type="text"
                      maxLength={6}
                      value={hunterSms}
                      onChange={(e) => setHunterSms(e.target.value)}
                      placeholder={t[lang].smsPlaceholder}
                      className="bg-transparent w-full focus:outline-none text-xs text-[#1D1D1F] tracking-widest font-mono font-bold"
                      onFocus={() => setFocusHunterField('hunterSms')}
                      onBlur={() => setFocusHunterField(null)}
                    />
                  </div>
                  {hunterErrors.hunterSms && (
                    <span className="text-[10px] text-red-500 block ml-1">{hunterErrors.hunterSms}</span>
                  )}
                </div>

                {/* Hunter Form Submissions */}
                <div className="flex flex-col gap-2 pt-2">
                  <button
                    type="submit"
                    className="w-full h-12 bg-neutral-900 hover:bg-black text-white font-bold text-xs rounded-xl cursor-pointer shadow-xs transition-all active:scale-[0.98] flex items-center justify-center space-x-1"
                  >
                    <span>{lang === 'zh' ? '验证并登入工作台' : 'Verify & Sign In'}</span>
                    <ArrowRight className="h-4 w-4" />
                  </button>
                  <button
                    type="button"
                    onClick={() => setShowHunterModal(false)}
                    className="w-full bg-gray-100 hover:bg-gray-200 text-gray-700 font-semibold text-xs py-2.5 rounded-xl cursor-pointer transition-colors"
                  >
                    {t[lang].close}
                  </button>
                </div>
              </form>
            </motion.div>
          </div>
        )}
      </AnimatePresence>
    </div>
  );
}
