// 末席竞争与同源重放只用合成占用行判定：单位空闲才新建，本修订的预占转实，本修订的实占重放，其余拒绝。
package per_test

import (
	"errors"
	"sync"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// seatA 是来源 A 对某单位的占用申请；seatB 是另一来源对同一单位的申请，段号和修订各不相同。
func seatA() per.OnboardSeat {
	return per.OnboardSeat{Unit: "QUOTA/UNIT-1", Source: "SRC-A", Segment: "SEG-A", Revision: 11}
}

// seatB 是与 seatA 竞争同一单位的另一来源。
func seatB() per.OnboardSeat {
	return per.OnboardSeat{Unit: "QUOTA/UNIT-1", Source: "SRC-B", Segment: "SEG-B", Revision: 12}
}

// seatOf 按名称取申请：A 取 seatA，其余取 seatB。
func seatOf(who string) per.OnboardSeat {
	if who == "A" {
		return seatA()
	}
	return seatB()
}

// seatCase 描述一次判定及其期望；申请为零值时取 seatA。
type seatCase struct {
	name     string // 场景
	s        per.OnboardSeat
	existing per.OnboardSeat // 同企业查到的占用，没有时为零值
	state    string          // 查到占用的状态，没有占用时为空
	reserved bool            // 当前政策是否要求预占
	action   string          // 期望结果，拒绝时为空
	want     error           // 期望原因，成功时为空
}

// runSeat 逐场景判定，核对结果并确认入参没有被改写。
func runSeat(t *testing.T, cases []seatCase) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.s == (per.OnboardSeat{}) {
				tc.s = seatA()
			}
			// 记录申请和当前占用的原值。
			s, existing := tc.s, tc.existing
			action, err := s.Transition(existing, tc.state, tc.reserved)
			if action != tc.action || !errors.Is(err, tc.want) {
				t.Fatalf("得 (%q, %v)，望 (%q, %v)", action, err, tc.action, tc.want)
			}
			if s != tc.s || existing != tc.existing {
				t.Fatalf("判定改动了入参：%+v %+v", s, existing)
			}
		})
	}
}

// 单位空闲、没有占用状态且当前政策不要求预占时直接建立实占。
func TestPEROnboardSeatCreatesFreeUnit(t *testing.T) {
	runSeat(t, []seatCase{
		{name: "无需预占", state: "", reserved: false, action: "CREATE"},
	})
}

// 本修订的完整匹配预占在政策要求预占时转为实占；政策已不要求预占时不转。
func TestPEROnboardSeatConvertsOwnHold(t *testing.T) {
	runSeat(t, []seatCase{
		{name: "本修订预占转实", existing: seatA(), state: "HELD", reserved: true, action: "CONVERT"},
		{name: "已有预占但政策不再要求", existing: seatA(), state: "HELD", reserved: false, want: orgfacts.ErrConflict},
	})
}

// 本修订的完整匹配实占一律重放，与是否要求预占无关。
func TestPEROnboardSeatReplaysOwnSeat(t *testing.T) {
	runSeat(t, []seatCase{
		{name: "无需预占的重试", existing: seatA(), state: "USED", reserved: false, action: "REPLAY"},
		{name: "须预占的重试", existing: seatA(), state: "USED", reserved: true, action: "REPLAY"},
	})
}

