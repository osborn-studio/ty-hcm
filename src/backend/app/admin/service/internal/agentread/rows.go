package agentread

import (
	"context"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
)

// profileRow 本人资料的全部字段，增减都要先改接口约定。
type profileRow struct {
	Linked bool     `json:"linked"` // 账号有没有关联档案
	Name   string   `json:"name"`   // 本人姓名
	Jobs   []jobRow `json:"jobs"`   // 今天有效的工作
}

// jobRow 一份工作，不含工号。
type jobRow struct {
	Company    string `json:"company"`    // 公司
	Department string `json:"department"` // 部门
	Store      string `json:"store"`      // 门店
	Position   string `json:"position"`   // 岗位
	Supervisor string `json:"supervisor"` // 直属上级姓名
	Relation   string `json:"relation"`   // 用工类型
	Status     string `json:"status"`     // 试用期或正式
	HiredOn    string `json:"hiredOn"`    // 入职日期
}

// orgRow 一个组织的全部字段。
type orgRow struct {
	ID       uint32  `json:"id"`       // 组织编号
	ParentID *uint32 `json:"parentId"` // 上级编号，没有上级或上级不可见时为 null
	Name     string  `json:"name"`     // 名称
	Kind     string  `json:"kind"`     // 类型的中文名
	Enabled  bool    `json:"enabled"`  // 是否启用
}

// positionRow 一个岗位的全部字段。
type positionRow struct {
	Name    string `json:"name"`    // 名称
	Code    string `json:"code"`    // 岗位编号
	Org     string `json:"org"`     // 所属组织
	Enabled bool   `json:"enabled"` // 是否启用
}

// orgKinds 组织版本种类的中文名，和网页组织页一致。
var orgKinds = map[string]string{"GROUP": "集团", "SINGLE": "单体公司", "BRAND": "品牌公司", "COMPANY": "经营公司", "STORE": "门店", "DEPARTMENT": "部门", "STALL": "档口"}

// orgTypes 原目录类型的中文名，只在还没有登记组织版本时使用。
var orgTypes = map[string]string{"COMPANY": "公司", "DIVISION": "事业部", "DEPARTMENT": "部门", "TEAM": "团队", "PROJECT": "项目组", "COMMITTEE": "委员会", "REGION": "区域中心"}

// readMe 本人资料不看账套，只用令牌本人的档案范围。
func readMe(ctx context.Context, db *ent.Client, g agentaccess.Grant) (any, *listing, error) {
	p, err := directory.ReadProfile(ctx, db, g.Profile)
	if err != nil {
		return nil, nil, err
	}
	out := profileRow{Linked: p.Linked, Name: plain(p.Name), Jobs: make([]jobRow, 0, len(p.Jobs))}
	for _, j := range p.Jobs {
		out.Jobs = append(out.Jobs, jobRow{Company: plain(j.Company), Department: plain(j.Department), Store: plain(j.Store), Position: plain(j.Position),
			Supervisor: plain(j.Supervisor), Relation: plain(j.Relation), Status: plain(j.Status), HiredOn: plain(j.HiredOn)})
	}
	return out, nil, nil
}

// readOrgs 取本人今天看得到的组织。
func readOrgs(ctx context.Context, db *ent.Client, g agentaccess.Grant) (any, *listing, error) {
	rows, err := directory.VisibleOrgs(ctx, db, g.Actor)
	return nil, &listing{total: len(rows), row: func(i int) any { return orgOf(rows[i]) }}, err
}

// orgOf 看不到的上级写成 null，不认识的类型写其他，不透出编码。
func orgOf(o directory.OrgBrief) orgRow {
	out := orgRow{ID: o.ID, Name: plain(o.Name), Kind: "其他", Enabled: o.Enabled}
	if o.ParentID != 0 {
		out.ParentID = &o.ParentID
	}
	// 两套编码里 COMPANY 含义不同，按来源分别换成中文。
	if label := orgKinds[o.Kind]; label != "" {
		out.Kind = label
	} else if label := orgTypes[o.Type]; label != "" {
		out.Kind = label
	}
	return out
}

// readPositions 取本人看得到的岗位。
func readPositions(ctx context.Context, db *ent.Client, g agentaccess.Grant) (any, *listing, error) {
	rows, err := directory.VisiblePositions(ctx, db, g.Actor)
	return nil, &listing{total: len(rows), row: func(i int) any {
		p := rows[i]
		return positionRow{Name: plain(p.Name), Code: plain(p.Code), Org: plain(p.Org), Enabled: p.Enabled}
	}}, err
}
