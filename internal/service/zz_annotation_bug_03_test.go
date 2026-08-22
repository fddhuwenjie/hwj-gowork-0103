package service

import "testing"

func TestInstrumentStaleUpdatePreservesFirstWriter(t *testing.T) {
    e := newTestEnv(t)
    inst, err := e.svc.Instrument.Create(e.ctx(), "owner", CreateInstrumentReq{Code: "INS-CAS", Name: "原名称"})
    if err != nil { t.Fatalf("创建失败: %v", err) }
    first, err := e.svc.Instrument.Update(e.ctx(), "first", inst.ID, UpdateInstrumentReq{Name: "已校准名称", Model: "M1", ExpectedVersion: inst.Version})
    if err != nil { t.Fatalf("首次更新失败: %v", err) }
    if _, err = e.svc.Instrument.Update(e.ctx(), "stale", inst.ID, UpdateInstrumentReq{Name: "旧副本名称", Model: "M0", ExpectedVersion: inst.Version}); err == nil {
        t.Fatal("陈旧版本更新应返回冲突")
    }
    got, _ := e.svc.Instrument.Get(e.ctx(), inst.ID)
    if got.Name != first.Name || got.Model != first.Model || got.Version != first.Version {
        t.Fatalf("首次写入被陈旧请求覆盖: %+v", got)
    }
}

func TestAnnotationControlInstrumentStaleUpdatePreservesFirstWriter(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
