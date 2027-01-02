// 授权已经生效，但人还没有正式入职、已经离职或还有在办入职单时，账号继续保持入职专用。
package server_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/pkg/entgo/viewer"
)

// notReady 每种情况只差一个条件，其余条件全部满足，证明每一条都单独起作用。
var notReady = map[string]func(*testing.T, *holdCase) *convertCase{
	"入职单还没办完": func(t *testing.T, h *holdCase) *convertCase {
		c := convertOn(t, h, entryOrder{subject: "m2", company: "co1", stage: "VERIFY"})
		c.hire(t, holdWork{person: "m2", company: "co2", from: -1})
		return c
	},
	"另一家公司还有在办入职单": func(t *testing.T, h *holdCase) *convertCase {
		c := readyEntry(t, h, holdWork{from: -1})
		c.order(t, entryOrder{subject: "m2", company: "co2", stage: "FILL"})
		return c
	},
	// 在办单登记在本人已归并的旧人员键下。
	"合并前的旧档案还有在办入职单": func(t *testing.T, h *holdCase) *convertCase {
		c := readyEntry(t, h, holdWork{from: -1})
		c.order(t, entryOrder{subject: c.mergedPerson(t), company: "co2", stage: "SUBMIT"})
		return c
	},
	// 按本人查不到这张单，只能按本账号的入口核对。
	"本账号名下的入职单登记在别的人员键": func(t *testing.T, h *holdCase) *convertCase {
		c := readyEntry(t, h, holdWork{from: -1})
		c.cancelledEntry(t, c.order(t, entryOrder{subject: "pending-key", company: "co2", stage: "FILL"}))
		return c
	},
	"有一张入职单属于已结束的关联": func(t *testing.T, h *holdCase) *convertCase {
		c := readyEntry(t, h, holdWork{from: -1})
		row := c.enter(t, c.order(t, entryOrder{subject: "m2", company: "co2", stage: "APPLIED"}), "READ_ONLY")
		row.Update().SetBindingID(c.endedBinding(t)).ExecX(viewer.NewSystemViewerContext(t.Context()))
		return c
	},
	// 原单查不到时，无法确认已经办结。
	"有一张入职单查不到原单": func(t *testing.T, h *holdCase) *convertCase {
		c := readyEntry(t, h, holdWork{from: -1})
		d := c.order(t, entryOrder{subject: "m2", company: "co2", stage: "APPLIED"})
		c.cancelledEntry(t, d)
		c.db.Client.HcmPerDocket.DeleteOne(d).ExecX(viewer.NewSystemViewerContext(t.Context()))
		return c
	},
	// 以下三种都办完了入职，只是现在没有在职的工作。
	"已办离职": func(t *testing.T, h *holdCase) *convertCase {
		today := 0
		return readyEntry(t, h, holdWork{from: -30, until: &today})
	},
	"离职已收权，还没确认交接": func(t *testing.T, h *holdCase) *convertCase {
		c := convertOn(t, h, entryOrder{subject: "m2", company: "co1", stage: "APPLIED"})
		c.leave(t, c.hire(t, holdWork{person: "m2", company: "co1", from: -30}), -1, time.Now().Add(-time.Minute))
		return c
	},
	// 雇佣还没开始，或根本没有雇佣。
	"还没到入职日": func(t *testing.T, h *holdCase) *convertCase {
		return readyEntry(t, h, holdWork{from: 3})
	},
	"没有雇佣": func(t *testing.T, h *holdCase) *convertCase {
		return convertOn(t, h, entryOrder{subject: "m2", company: "co1", stage: "APPLIED"})
	},
}

// readyEntry 已办完的入职单加一份指定起止的雇佣。
func readyEntry(t *testing.T, h *holdCase, w holdWork) *convertCase {
	t.Helper()
	c := convertOn(t, h, entryOrder{subject: "m2", company: "co1", stage: "APPLIED"})
	w.person, w.company = "m2", "co1"
	c.hire(t, w)
	return c
}

