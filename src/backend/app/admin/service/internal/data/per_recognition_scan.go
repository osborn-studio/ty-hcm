// 后台扫描只从当前草稿办理稿派生待识别任务，并按版本、状态和租约去重。
package data

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RecognitionScan 描述后台扫描的一页范围与系统视图时刻。
type RecognitionScan struct {
	At      time.Time // 当前系统时刻，用于租约比较
	Engine  string    // 服务端固定引擎版本
	After   int64     // 从该原单编号之后继续翻页
	Dockets int       // 单页最多读取的办理稿数
}

// recognitionFilter 保存一次任务过滤所需的扫描条件和候选任务。
type recognitionFilter struct {
	scan      RecognitionScan    // 扫描范围与时刻
	jobs      []per.PhotoRequest // 从当前版本派生的候选任务
	revisions []int64            // 候选涉及的修订
}

// recognitionStateQuery 批量读取识别任务状态的条件。
type recognitionStateQuery struct {
	at     time.Time          // 当前系统时刻
	engine string             // 当前引擎版本
	jobs   []per.PhotoRequest // 候选任务
}

// recognitionFields 与 0022 逐项核验字段保持固定顺序。
func recognitionFields() []per.PhotoField {
	return []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder}
}

// recognitionKey 定位同一企业和照片字段的当前依据。
type recognitionKey struct {
	tenant, asset int64  // 企业与原照片
	field, basis  string // 资料项与字段摘要
}

// recognitionEngineKey 区分同版不同引擎的任务状态。
type recognitionEngineKey struct {
	base   recognitionKey // 当前照片和字段依据
	engine string         // 服务端固定引擎版本
}

// reviewKey 当前字段代次的人工核定键。
type reviewKey struct {
	field string // 资料项
	gen   int32  // 字段核验代次
}

// ScanRecognitionJobs 读取一页当前草稿办理稿并返回尚未完成或已可续做的服务端任务。
func ScanRecognitionJobs(ctx context.Context, db *ent.Client, q RecognitionScan) ([]per.PhotoRequest, int64, error) {
	if db == nil || q.At.IsZero() || q.Engine == "" || q.Dockets <= 0 || q.Dockets > 100 {
		return nil, 0, roles.ErrInvalid
	}
	docs, err := scanDockets(ctx, db, q.After, q.Dockets)
	if err != nil || len(docs) == 0 {
		return nil, 0, err
	}
	// 先整页核对草稿状态，再按当前版本派生候选任务。
	next := pageCursor(docs, q.Dockets)
	active, revIDs := activeDockets(ctx, db, docs)
	filter := recognitionFilter{scan: q, jobs: candidateJobs(docs, active, q.Engine), revisions: revIDs}
	// 最后按既有状态和人工结论去重，同一版本不重复识别。
	jobs, err := filterPending(ctx, db, filter)
	if err != nil {
		return nil, 0, err
	}
	return jobs, next, nil
}

// scanDockets 按主键翻页读取仍在办理中的入职稿，避免每轮从头扫。
func scanDockets(ctx context.Context, db *ent.Client, afterID int64, limit int) ([]*ent.HcmPerDocket, error) {
	query := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.StageIn("FILL", "SUPPLEMENT", "VERIFY", "RETURNED"),
		d.EffectiveOnNotNil(), d.IDGT(afterID)).Order(ent.Asc(d.FieldID)).Limit(limit)
	return query.All(ctx)
}

// pageCursor 满页继续向下扫描，尾页回到开头。
func pageCursor(docs []*ent.HcmPerDocket, limit int) int64 {
	if len(docs) < limit {
		return 0
	}
	return docs[len(docs)-1].ID
}

// activeDockets 批量核对草稿状态，非草稿修订不生成识别任务。
func activeDockets(ctx context.Context, db *ent.Client, docs []*ent.HcmPerDocket) (map[int64]bool, []int64) {
	ids := docketRevisions(docs)
	rows, err := db.HcmRevision.Query().Where(r.IDIn(ids...)).All(ctx)
	if err != nil {
		return map[int64]bool{}, ids
	}
	byID := revisionMap(rows)
	active := map[int64]bool{}
	for _, doc := range docs {
		// 只有同一企业账套、原单的草稿修订才处理。
		rev := byID[doc.RevisionID]
		if rev != nil && rev.TenantID == doc.TenantID && rev.BookID == doc.BookID && rev.CaseID == doc.CaseID && rev.FormKey == "entry" && rev.ApprovalState == "DRAFT" {
			active[doc.ID] = true
		}
	}
	return active, ids
}