// 申请自身的单位、来源、段号或修订缺失、只含空白或带首尾空白时拒绝，不能当作可判定的申请。
func TestPEROnboardSeatRejectsBlankRequest(t *testing.T) {
	base := seatA()
	for _, s := range []per.OnboardSeat{
		{}, {Source: base.Source, Segment: base.Segment, Revision: base.Revision},
		{Unit: " ", Source: base.Source, Segment: base.Segment, Revision: base.Revision},
		{Unit: base.Unit, Segment: base.Segment, Revision: base.Revision},
		{Unit: base.Unit, Source: " ", Segment: base.Segment, Revision: base.Revision},
		// 段号及修订各自必填。
		{Unit: base.Unit, Source: base.Source, Revision: base.Revision},
		{Unit: base.Unit, Source: base.Source, Segment: "\t"},
		{Unit: base.Unit, Source: base.Source, Segment: base.Segment},
		{Unit: base.Unit, Source: base.Source, Segment: base.Segment, Revision: -1},
		{Unit: " " + base.Unit, Source: base.Source, Segment: base.Segment, Revision: base.Revision},
		{Unit: base.Unit, Source: base.Source + " ", Segment: base.Segment, Revision: base.Revision},
	} {
		action, err := s.Transition(per.OnboardSeat{}, "", false)
		if action != "" || !errors.Is(err, orgfacts.ErrInvalid) {
			t.Fatalf("申请 %+v 应按无效输入拒绝，得 (%q, %v)", s, action, err)
		}
	}
}

// 当前政策要求预占而该单位没有本修订的预占时不能直接占用；没有占用行却带状态同样拒绝。
func TestPEROnboardSeatRejectsMissingHold(t *testing.T) {
	runSeat(t, []seatCase{
		{name: "须预占但没有预占", state: "", reserved: true, want: orgfacts.ErrMissing},
		{name: "没有占用行却有实占状态", state: "USED", reserved: false, want: orgfacts.ErrInvalid},
		{name: "没有占用行却有预占状态", state: "HELD", reserved: true, want: orgfacts.ErrInvalid},
	})
}

// 查到的占用不完整时无法判断是否同源同段，一律拒绝，不能当作空闲单位。
func TestPEROnboardSeatRejectsIncompleteExisting(t *testing.T) {
	a := seatA()
	runSeat(t, []seatCase{
		{name: "只有单位", existing: per.OnboardSeat{Unit: a.Unit}, state: "USED", want: orgfacts.ErrInvalid},
		{name: "只有修订", existing: per.OnboardSeat{Revision: a.Revision}, state: "HELD", reserved: true, want: orgfacts.ErrInvalid},
		{name: "缺来源", existing: per.OnboardSeat{Unit: a.Unit, Segment: a.Segment, Revision: a.Revision}, state: "USED", want: orgfacts.ErrInvalid},
		{name: "段号只含空白", existing: per.OnboardSeat{Unit: a.Unit, Source: a.Source, Segment: " ", Revision: a.Revision}, state: "USED", want: orgfacts.ErrInvalid},
		{name: "修订无效", existing: per.OnboardSeat{Unit: a.Unit, Source: a.Source, Segment: a.Segment}, state: "USED", want: orgfacts.ErrInvalid},
	})
}

// 同一单位被其他来源、其他段号、其他修订占用时不让建立、转实或重放，不论对方处于预占、实占还是已释放。
// 各用例只改动一个字段，确保每个字段都单独参与精确匹配。
func TestPEROnboardSeatRejectsCompetitor(t *testing.T) {
	a, b := seatA(), seatB()
	otherSegment := per.OnboardSeat{Unit: a.Unit, Source: a.Source, Segment: "SEG-C", Revision: a.Revision}
	otherRevision := per.OnboardSeat{Unit: a.Unit, Source: a.Source, Segment: a.Segment, Revision: 12}
	otherUnit := per.OnboardSeat{Unit: "QUOTA/UNIT-2", Source: a.Source, Segment: a.Segment, Revision: a.Revision}
	otherSource := per.OnboardSeat{Unit: a.Unit, Source: "SRC-B", Segment: a.Segment, Revision: a.Revision}
	runSeat(t, []seatCase{
		{name: "他源实占", existing: b, state: "USED", reserved: false, want: orgfacts.ErrConflict},
		// 相同单位不代表同一批准来源。
		{name: "他源预占", existing: b, state: "HELD", reserved: true, want: orgfacts.ErrConflict},
		{name: "同源异段实占", existing: otherSegment, state: "USED", want: orgfacts.ErrConflict},
		{name: "同源同段异修订", existing: otherRevision, state: "USED", want: orgfacts.ErrConflict},
		{name: "同源同段异单位", existing: otherUnit, state: "USED", want: orgfacts.ErrConflict},
		{name: "同段同修订仅来源不同实占", existing: otherSource, state: "USED", want: orgfacts.ErrConflict},
		{name: "同段同修订仅来源不同预占", existing: otherSource, state: "HELD", reserved: true, want: orgfacts.ErrConflict},
		{name: "他源已释放", existing: b, state: "RELEASED", reserved: true, want: orgfacts.ErrConflict},
	})
}

