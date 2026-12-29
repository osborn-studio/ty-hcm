/* 招聘演示副本，已适配虚构数据与本地运行。 */
import { OrganizationMemberPermissions, OrganizationSettings } from './interview-types';

export const ORGANIZATION_STORAGE_KEY = 's_ai_organization_v1';

export const HR_FULL_PERMISSIONS: OrganizationMemberPermissions = {
  manageOrganization: true,
  manageJobs: true,
  manageTalent: true,
  manageInterview: true,
  manageSchedule: true,
  businessReview: true,
  sendOffer: true
};

export const BUSINESS_INTERVIEW_PERMISSIONS: OrganizationMemberPermissions = {
  manageOrganization: false,
  manageJobs: false,
  manageTalent: false,
  manageInterview: true,
  manageSchedule: true,
  businessReview: true,
  sendOffer: false
};

export const DEFAULT_MEMBER_PERMISSIONS: OrganizationMemberPermissions = {
  manageOrganization: false,
  manageJobs: false,
  manageTalent: false,
  manageInterview: false,
  manageSchedule: false,
  businessReview: false,
  sendOffer: false
};

export const INITIAL_ORGANIZATION: OrganizationSettings = {
  departments: [
    { id: 'dept-product', name: '产品中心', level: 1 },
    { id: 'dept-tech', name: '技术中心', level: 1 },
    { id: 'dept-hr', name: '人力资源中心', level: 1 },
    { id: 'dept-product-platform', name: '平台产品部', parentId: 'dept-product', level: 2 },
    { id: 'dept-product-growth', name: '增长产品部', parentId: 'dept-product', level: 2 },
    { id: 'dept-tech-backend', name: '后端研发部', parentId: 'dept-tech', level: 2 },
    { id: 'dept-tech-ai', name: 'AI算法部', parentId: 'dept-tech', level: 2 },
    { id: 'dept-hr-recruit', name: '招聘组', parentId: 'dept-hr', level: 2 }
  ],
  members: [
    { id: 'org-hr-sample11', name: '演示成员05', email: 'person06@example.invalid', phone: '10000000005', title: 'HR总监', departmentId: 'dept-hr-recruit', employmentStatus: 'active', canInterview: true, permissions: HR_FULL_PERMISSIONS },
    { id: 'org-hr-sample12', name: '演示成员06', email: 'person07@example.invalid', phone: '10000000006', title: 'HRBP', departmentId: 'dept-hr-recruit', employmentStatus: 'active', canInterview: true, permissions: HR_FULL_PERMISSIONS },
    { id: 'org-product-sample02', name: '样例02', email: 'person08@example.invalid', phone: '10000000007', title: '产品总监', departmentId: 'dept-product', employmentStatus: 'active', canInterview: true, permissions: BUSINESS_INTERVIEW_PERMISSIONS },
    { id: 'org-product-guest', name: '演示成员02', email: 'person09@example.invalid', phone: '10000000008', title: '平台产品负责人', departmentId: 'dept-product-platform', employmentStatus: 'active', canInterview: true, permissions: BUSINESS_INTERVIEW_PERMISSIONS },
    { id: 'org-product-assistant', name: '演示成员07', email: 'person10@example.invalid', phone: '10000000009', title: '业务助理（待授权演示）', departmentId: 'dept-product-platform', employmentStatus: 'active', canInterview: false, permissions: DEFAULT_MEMBER_PERMISSIONS },
    { id: 'org-tech-lead', name: '演示成员08', email: 'person11@example.invalid', phone: '10000000010', title: '研发负责人', departmentId: 'dept-tech', employmentStatus: 'active', canInterview: true, permissions: BUSINESS_INTERVIEW_PERMISSIONS },
    { id: 'org-tech-member', name: '样例01', email: 'person12@example.invalid', phone: '10000000011', title: '后端技术负责人', departmentId: 'dept-tech-backend', employmentStatus: 'active', canInterview: true, permissions: BUSINESS_INTERVIEW_PERMISSIONS }
  ],
  onboardingReminderDays: 3,
  offboardingReminderDays: 2
};

export function readOrganization(): OrganizationSettings {
  try {
    const saved = localStorage.getItem(ORGANIZATION_STORAGE_KEY);
    if (!saved) return INITIAL_ORGANIZATION;
    const parsed = JSON.parse(saved) as OrganizationSettings;
    return {
      ...parsed,
      members: (parsed.members || []).map((member) => ({
        ...member,
        phone: member.phone || INITIAL_ORGANIZATION.members.find((item) => item.id === member.id || item.name === member.name)?.phone || '',
        permissions: member.permissions || (/hr|招聘/i.test(`${member.title} ${parsed.departments?.find((department) => department.id === member.departmentId)?.name || ''}`) ? HR_FULL_PERMISSIONS : BUSINESS_INTERVIEW_PERMISSIONS)
      }))
    };
  } catch {
    return INITIAL_ORGANIZATION;
  }
}
