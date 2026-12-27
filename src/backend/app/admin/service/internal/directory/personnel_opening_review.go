// 核对以受理批和真实原件为准，禁止用新请求替换原组。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
	"time"
)

// reviewOpening 同一命令重放只回原结果，重新核对不得替换原件。
func (x *openingSession) reviewOpening() (*api.OpeningReply, error) {
	if len(x.in.Content) != 0 || x.in.TemplateKey != "" || x.in.Decision != "PASS" {
		return nil, roles.ErrInvalid
	}
	if err := x.openingTarget(); err != nil {
		return nil, err
	}
	old, err := x.openingPrior("PER_REVIEW")
	if err != nil || old != nil {
		return old, err
	}
	if x.group.State != "ACCEPTED" || x.rev.ApprovalState != "PENDING" {
		return nil, roles.ErrConflict
	}
	return x.verifyOpening()
}

// verifyOpening 先重查经办及核对权限，再核对原件和办理凭据。
func (x *openingSession) verifyOpening() (*api.OpeningReply, error) {
	source, err := x.reviewSource()
	if err != nil {
		return nil, err
	}
	x.line = source
	evidence, err := x.openingEvidence(source)
	if err != nil {
		return nil, err
	}
	if err = x.applyOpening(evidence); err != nil {
		return nil, err
	}
	return x.replyOpening("APPLIED"), nil
}

// openingTarget 只按当前企业和原账套定位，人和门店都必须能重核。
func (x *openingSession) openingTarget() error {
	id, err := strconv.ParseInt(x.in.GroupId, 10, 64)
	if err != nil {
		return roles.ErrInvalid
	}
	q := x.lookup
	x.group, err = x.Tx.HcmPerGroup.Query().Where(g.ID(id), g.TenantID(q.Tenant), g.BookID(q.Book)).ForUpdate().Only(x.ctx)
	if err != nil || x.group.RevisionID == nil {
		return roles.ErrForbidden
	}
	x.rev, err = x.Tx.HcmRevision.Get(x.ctx, *x.group.RevisionID)
	if err != nil {
		return err
	}
	return x.readOpeningDocket()
}

// readOpeningDocket 未获权时不解密任何正文。
func (x *openingSession) readOpeningDocket() error {
	q := x.lookup
	doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.RevisionID(x.rev.ID), d.Kind("REVIEW")).Only(x.ctx)
	if err != nil || fmt.Sprint(doc.OrgID) != x.store || json.Unmarshal(doc.Form, &x.frozen) != nil {
		return roles.ErrForbidden
	}
	f := x.frozen
	if f.Actor == x.access.q.Actor || f.Binding == x.binding || f.Facts != x.in.Snapshot || doc.BasisDigest != f.Facts {
		return roles.ErrForbidden
	}
	x.lookup.Key = f.Template
	return nil
}

// reviewSource 受控解封只在本事务内短暂保留，原始经办版本必须一致。
func (x *openingSession) reviewSource() (*ent.HcmPerImportLine, error) {
	q, f := x.lookup, x.frozen
	line, err := x.Tx.HcmPerImportLine.Query().Where(l.TenantID(q.Tenant), l.GroupID(x.group.ID), l.AttemptKey(f.Attempt), l.BookID(q.Book)).Only(x.ctx)
	if err != nil || line.CommandID == nil {
		return nil, roles.ErrConflict
	}
	raw, err := x.vault.OpeningOriginal(x.ctx, x.Tx, x.openingUse(*line.CommandID, line.CompanyKey), f.Ref)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	// 切换权限、政策和原件内容后不得借原决定继续。
	if err = x.prepareOpening(raw); err != nil {
		return nil, err
	}
	if x.frozen != f || x.unit.Digest != x.group.Digest || x.unit.Key != x.group.GroupKey {
		return nil, roles.ErrConflict
	}
	return line, nil
}

// openingEvidence 按原受理和当前公司明细重建两侧回执。
func (x *openingSession) openingEvidence(line *ent.HcmPerImportLine) (OpeningEvidence, error) {
	q, f := x.lookup, x.frozen
	k := perstore.ImportRef{Tenant: q.Tenant, Book: q.Book, Batch: x.group.BatchID, Group: x.group.ID, Attempt: f.Attempt, Key: x.unit.Key, Digest: x.unit.Digest}
	a := perstore.ImportAttempt{Ref: k, Unit: x.unit, Items: map[int]int64{x.row.Line: line.ItemID}}
	m := perstore.ImportMirror{Attempt: k.Attempt, Command: *line.CommandID, CommandBook: q.Book, CommandCase: x.rev.CaseID, Revision: x.rev.ID, RevisionBook: q.Book, RevisionCase: x.rev.CaseID, Use: "REVIEW"}
	link := perstore.ImportLink{Ref: k, Item: line.ItemID, Route: x.unit.Lines[0], Mirror: m}
	receipt := perstore.ImportReceipt{Ref: k, State: "ACCEPTED", Case: x.rev.CaseID, Revision: x.rev.ID, Lines: []perstore.ImportLink{link}}
	// 只有姓名无待核候选时可直接创建。
	group, err := x.openingGroup()
	return OpeningEvidence{Attempt: a, Receipt: receipt, Group: group, Verdict: x.in.Decision}, err
}

