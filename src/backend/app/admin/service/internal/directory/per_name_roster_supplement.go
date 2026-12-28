// 名单作为同名来源时只补本代核实依据，不能借用入职审批权限。
package directory

import (
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// nameTickets 仅同名反馈和重派可定位独立名单，普通审批入口不接该类原单。
func (x *workSession) nameTickets(id int64) ([]*approvalTicket, error) {
	rows, err := x.approvalTickets(id)
	if err != nil || len(rows) != 0 {
		return rows, err
	}
	doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(x.Actor.TenantID)), d.BookID(x.Actor.BookID), d.CaseID(id), d.Kind("REVIEW"), d.Stage("REVIEW")).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 名单只能引用当前独立核对修订。
	t, err := x.reviewParties(doc.RevisionID)
	if err != nil || t.row.FormKey != "review" || t.row.ApprovalState != "PENDING" || t.owners.docket.ID != doc.ID {
		return nil, ErrForbidden
	}
	// 只取真实独立修订的版本，不创建普通审批进度。
	t.Value = flow.Revision{Number: t.row.RevisionNo, Version: t.row.Version, State: t.row.ApprovalState}
	return []*approvalTicket{t}, nil
}

// rosterSupplementAllowed 经办仍是本人且当前授权覆盖原门店及文件内全部公司才可补证。
func (t *approvalTicket) rosterSupplementAllowed() bool {
	d := t.owners.docket
	if !t.currentOwner() || d.Kind != "REVIEW" || d.Stage != "REVIEW" || d.RevisionID != t.row.ID {
		return false
	}
	read, err := (SelfAccess{User: t.subject}).personnelSnapshot(t.ctx, t.Tx.Client(), t.Now)
	store := fmt.Sprint(d.OrgID)
	if err != nil || read.q.Actor != t.me.Person {
		return false
	}
	// 稳定门店键与核准授权中的目录对象必须相互对应。
	object := read.nameOpeningObject(store)
	if object == "" {
		return false
	}
	job := &importSession{workSession: t.workSession, access: read, binding: t.me.BindingID, store: store, object: object}
	return t.validateRosterOwner(job, d)
}

// validateRosterOwner 共用原文件核验，不能通过当前会话代替原受理人的独立来源。
func (t *approvalTicket) validateRosterOwner(job *importSession, doc *ent.HcmPerDocket) bool {
	session := &openingSession{importSession: job, vault: t.profileNameStore(), rev: t.row}
	if json.Unmarshal(doc.Form, &session.frozen) != nil || session.frozen.Facts != doc.BasisDigest {
		return false
	}
	// 本人身份、实际绑定及账套都须与原受理一致。
	f := session.frozen
	if f.Member != t.Actor.MembershipID || f.User != t.Actor.UserID || f.Binding != t.me.BindingID || f.Actor != t.me.Person {
		return false
	}
	var err error
	session.lookup = perstore.Lookup{Tenant: doc.TenantID, Book: doc.BookID, Store: job.store, Day: job.validToday(), Key: f.Template}
	session.group, err = t.Tx.HcmPerGroup.Query().Where(g.TenantID(doc.TenantID), g.BookID(doc.BookID), g.RevisionID(t.row.ID), g.State("ACCEPTED")).Only(t.ctx)
	if err != nil {
		return false
	}
	_, err = session.reviewSource()
	return err == nil
}

// nameOpeningObject 按真实权限和门店反查唯一目录对象，禁止跨对象拼接。
func (r personnelRead) nameOpeningObject(store string) string {
	items := personnelItems(r.cat)
	found := ""
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		if !ok || it.Action != "enroll_submit" || row.Kind != "STORE" || row.Key != store || r.proof.Denied(r.cat, it.ID, row.ObjectID) || !personnelAllowed(r.q, it, row) {
			continue
		}
		if found != "" && found != row.ObjectID {
			return ""
		}
		found = row.ObjectID
	}
	return found
}

// replaceRosterNames 未决名单沿用原派发范围，不产生另一份启用或审批。
func (in nameRefreshInput) replaceRosterNames(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) error {
	if err := in.expire(d, rows); err != nil {
		return err
	}
	next, err := in.nextDocket(d)
	if err != nil {
		return err
	}
	in.store.Reviewers = DispatchOpeningNameReviewers
	call := data.OpeningNameCall{Context: in.ticket.ctx, Tx: in.ticket.Tx, Repo: in.store, Docket: next, At: in.at}
	return data.DispatchOpeningNames(call, in.cmd)
}
