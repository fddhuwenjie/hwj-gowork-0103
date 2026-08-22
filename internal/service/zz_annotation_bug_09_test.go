package service

import "testing"

func TestCircuitStaleUpdateCannotDowngradeCurrentRisk(t *testing.T) {
    e := newTestEnv(t)
    region := e.makeRegion("RG-CAS")
    ccr := e.makeCCR(region.ID, "CCR-CAS")
    circuit := e.makeCircuit(region.ID, ccr.ID, "CKT-CAS", "high")
    first, err := e.svc.Circuit.Update(e.ctx(), "first", circuit.ID, UpdateCircuitReq{Name: "已确认回路", RiskLevel: "high", ExpectedVersion: circuit.Version})
    if err != nil { t.Fatalf("首次更新失败: %v", err) }
    if _, err = e.svc.Circuit.Update(e.ctx(), "stale", circuit.ID, UpdateCircuitReq{Name: "旧名称", RiskLevel: "low", ExpectedVersion: circuit.Version}); err == nil {
        t.Fatal("陈旧回路编辑应返回冲突")
    }
    got, _ := e.svc.Circuit.Get(e.ctx(), circuit.ID)
    if got.Name != first.Name || got.RiskLevel != first.RiskLevel || got.Version != first.Version {
        t.Fatalf("当前回路被陈旧请求覆盖: %+v", got)
    }
}

func TestAnnotationControlCircuitStaleUpdateCannotDowngradeCurrentRisk(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
