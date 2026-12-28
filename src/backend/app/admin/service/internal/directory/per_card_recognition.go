// 换卡后台领取、取图及回写须复核经办本人、提交依据和当前整卡原件。
package directory

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// backgroundCardTarget 沿用后台真实经办身份，仅处理待核中的当前换卡照片。
func backgroundCardTarget(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, job per.PhotoRequest) (data.RecognitionTarget, error) {
	if doc.PersonID == nil || doc.Stage != "CARD" {
		return data.RecognitionTarget{}, ErrForbidden
	}
	x, err := backgroundSession(ctx, tx, doc)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	// 照片版、录入值及原单修订不能从任务外部替换。
	current, err := data.CurrentPhoto(doc, job.Field, "", job.Engine)
	if err != nil || current != job || !(&ProfileSession{x: x}).canRecognizeCard(doc) {
		return data.RecognitionTarget{}, ErrForbidden
	}
	target, err := data.ComparisonTarget(ctx, tx, doc, current)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	// 记录每次取图的实际经办与当前登录代次。
	target.User, target.Member, target.Binding = int64(x.me.UserID), doc.OwnerMember, doc.OwnerBindingID
	target.Actor, target.Epoch = x.me.Person, x.Actor.Epoch
	return target, nil
}

// canRecognizeCard 只有原经办仍对全范围持有同一份换卡授权，才可继续识别。
func (s *ProfileSession) canRecognizeCard(doc *ent.HcmPerDocket) bool {
	person := *doc.PersonID
	row, err := s.PendingCard(person)
	if err != nil || row == nil || row.State != "PENDING" || row.RevisionID != doc.RevisionID || row.ActorKey != s.x.me.Person ||
		row.MemberID != doc.OwnerMember || row.BindingID != doc.OwnerBindingID {
		return false
	}
	parties, err := s.CardPartiesFor(person, row)
	if err != nil || parties.ticket.owners.docket.ID != doc.ID {
		return false
	}
	// 复用换卡冻结的提交人，禁止换授权后继续旧任务。
	var body struct {
		Submitter per.ProfileGrant `json:"submitter"`
	} // 提交时完整授权
	if json.Unmarshal(parties.ticket.row.Payload, &body) != nil {
		return false
	}
	works, err := s.Works(person, s.Now())
	return err == nil && s.cardSubmitterActive(works, body.Submitter, doc.SubjectKey)
}

// cardSubmitterActive 当前授权不可由多份局部授权合并。
func (s *ProfileSession) cardSubmitterActive(works []ProfileWork, saved per.ProfileGrant, subject string) bool {
	grants, err := s.Grants("requestCard", subject, works, map[string]string{"bank.name": "read", "bank.number": "read", "bank.photo": "original"})
	if err != nil {
		return false
	}
	ids := make([]int64, 0, len(works))
	for _, w := range works {
		ids = append(ids, w.Use.Work)
	}
	aliases, err := s.Aliases()
	if err != nil {
		return false
	}
	// 不得本人经办或通过委托办理自己的换卡。
	for _, g := range grants {
		if saved.SameAuthority(g) && g.Covers("requestCard", ids) && g.Independent(aliases, []string{subject}) {
			return true
		}
	}
	return false
}
