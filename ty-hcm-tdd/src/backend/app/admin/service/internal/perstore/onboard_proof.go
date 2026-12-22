// 本地办理须同时具备服务、到岗、责任与成本等独立批准依据。
package perstore

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryProof 核准原件按预留段号定位，不能由办理请求提供。
type EntryProof struct {
	// 原始单据及受理范围
	Book    string `json:"bookId"`
	Company string `json:"company"`
	Store   string `json:"store"`
	Source  string `json:"sourceKey"`
	Version string `json:"sourceVersion"`
	Segment string `json:"segmentNo"`
	// 服务身份与实际到岗
	Revision   string `json:"revisionId"`
	Arrival    string `json:"arrivalDate"`
	Service    string `json:"service"`
	Authority  string `json:"authority"`
	Attendance string `json:"attendance"`
	State      string `json:"arrivalState"`
	// 组织、岗位和用工
	Org      string `json:"orgId"`
	Position string `json:"position"`
	Quota    string `json:"quota"`
	Worksite string `json:"worksite"`
	Relation string `json:"relation"`
	Status   string `json:"status"`
	// 工作地和工资组
	Zone     string `json:"zone"`
	PayGroup string `json:"payGroup"`
	Payor    string `json:"payor"`
	Currency string `json:"currency"`
	Operator string `json:"operator"`
	Legal    string `json:"legal"`
	// 责任主体及全额成本
	Declarant string `json:"declarant"`
	Calendar  string `json:"calendar"`
	Center    string `json:"center"`
	Ratio     string `json:"ratio"`
}

// EntryApproval 从唯一有效的本地批准版本提取资料，缺失时不装配处理服务。
func (q Lookup) EntryApproval(ctx context.Context, db *ent.Client, segment string) (EntryProof, *ent.HcmPerPolicy, error) {
	var p EntryProof
	row, err := q.policy(ctx, db, "APPROVAL", "entry-"+segment)
	if err != nil {
		return p, nil, err
	}
	if decode(row.Spec, &p) != nil || p.Book != fmt.Sprint(q.Book) || p.Store != q.Store || p.Source != q.Key || p.Version != fmt.Sprint(q.Version) || p.Segment != segment {
		return EntryProof{}, nil, roles.ErrConflict
	}
	// 外部占用不自动视为本地扣减，本地长期首职不得套用有限的依据。
	if p.Authority != "LOCAL" || p.Service != "PER_ENTRY" || p.Arrival != q.Day.Format("2006-01-02") || row.ValidUntil != nil || !keys(p.Attendance) {
		return EntryProof{}, nil, roles.ErrConflict
	}
	return p, row, nil
}