// openingGroup 真实主岗与实际容量在采用事务中重算。
func (x *openingSession) openingGroup() (perstore.OpeningGroup, error) {
	q, f := x.lookup, x.frozen
	maker, err := x.openingMaker()
	if err != nil {
		return perstore.OpeningGroup{}, err
	}
	checker, err := x.openingAuthority(x.access, "enroll_check")
	if err != nil {
		return perstore.OpeningGroup{}, err
	}
	review := perstore.OpeningReview{Tenant: q.Tenant, Person: f.Subject, Members: []string{f.Subject}, Maker: maker, Checker: checker, Salary: true}
	b := perstore.OpeningBasis{Group: x.group.ID, Attempt: f.Attempt, Digest: x.unit.Digest, Facts: f.Facts, Maker: f.Maker, Checker: checker.Basis, Count: 1}
	row := x.openingRow(maker.Areas[0])
	group := perstore.OpeningGroup{Frozen: b, Current: b, Review: review, Names: perstore.OpeningNames{Epoch: 1, Set: f.Facts}, Rows: []perstore.OpeningRow{row}, Day: x.access.q.Date, Complete: true}
	// 与正式转实共用外层锁和原占用。
	job := data.SeatJob{Need: row.Job, Company: x.post.EmployerKey, OrgID: x.post.OrgID, Position: x.post.PositionKey, Share: "1", Occupancy: row.Job.Job}
	doc := data.SeatDocument{TenantID: q.Tenant, BookID: q.Book, CaseID: x.rev.CaseID, RevisionID: x.rev.ID}
	order := data.SeatOrder{Document: doc, Jobs: []data.SeatJob{job}}
	err = order.OpeningCapacity(x.ctx, x.Tx, &group)
	return group, err
}

// openingRow 实占起点和历史入职日分别保存，不能倒推金额和试用。
func (x *openingSession) openingRow(area per.ActionArea) perstore.OpeningRow {
	v, f := x.row.Values, x.frozen
	profile := perstore.OpeningProfile{Name: f.Ref.UID, Phone: f.Ref.UID, Document: f.Ref.UID, Card: f.Ref.UID}
	day := x.rule.Day.Format(time.DateOnly)
	job := per.SeatNeed{Kind: "PRIMARY", Job: fmt.Sprintf("open-%d", x.rev.ID), FTE: "1", Quota: x.post.QuotaKey, Period: orgfacts.Period{From: day}}
	return perstore.OpeningRow{Origin: x.unit.Lines[0].Origin, Area: area, Number: v["原工号"], Person: f.Subject, Profile: profile, Pay: f.Ref.UID, HiredOn: v["入职日期"], TrialEnd: v["试用期结束日期"], Enabled: day, Job: job}
}

// applyOpening 核对、建档、转实和回执在同一事务，任一步失败均无结果。
func (x *openingSession) applyOpening(ev OpeningEvidence) error {
	decision, err := data.InspectOpening(x.ctx, x.Tx, x.lookup.Tenant, func() (data.OpeningAttempt, error) { return ev.checked(x.ctx, x.Tx, x.Actor) })
	if err != nil {
		return err
	}
	if decision.Action != "APPLY" {
		return roles.ErrConflict
	}
	proof, err := x.approveOpening(ev)
	if err != nil {
		return err
	}
	// 只有实际落下独立核准证据才可建档。
	err = ev.bind(x.ctx, x.Tx, decision, func(_ context.Context, _ *ent.Tx, plan perstore.OpeningPlan) error {
		return x.installOpening(plan, proof)
	})
	if err != nil {
		return err
	}
	return x.openingEffect()
}

// approveOpening 使用已有镜像核对服务，禁止直接把待核改为核准。
func (x *openingSession) approveOpening(ev OpeningEvidence) (string, error) {
	req := x.openingRequest("PER_REVIEW")
	req.ObjectKey = fmt.Sprintf("revision:%d", x.rev.ID)
	c, err := x.record(req, fmt.Sprint(x.rev.ID), "COMPLETED")
	if err != nil {
		return "", err
	}
	x.command = c
	a := perstore.OpeningSubmission{Attempt: ev.Attempt, Receipt: ev.Receipt, Group: ev.Group, Binding: x.binding}
	a.Originals = map[int]perstore.OpeningOriginal{x.row.Line: {Row: x.row, Store: x.post.OrgID}}
	a.Checks = map[int64]perstore.OpeningCheckRef{x.lookup.Book: {Version: x.rev.Version, Command: c.ID}}
	return a.Approve(x.ctx, x.Tx, x.Actor)
}