// mergedPerson 登记一份已并入本人的旧档案，返回旧人员键。
func (c *convertCase) mergedPerson(t *testing.T) string {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	root := db.HcmPerPerson.Query().Where(hcmperperson.PersonKey("m2")).OnlyX(ctx)
	db.HcmPerPerson.Create().SetTenantID(root.TenantID).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).SetPersonKey("m2-old").
		SetPersonNo("secret-no-old").SetDisplayName("合成旧名").SetProofRef("verified").SetState("MERGED").SetCanonicalID(root.ID).ExecX(ctx)
	return "m2-old"
}

// endedBinding 补一段已经结束的本人关联，返回编号。
func (c *convertCase) endedBinding(t *testing.T) int64 {
	t.Helper()
	at := time.Now().UTC()
	return c.db.Client.HcmPersonBinding.Create().SetUserID(int64(c.user)).SetPersonKey("m2").SetEvidenceRef("old").
		SetBoundAt(at.Add(-2 * time.Hour)).SetEndedAt(at.Add(-time.Hour)).SaveX(viewer.NewSystemViewerContext(t.Context())).ID
}

// cancelledEntry 给同一账号再补一个已取消的专用入口。
func (c *convertCase) cancelledEntry(t *testing.T, d *ent.HcmPerDocket) *ent.HcmPerEntryAccess {
	t.Helper()
	row := c.enter(t, d, "WRITABLE")
	return row.Update().SetState("CANCELLED").SetExpiresAt(time.Now().Add(-time.Minute)).SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// TestPEREntryConvertBlocked 授权照常生效，但条件不齐时账号仍只能看自己的入职单。
func TestPEREntryConvertBlocked(t *testing.T) {
	for name, prepare := range notReady {
		t.Run(name, func(t *testing.T) {
			c := prepare(t, newHoldCase(t))
			id, before := c.holdRole(t, c.request(t, "a")), c.grantRows(t)
			c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
			require.NotEqual(t, before, c.grantRows(t), "条件不齐也不能影响授权本身")
			c.unchanged(t)
		})
	}
}

// TestPEREntryConvertLater 办完入职前已经生效的授权不会自动解除，收紧权限也不解除，下一次授权生效时才解除。
func TestPEREntryConvertLater(t *testing.T) {
	c := convertOn(t, newHoldCase(t), entryOrder{subject: "m2", company: "co1", stage: "READY"})
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "a"))), 200)
	c.unchanged(t)
	// 随后办完入职并在职。
	c.doc.Update().SetStage("APPLIED").ExecX(viewer.NewSystemViewerContext(t.Context()))
	c.hire(t, holdWork{person: "m2", company: "co1", from: -1})
	c.unchanged(t)
	// 明确拒绝和撤回都在收紧权限，不能反而开放账号。
	directCommit(t, c.fixture, directRequest(t, c.fixture, c.user, "DENY"))
	c.unchanged(t)
	c.save(t, c.user)
	c.unchanged(t)
	old := c.worker(t)
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "b"))), 200)
	storeMember{c.user, c.opened(t, old)}.expect(t, c.roleID, "view/b")
}

// TestPEREntryConvertNotice 离职已核准但还没过最后工作日的人仍然在职，授权生效时照常解除。
func TestPEREntryConvertNotice(t *testing.T) {
	c := convertOn(t, newHoldCase(t), entryOrder{subject: "m2", company: "co1", stage: "APPLIED"})
	cut := c.leave(t, c.hire(t, holdWork{person: "m2", company: "co1", from: -30}), 2, time.Now().Add(48*time.Hour))
	// 收权以前，实际收权时刻是空的。
	c.db.Client.HcmPerExitCurrent.UpdateOne(cut).ClearCutAt().ExecX(viewer.NewSystemViewerContext(t.Context()))
	old := c.worker(t)
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "a"))), 200)
	storeMember{c.user, c.opened(t, old)}.expect(t, c.roleID, "view/a")
}

