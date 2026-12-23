package constants

const (
	// RoleCodeSpilt 角色代码分隔符
	RoleCodeSpilt = ":"

	// TemplateRoleCodePrefix 模板角色代码前缀
	TemplateRoleCodePrefix = "template" + RoleCodeSpilt
	// PlatformRoleCodePrefix 平台角色代码前缀
	PlatformRoleCodePrefix = "platform" + RoleCodeSpilt
	// TenantRoleCodePrefix 租户角色代码前缀
	TenantRoleCodePrefix = "tenant" + RoleCodeSpilt

	// PlatformAdminRoleCode 平台管理员角色代码
	PlatformAdminRoleCode = PlatformRoleCodePrefix + "admin"
	// TenantAdminRoleCode 租户管理员角色代码
	TenantAdminRoleCode = TenantRoleCodePrefix + "manager"
	// TenantAdminTemplateRoleCode 租户管理员模板角色代码
	TenantAdminTemplateRoleCode = TemplateRoleCodePrefix + TenantAdminRoleCode

	// TenantOrganizerRoleCode 主办方角色代码(QUE 问卷模块后台操作权)
	TenantOrganizerRoleCode = TenantRoleCodePrefix + "organizer"
	// TenantOrganizerTemplateRoleCode 主办方模板角色代码(供 CreateTenantRoleFromTemplate 克隆)
	TenantOrganizerTemplateRoleCode = TemplateRoleCodePrefix + TenantOrganizerRoleCode

	// TenantDoctorRoleCode 医生角色代码(社区听力筛查现场检测数据录入)
	TenantDoctorRoleCode = TenantRoleCodePrefix + "doctor"
	// TenantDoctorTemplateRoleCode 医生模板角色代码(供 CreateTenantRoleFromTemplate 克隆)
	TenantDoctorTemplateRoleCode = TemplateRoleCodePrefix + TenantDoctorRoleCode

	// TenantClerkRoleCode 门店店员角色代码(门店核销/数据看板本店范围,D-01 绑定驱动可见性)
	// Clerk role code for store clerks (store verification / dashboard store-scoped, D-01 binding-driven visibility)
	TenantClerkRoleCode = TenantRoleCodePrefix + "clerk"
	// TenantClerkTemplateRoleCode 店员模板角色代码(供 CreateTenantRoleFromTemplate 克隆)
	TenantClerkTemplateRoleCode = TemplateRoleCodePrefix + TenantClerkRoleCode

	// DefaultPlatformAdminRoleName 平台管理员角色默认名称
	DefaultPlatformAdminRoleName = "平台管理员"
	// DefaultTenantManagerRoleName 租户管理员角色默认名称
	DefaultTenantManagerRoleName = "租户管理员"
	// DefaultTenantOrganizerRoleName 主办方角色默认名称
	DefaultTenantOrganizerRoleName = "主办方"
	// DefaultTenantDoctorRoleName 医生角色默认名称
	DefaultTenantDoctorRoleName = "医生"
	// DefaultTenantClerkRoleName 店员角色默认名称
	// Default clerk role name
	DefaultTenantClerkRoleName = "店员"
)

func HasRoleCodePrefix(roleCode string, prefix string) bool {
	return len(roleCode) >= len(prefix) && roleCode[0:len(prefix)] == prefix
}

func IsPlatformRoleCode(roleCode string) bool {
	return HasRoleCodePrefix(roleCode, PlatformRoleCodePrefix)
}

func IsTenantRoleCode(roleCode string) bool {
	return HasRoleCodePrefix(roleCode, TenantRoleCodePrefix)
}

func IsTemplateRoleCode(roleCode string) bool {
	return HasRoleCodePrefix(roleCode, TemplateRoleCodePrefix)
}

func ExtractRoleCodeFromTemplate(roleCode string) string {
	if IsTemplateRoleCode(roleCode) {
		return roleCode[len(TemplateRoleCodePrefix):]
	}
	return roleCode
}
