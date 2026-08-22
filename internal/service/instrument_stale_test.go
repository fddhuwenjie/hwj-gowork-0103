package service

import (
	"testing"

	"airfield/internal/apperr"
	"airfield/internal/audit"
)

// TestInstrumentUpdateStaleOverwrite 回归：两名维护者先后打开同一台仪器，
// 一人保存新名称后，另一人持旧版本再提交必须返回版本冲突，不得覆盖刚保存的数据，
// 也不得产生更新记录或推进版本号。
func TestInstrumentUpdateStaleOverwrite(t *testing.T) {
	env := newTestEnv(t)
	inst := env.makeInstrument("INS-S1") // version 1

	// 维护者 A 先保存新名称（旧版本 1 → 新版本 2）。
	updated, err := env.svc.Instrument.Update(env.ctx(), "maint-a", inst.ID, UpdateInstrumentReq{
		Name: "新名称-A", Model: inst.Model, ExpectedVersion: inst.Version,
	})
	if err != nil {
		t.Fatalf("维护者 A 首次保存应成功: %v", err)
	}
	if updated.Name != "新名称-A" || updated.Version != inst.Version+1 {
		t.Fatalf("维护者 A 保存结果异常: %+v", updated)
	}

	// 维护者 B 拿着旧副本（version 1）再提交：必须版本冲突，不得覆盖。
	staleReq := UpdateInstrumentReq{
		Name: "旧名称-B", Model: inst.Model, ExpectedVersion: inst.Version,
	}
	if _, err := env.svc.Instrument.Update(env.ctx(), "maint-b", inst.ID, staleReq); err == nil {
		t.Fatal("旧副本提交应返回版本冲突，实际成功并覆盖了现有数据")
	} else {
		assertAppErr(t, err, apperr.CodeVersion)
	}

	// 现存数据应仍是维护者 A 的保存结果，未被旧副本覆盖。
	current, err := env.svc.Instrument.Get(env.ctx(), inst.ID)
	if err != nil {
		t.Fatalf("查询仪器失败: %v", err)
	}
	if current.Name != "新名称-A" {
		t.Fatalf("旧副本覆盖了现有数据，当前名称 %q 期望 %q", current.Name, "新名称-A")
	}
	if current.Version != inst.Version+1 {
		t.Fatalf("冲突提交不应推进版本号，当前 %d 期望 %d", current.Version, inst.Version+1)
	}

	// 不得为冲突的提交产生更新审计记录（同一事务回滚）。
	audits, err := env.svc.Tx().Read().Audits.List(env.ctx(), auditFilter(inst.ID))
	if err != nil {
		t.Fatalf("查询审计失败: %v", err)
	}
	updates := 0
	for _, a := range audits.Items {
		if a.Action == audit.ActionUpdate {
			updates++
		}
	}
	if updates != 1 {
		t.Fatalf("应有且仅有一次更新审计（维护者 A），实际 %d 次（旧副本不应产生记录）", updates)
	}
}

// TestInstrumentUpdateVersionBump 串行保存：连续两次携带正确版本号均可成功并推进版本，
// 确保版本守卫是乐观锁而非串行化阻塞。
func TestInstrumentUpdateVersionBump(t *testing.T) {
	env := newTestEnv(t)
	inst := env.makeInstrument("INS-S2")

	first, err := env.svc.Instrument.Update(env.ctx(), "maint-a", inst.ID, UpdateInstrumentReq{
		Name: "第一改", Model: "", ExpectedVersion: inst.Version,
	})
	if err != nil {
		t.Fatalf("第一次串行保存应成功: %v", err)
	}
	second, err := env.svc.Instrument.Update(env.ctx(), "maint-a", inst.ID, UpdateInstrumentReq{
		Name: "第二改", Model: "", ExpectedVersion: first.Version,
	})
	if err != nil {
		t.Fatalf("第二次串行保存应成功: %v", err)
	}
	if second.Version != first.Version+1 {
		t.Fatalf("版本应连续推进，%d → %d", first.Version, second.Version)
	}

	// 用首次的旧版本再提交必须冲突。
	if _, err := env.svc.Instrument.Update(env.ctx(), "maint-a", inst.ID, UpdateInstrumentReq{
		Name: "回退", Model: "", ExpectedVersion: first.Version,
	}); err == nil {
		t.Fatal("使用已过期的版本号应返回版本冲突")
	}
}