// TestPEREntryConvertEmpty 只分配角色、没有选任何门店时没有业务授权，核准和直接生效都不解除。
func TestPEREntryConvertEmpty(t *testing.T) {
	c := newConvertCase(t)
	for _, choices := range [][]object{{}, {choice("view")}} {
		in := c.request(t, "a")
		in["choices"] = choices
		c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, in)), 200)
		c.unchanged(t)
	}
	// 已有核准件时不经待核，同样不解除。
	in := c.request(t, "a")
	in["choices"] = []object{}
	grantDocument(t, scopeApproval(t, c.fixture, in))
	c.call(t, allocationChange, c.review(t, in), 200)
	c.unchanged(t)
}

// refusals 三种办理都不会让授权生效。
var refusals = map[string]func(*testing.T, *convertCase, int64){
	"放弃": func(t *testing.T, c *convertCase, id int64) {
		c.second.call(t, holdRoot+"/drop", object{"id": c.approval(id)["id"]}, 200)
	},
	"发起人自己核准": func(t *testing.T, c *convertCase, id int64) {
		c.call(t, holdRoot+"/approve", c.approval(id), 403)
	},
	// 目录换版后，原申请不能再核准。
	"申请后目录换版": func(t *testing.T, c *convertCase, id int64) {
		c.source = c.storeCatalog(t)
		c.source["version"] = "v2"
		c.source["managers"] = append(c.source["managers"].([]object), object{"userId": c.approver(t).UserID, "personKey": "m1"})
		c.publish(t)
		c.second.call(t, holdRoot+"/approve", c.approval(id), 409)
	},
}

// TestPEREntryConvertRefused 放弃、无权核准和内容已变化的申请都不生效，账号保持入职专用。
func TestPEREntryConvertRefused(t *testing.T) {
	for name, refuse := range refusals {
		t.Run(name, func(t *testing.T) {
			c := newConvertCase(t)
			id, before := c.holdRole(t, c.request(t, "a")), c.grantRows(t)
			// 授权记录和账号都必须保持原样。
			refuse(t, c, id)
			require.Equal(t, before, c.grantRows(t))
			c.unchanged(t)
		})
	}
}

// faults 分别让去标记和写记录这两步失败，其他写入不受影响。
var faults = map[string]func(*ent.Client, *bool){
	"入口写入失败": func(db *ent.Client, broken *bool) {
		db.HcmPerEntryAccess.Use(faultOn(broken, func(ent.Mutation) bool { return true }))
	},
	"业务记录写入失败": func(db *ent.Client, broken *bool) {
		db.HcmEvent.Use(faultOn(broken, func(m ent.Mutation) bool {
			code, _ := m.(*ent.HcmEventMutation).EventCode()
			return code == entryConvertEvent
		}))
	},
}

// TestPEREntryConvertFault 解除或记录失败时，授权、核准和解除一起撤销，恢复后可以重新核准。
func TestPEREntryConvertFault(t *testing.T) {
	for name, install := range faults {
		t.Run(name, func(t *testing.T) {
			c := newConvertCase(t)
			id, broken, before := c.holdRole(t, c.request(t, "a")), true, c.grantRows(t)
			install(c.db.Client, &broken)
			code, _ := activationRaw24(c.second, holdRoot+"/approve", c.approval(id))
			require.Equal(t, 503, code)
			require.Equal(t, before, c.grantRows(t))
			require.Len(t, c.open(t), 1, "失败后申请仍应待核")
			c.unchanged(t)
			// 恢复后用原内容重新核准。
			broken = false
			old := c.worker(t)
			c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
			storeMember{c.user, c.opened(t, old)}.expect(t, c.roleID, "view/a")
		})
	}
}

// faultOn 开关打开时让命中的写入失败，用来证明同一事务整体撤销。
func faultOn(broken *bool, hit func(ent.Mutation) bool) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if *broken && hit(m) {
				return nil, errors.New("模拟存储故障")
			}
			return next.Mutate(ctx, m)
		})
	}
}