// 本修订的占用已释放不能继续办理；查到的占用状态无效时不做判定。
func TestPEROnboardSeatRejectsReleasedOrBadState(t *testing.T) {
	runSeat(t, []seatCase{
		{name: "本修订已释放", existing: seatA(), state: "RELEASED", reserved: true, want: orgfacts.ErrConflict},
		{name: "占用行没有状态", existing: seatA(), state: "", reserved: true, want: orgfacts.ErrInvalid},
		{name: "状态大小写不符", existing: seatA(), state: "used", want: orgfacts.ErrInvalid},
		{name: "状态带空白", existing: seatA(), state: "USED ", want: orgfacts.ErrInvalid},
		{name: "本修订状态未知", existing: seatA(), state: "OPEN", want: orgfacts.ErrInvalid},
		{name: "他源状态未知", existing: seatB(), state: "OPEN", want: orgfacts.ErrInvalid},
	})
}

// seatStore 模拟企业锁内的占用行：判定和写入在同一把串行锁内完成。
type seatStore struct {
	mu    sync.Mutex
	row   per.OnboardSeat // 当前占用
	state string          // 当前占用状态，没有占用时为空
}

// seatOutcome 是一次串行判定的结果。
type seatOutcome struct {
	who    string // 申请方名称
	action string // 判定结果，拒绝时为空
	err    error  // 拒绝原因
}

// take 在串行锁内按判定结果写入：新建和转实落为实占，重放和拒绝都不改。
func (st *seatStore) take(who string, s per.OnboardSeat, reserved bool) seatOutcome {
	st.mu.Lock()
	defer st.mu.Unlock()
	action, err := s.Transition(st.row, st.state, reserved)
	// 拒绝时不改动占用。
	if err != nil {
		return seatOutcome{who: who, err: err}
	}
	if action != "REPLAY" {
		st.row, st.state = s, "USED"
	}
	return seatOutcome{who: who, action: action}
}

// hold 模拟提交时取得获准预占：在锁内写入本修订的 HELD。
func (st *seatStore) hold(s per.OnboardSeat) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.row, st.state = s, "HELD"
}

// seatClaim 是一位参与竞争的申请方。
type seatClaim struct {
	who      string // 名称
	s        per.OnboardSeat
	reserved bool // 当前政策是否要求预占
}

// seatRace 让全部申请方同时起跑并各自在串行锁内判定；结果经通道汇总，不在协程内调用测试方法。
func seatRace(st *seatStore, claims ...seatClaim) []seatOutcome {
	start, done := make(chan struct{}), sync.WaitGroup{}
	outcomes := make(chan seatOutcome, len(claims))
	for _, c := range claims {
		done.Add(1)
		go func() {
			<-start
			outcomes <- st.take(c.who, c.s, c.reserved)
			done.Done()
		}()
	}
	// 所有竞争者就绪后同时放行。
	close(start)
	done.Wait()
	close(outcomes)
	var all []seatOutcome
	for o := range outcomes {
		all = append(all, o)
	}
	return all
}

