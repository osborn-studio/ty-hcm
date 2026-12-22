// 核准输入按组织稳定编号定位，人员号和雇佣号不能用平台账号或工号替代。
package orgfacts

// Assignment 表示一段独立任职，跨店支援沿用原雇佣与份额。
type Assignment struct {
	TenantID   uint32 `json:"tenantId"`      // 企业
	OrgID      uint32 `json:"orgId"`         // 任职核准组织
	BookID     int64  `json:"bookId,string"` // 已核准查看账套
	Person     string `json:"person"`        // 永久人员号
	Employment string `json:"employment"`    // 雇佣关系号
	Segment    string `json:"segment"`       // 任职段号
	Kind       string `json:"kind"`          // PRIMARY、PART_TIME 或 SECONDMENT
	Share      string `json:"share"`         // 全职当量份额来源
	FTE        string `json:"fte"`           // 已核分配量
	Employer   string `json:"employer"`      // 合同雇主
	Worksite   string `json:"worksite"`      // 实际工作地
	Position   string `json:"position"`      // 组织岗位
	Quota      string `json:"quota"`         // 批准名额
	Occupancy  string `json:"occupancy"`     // 占用依据
	PayGroup   string `json:"payGroup"`      // 工资组
	Payor      string `json:"payor"`         // 发薪方
	Currency   string `json:"currency"`      // 已批币种
	Period     Period `json:"period"`        // 任职区间
	Revision   int64  `json:"revision"`      // 来源版本
	Evidence   string `json:"evidence"`      // 核准依据
}

// Reference 必须与具体任职段和引用对象完全匹配。
type Reference struct {
	TenantID  uint32 `json:"tenantId"`            // 企业
	OrgID     uint32 `json:"orgId"`               // 所属组织
	Kind      string `json:"kind"`                // POSITION、QUOTA、PAY_GROUP
	ID        string `json:"id"`                  // 编号
	Segment   string `json:"segment"`             // 核准任职段
	Position  string `json:"position,omitempty"`  // 名额对应岗位
	Occupancy string `json:"occupancy,omitempty"` // 名额实际占用依据
	Payor     string `json:"payor,omitempty"`     // 工资组发薪方
	Currency  string `json:"currency,omitempty"`  // 工资组币种
	Period    Period `json:"period"`              // 覆盖期间
	Revision  int64  `json:"revision"`            // 核准版本
	Evidence  string `json:"evidence"`            // 核准依据
}

// Cost 用十进制原文表达比例，缺值和零严格区分。
type Cost struct {
	TenantID uint32 `json:"tenantId"` // 企业
	OrgID    uint32 `json:"orgId"`    // 适用组织
	Source   string `json:"source"`   // 核准来源行
	Object   string `json:"object"`   // 被分摊对象
	Center   string `json:"center"`   // 成本中心
	Currency string `json:"currency"` // 原币种
	Ratio    string `json:"ratio"`    // 批准比例
	Period   Period `json:"period"`   // 核准期间
	Revision int64  `json:"revision"` // 核准版本
	Evidence string `json:"evidence"` // 核准依据
}

// Posting 集团汇总沿用原业务行、主账套和结果编号，不另造应发单据。
type Posting struct {
	TenantID      uint32 `json:"tenantId"`             // 企业
	OrgID         uint32 `json:"orgId"`                // 来源组织
	BookID        int64  `json:"bookId,string"`        // 取得该结果引用的核准账套
	PrimaryBookID int64  `json:"primaryBookId,string"` // 主核算账套
	Business      string `json:"business"`             // 业务类别
	Source        string `json:"source"`               // 原始来源行
	Result        string `json:"result"`               // 原结果编号
	Currency      string `json:"currency"`             // 原币种
	Amount        string `json:"amount"`               // 核准原总额
	Period        Period `json:"period"`               // 原核算区间
	Revision      int64  `json:"revision"`             // 来源修订
	Evidence      string `json:"evidence"`             // 核准引用依据
}
