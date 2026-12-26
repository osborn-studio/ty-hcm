// 审批核看只读原件元数据和逐件日志。文件授权、取件与回传由材料入口负责。
package perstore

import (
	"context"
	"encoding/json"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	file "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	asset "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	view "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/flow"
)

// ApprovalRange 限定当前账套已核准的原单修订，不能按附件号越权读取。
type ApprovalRange struct {
	Tenant    int64   // 当前企业。
	Book      int64   // 当前账套。
	Revisions []int64 // 本次处理的入职修订。
	User      int64   // 仅读取当前实办账号已有的核看证据。
}

// ApprovalPiece 只留生成核看集合所需的有序标识和版本，绝不读取密文或对象键。
type ApprovalPiece struct {
	CaseID        int64  // 密封资料来源原单。
	Category      string // 正面、反面或明确双面。
	Seq           int32  // 同类材料序号。
	AssetID       int64  // 唯一业务原件。
	Version       int64  // 原件行版。
	Edition       int64  // 上传版本。
	SecretID      int64  // 密封记录标识。
	SecretVersion int64  // 密封记录版本。
	FileID        int64  // 绑定的业务附件行。
	FileVersion   int64  // 业务附件行版本。
}

// ApprovalOriginals 汇总本修订全部必看件，缺件、非法范围或版本不符时不能批准。
type ApprovalOriginals struct {
	Pieces  []ApprovalPiece                // 已按类别、同类序号与编号排序。
	invalid bool                           // 避免忽略无效件后错误采用剩下的件。
	logs    map[int64][]*ent.HcmPerViewLog // 只保留本人的审批用途凭据，按来源分组。
}

// LoadApprovalOriginals 必须使用调用方的已选账事务。材料元数据与证据均按修订批量读取。
func LoadApprovalOriginals(ctx context.Context, db *ent.Client, q ApprovalRange) (map[int64]*ApprovalOriginals, error) {
	if q.Tenant <= 0 || q.Book <= 0 || len(q.Revisions) == 0 {
		return nil, flow.ErrInvalid
	}
	byID := map[int64]*ApprovalOriginals{}
	for _, id := range q.Revisions {
		byID[id] = &ApprovalOriginals{logs: map[int64][]*ent.HcmPerViewLog{}}
	}
	files, err := db.HcmFileRef.Query().Where(file.TenantID(q.Tenant), file.BookID(q.Book), file.RevisionIDIn(q.Revisions...), file.RemovedAtIsNil()).
		Select(file.FieldRevisionID, file.FieldVersion, file.FieldContentDigest).All(ctx)
	if err != nil {
		return nil, err
	}
	// 只从有效文件引用查原件，不能使用同人其他修订的证件。
	bundle := approvalBundle{records: byID, files: map[int64]*ent.HcmFileRef{}}
	if err = bundle.assets(ctx, db, q.Tenant, files); err != nil {
		return nil, err
	}
	if q.User > 0 {
		err = q.attachLogs(ctx, db, byID)
	}
	return byID, err
}

// approvalBundle 按文件反查真实归属，不以原件请求参数确定修订。
type approvalBundle struct {
	records map[int64]*ApprovalOriginals // 按修订分组。
	files   map[int64]*ent.HcmFileRef    // 仅包含本次合格引用。
}

// assets 只按真实附件取密封记录的标识与版本。
func (b approvalBundle) assets(ctx context.Context, db *ent.Client, tenant int64, files []*ent.HcmFileRef) error {
	var ids []int64
	for _, f := range files {
		b.files[f.ID] = f
		ids = append(ids, f.ID)
	}
	rows, err := db.HcmPerAsset.Query().Where(asset.TenantID(tenant), asset.FileRefIDIn(ids...), asset.SupersededAtIsNil(),
		asset.CategoryIn("ID_FRONT", "ID_BACK", "ID_BOTH")).Order(ent.Asc(asset.FieldCategory, asset.FieldSeq, asset.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	return b.sealed(ctx, db, tenant, rows)
}

// sealed 仅选择有效行的不可逆摘要及版本，缺件与替换件不得借旧凭据。
func (b approvalBundle) sealed(ctx context.Context, db *ent.Client, tenant int64, rows []*ent.HcmPerAsset) error {
	var ids []int64
	for _, a := range rows {
		ids = append(ids, a.SecretID)
	}
	records, err := db.HcmPerSecret.Query().Where(secret.TenantID(tenant), secret.IDIn(ids...), secret.PurgedAtIsNil(), secret.EraseState("OPEN"),
		secret.Item("identity.photo"), secret.CaseIDNotNil()).Select(secret.FieldCaseID, secret.FieldVersion, secret.FieldDigest).All(ctx)
	if err != nil {
		return err
	}
	byID := map[int64]*ent.HcmPerSecret{}
	for _, s := range records {
		byID[s.ID] = s
	}
	// 不从扩展名或文件名猜测资料归属。
	for _, a := range rows {
		f := b.files[*a.FileRefID]
		b.records[f.RevisionID].add(a, f, byID[a.SecretID])
	}
	return nil
}

// add 身份证原件不得夹带申请人其他无权资料。
func (o *ApprovalOriginals) add(a *ent.HcmPerAsset, f *ent.HcmFileRef, s *ent.HcmPerSecret) {
	var fields []string
	if s == nil || s.Digest != f.ContentDigest || json.Unmarshal(a.FieldSet, &fields) != nil || !slices.Equal(fields, []string{"identity.photo"}) {
		o.invalid = true
		return
	}
	o.Pieces = append(o.Pieces, ApprovalPiece{*s.CaseID, a.Category, a.Seq, a.ID, a.Version, a.Edition, a.SecretID, s.Version, f.ID, f.Version})
}

// attachLogs 仅装载本人的审批核看用途，其他用途不能冒充审批凭据。
func (q ApprovalRange) attachLogs(ctx context.Context, db *ent.Client, byID map[int64]*ApprovalOriginals) error {
	rows, err := db.HcmPerViewLog.Query().Where(view.TenantID(q.Tenant), view.BookID(q.Book), view.RevisionIDIn(q.Revisions...),
		view.UserID(q.User), view.Purpose("APPROVAL"), view.FieldCode("identity.photo"), view.PoolIDNotNil(), view.ReviewIDIsNil()).
		Order(ent.Asc(view.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		o := byID[*r.RevisionID]
		o.logs[*r.PoolID] = append(o.logs[*r.PoolID], r)
	}
	return nil
}