// seatTally 把竞争结果分成以 action 成功的一方和被拒的一方：只能各有一个，拒绝原因须是冲突。
func seatTally(t *testing.T, all []seatOutcome, action string) (created, rejected []seatOutcome) {
	t.Helper()
	for _, o := range all {
		switch {
		case o.action == action && o.err == nil:
			created = append(created, o)
			// 失败方不能返回可写动作。
		case o.action == "" && errors.Is(o.err, orgfacts.ErrConflict):
			rejected = append(rejected, o)
		default:
			t.Fatalf("意外的竞争结果：%+v", o)
		}
	}
	if len(created) != 1 || len(rejected) != 1 {
		t.Fatalf("应恰好一方 %s、一方被拒，得 %+v", action, all)
	}
	return created, rejected
}

// 两个不同来源在串行锁下竞争同一单位：只有一方 CREATE，另一方拒绝；胜者同源重试 REPLAY，败者再试仍被拒。
func TestPEROnboardSeatRaceUnderSerialLock(t *testing.T) {
	var st seatStore
	created, rejected := seatTally(t, seatRace(&st, seatClaim{"A", seatA(), false}, seatClaim{"B", seatB(), false}), "CREATE")
	// 库内只留下胜者的实占。
	want := seatOf(created[0].who)
	if st.row != want || st.state != "USED" {
		t.Fatalf("应留下胜者的实占，得 (%+v, %q)", st.row, st.state)
	}
	// 同源重试重放既有结果，不再新建。
	if again := st.take(created[0].who, want, false); again.action != "REPLAY" {
		t.Fatalf("胜者重试应重放，得 (%q, %v)", again.action, again.err)
	}
	// 败者再试仍被拒，不能借胜者的占用重放，占用也不变。
	again := st.take(rejected[0].who, seatOf(rejected[0].who), false)
	if again.action != "" || !errors.Is(again.err, orgfacts.ErrConflict) || st.row != want || st.state != "USED" {
		t.Fatalf("败者再试应被拒且占用不变，得 (%q, %v)，占用 (%+v, %q)", again.action, again.err, st.row, st.state)
	}
}

// 政策要求预占时，单位空闲不能被任何来源直接占用：双方都被拒，库内仍为空。
func TestPEROnboardSeatHoldRequiredBeforeRace(t *testing.T) {
	var st seatStore
	for _, o := range seatRace(&st, seatClaim{"A", seatA(), true}, seatClaim{"B", seatB(), true}) {
		if o.action != "" || !errors.Is(o.err, orgfacts.ErrMissing) {
			t.Fatalf("须预占而没有预占时应拒绝：%+v", o)
		}
	}
	if st.row != (per.OnboardSeat{}) || st.state != "" {
		t.Fatalf("没有预占时不得留下占用，得 (%+v, %q)", st.row, st.state)
	}
}

// A 取得预占后双方在串行锁下执行：只有 A 能把预占转为实占，B 被拒；A 重试重放，占用仍是 A 的实占。
func TestPEROnboardSeatHoldConvertsUnderSerialLock(t *testing.T) {
	var st seatStore
	st.hold(seatA())
	created, rejected := seatTally(t, seatRace(&st, seatClaim{"A", seatA(), true}, seatClaim{"B", seatB(), true}), "CONVERT")
	// 胜者只能是持有预占的 A。
	if created[0].who != "A" || rejected[0].who != "B" || st.row != seatA() || st.state != "USED" {
		t.Fatalf("只有预占持有者能转实，得 %+v，占用 (%+v, %q)", created, st.row, st.state)
	}
	// 同源重试重放，他源再试仍被拒。
	if again := st.take("A", seatA(), true); again.action != "REPLAY" {
		t.Fatalf("预占持有者重试应重放，得 (%q, %v)", again.action, again.err)
	}
	if again := st.take("B", seatB(), true); again.action != "" || !errors.Is(again.err, orgfacts.ErrConflict) {
		t.Fatalf("他源再试应被拒，得 (%q, %v)", again.action, again.err)
	}
}