// docketRevisions 提取本页办理稿的修订编号。
func docketRevisions(docs []*ent.HcmPerDocket) []int64 {
	ids := make([]int64, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.RevisionID)
	}
	return ids
}

// revisionMap 将本页修订按主键索引，避免逐单查询。
func revisionMap(rows []*ent.HcmRevision) map[int64]*ent.HcmRevision {
	byID := map[int64]*ent.HcmRevision{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	return byID
}

// candidateJobs 仅在内存中按当前照片版和字段摘要构造请求，不落库也不接收页面值。
func candidateJobs(docs []*ent.HcmPerDocket, active map[int64]bool, engine string) []per.PhotoRequest {
	out := []per.PhotoRequest{}
	for _, doc := range docs {
		if !active[doc.ID] {
			continue
		}
		out = append(out, docketJobs(doc, engine)...)
	}
	return out
}

// docketJobs 为同一办理稿按固定字段顺序生成当前版本定位。
func docketJobs(doc *ent.HcmPerDocket, engine string) []per.PhotoRequest {
	day := doc.EffectiveOn.Format(time.DateOnly)
	out := make([]per.PhotoRequest, 0, len(recognitionFields()))
	for _, field := range recognitionFields() {
		// 未登记的字段依据不生成任务，留给人工核对。
		j, err := CurrentPhoto(doc, field, day, engine)
		if err == nil && j.Valid() {
			out = append(out, j)
		}
	}
	return out
}

// filterPending 批量排除已有结论、有效租约、等待人工或已人工核定的同版任务。
func filterPending(ctx context.Context, db *ent.Client, f recognitionFilter) ([]per.PhotoRequest, error) {
	if len(f.jobs) == 0 {
		return f.jobs, nil
	}
	done, blocked, err := scanRecognitionStates(ctx, db, recognitionStateQuery{at: f.scan.At, engine: f.scan.Engine, jobs: f.jobs})
	if err != nil {
		return nil, err
	}
	reviewed, err := scanReviewed(ctx, db, f.jobs, f.revisions)
	if err != nil {
		return nil, err
	}
	return pendingJobs(f.jobs, f.scan.Engine, recognitionMaps{done: done, blocked: blocked, reviewed: reviewed}), nil
}

// recognitionMaps 汇总已完成、已阻断和已人工核定的任务键。
type recognitionMaps struct {
	done     map[recognitionKey]bool       // 任一引擎已有完成读数
	blocked  map[recognitionEngineKey]bool // 同引擎已有领取、人工或终止状态
	reviewed map[int64]map[reviewKey]bool  // 当前修订已人工核定的字段代次
}

// pendingJobs 按当前版本与引擎过滤候选任务。
func pendingJobs(jobs []per.PhotoRequest, engine string, m recognitionMaps) []per.PhotoRequest {
	out := make([]per.PhotoRequest, 0, len(jobs))
	for _, j := range jobs {
		if pendingJob(j, engine, m) {
			out = append(out, j)
		}
	}
	return out
}

// pendingJob 同一资料版本已有完成读数、有效领取或当前人工核定时不再生成任务。
func pendingJob(j per.PhotoRequest, engine string, m recognitionMaps) bool {
	base := recognitionKey{tenant: j.Tenant, asset: j.Asset, field: string(j.Field), basis: j.Basis}
	if m.done[base] || m.blocked[recognitionEngineKey{base: base, engine: engine}] {
		return false
	}
	return !m.reviewed[j.Revision][reviewKey{field: string(j.Field), gen: j.Generation}]
}

// scanRecognitionStates 批量读取当前任务状态，区分完成、人工和未过期领取。
func scanRecognitionStates(ctx context.Context, db *ent.Client, q recognitionStateQuery) (map[recognitionKey]bool, map[recognitionEngineKey]bool, error) {
	rows, err := recognitionRows(ctx, db, q.jobs)
	if err != nil {
		return nil, nil, err
	}
	done, blocked := classifyRecognitionRows(rows, q.at, q.engine)
	return done, blocked, nil
}

// recognitionRows 按本批企业和原件一次读取已有任务，避免逐条查询。
func recognitionRows(ctx context.Context, db *ent.Client, jobs []per.PhotoRequest) ([]*ent.HcmPerRecognition, error) {
	tenants, assets := recognitionScopes(jobs)
	return db.HcmPerRecognition.Query().Where(m.TenantIDIn(tenants...), m.AssetIDIn(assets...)).All(ctx)
}

// recognitionScopes 去重收集本批任务涉及的企业和原件，顺序固定。
func recognitionScopes(jobs []per.PhotoRequest) ([]int64, []int64) {
	tenants, assets := map[int64]bool{}, map[int64]bool{}
	for _, j := range jobs {
		tenants[j.Tenant], assets[j.Asset] = true, true
	}
	return setKeys(tenants), setKeys(assets)
}

// setKeys 将集合按原键升序输出，便于稳定查询。
func setKeys(set map[int64]bool) []int64 {
	out := make([]int64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// classifyRecognitionRows 区分完成、未过期领取、人工和可续做状态。
func classifyRecognitionRows(rows []*ent.HcmPerRecognition, at time.Time, engine string) (map[recognitionKey]bool, map[recognitionEngineKey]bool) {
	done := map[recognitionKey]bool{}
	blocked := map[recognitionEngineKey]bool{}
	for _, row := range rows {
		// 任一引擎已有完成读数时，同版任务不再重新识别。
		base := recognitionKey{tenant: row.TenantID, asset: row.AssetID, field: row.FieldCode, basis: row.BasisDigest}
		if row.State == "DONE" {
			done[base] = true
			continue
		}
		// 其他引擎的人工或领取记录不阻断当前引擎的独立任务。
		if row.EngineVersion != engine {
			continue
		}
		if recognitionBlocked(row, at) {
			blocked[recognitionEngineKey{base: base, engine: engine}] = true
		}
	}
	return done, blocked
}

// recognitionBlocked 未过期领取、人工或失败状态阻止重复领取，过期领取允许续做。
func recognitionBlocked(row *ent.HcmPerRecognition, at time.Time) bool {
	if row.State == "PROCESSING" {
		// 未过期或缺少租约的领取仍占用任务，过期后可续做。
		return row.LeaseUntil == nil || at.Before(*row.LeaseUntil)
	}
	// 人工或失败等已有状态不再自动重试。
	return true
}

// scanReviewed 批量核对当前字段代次是否已有人工核定，已核定不再自动覆盖。
func scanReviewed(ctx context.Context, db *ent.Client, jobs []per.PhotoRequest, revIDs []int64) (map[int64]map[reviewKey]bool, error) {
	rows, err := db.HcmPerReview.Query().Where(v.RevisionIDIn(revIDs...), v.Kind("FIELD")).All(ctx)
	if err != nil {
		return nil, err
	}
	wanted := wantedReviews(jobs)
	out := map[int64]map[reviewKey]bool{}
	for _, row := range rows {
		// 只记录当前任务涉及的字段代次，旧代结论不拦截新版本。
		key := reviewKey{field: row.ObjectKey, gen: row.Generation}
		if !wanted[row.RevisionID][key] {
			continue
		}
		if out[row.RevisionID] == nil {
			out[row.RevisionID] = map[reviewKey]bool{}
		}
		out[row.RevisionID][key] = true
	}
	return out, nil
}

// wantedReviews 收集本批当前任务对应的修订、字段和代次。
func wantedReviews(jobs []per.PhotoRequest) map[int64]map[reviewKey]bool {
	out := map[int64]map[reviewKey]bool{}
	for _, j := range jobs {
		if out[j.Revision] == nil {
			out[j.Revision] = map[reviewKey]bool{}
		}
		out[j.Revision][reviewKey{field: string(j.Field), gen: j.Generation}] = true
	}
	return out
}
