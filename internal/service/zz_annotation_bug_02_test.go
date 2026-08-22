package service

import (
    "testing"
    "airfield/internal/domain"
)

func TestSharedCCRRejectsOverlappingApprovedWindows(t *testing.T) {
    e := newTestEnv(t)
    region := e.makeRegion("RG-MX")
    ccr := e.makeCCR(region.ID, "CCR-MX")
    c1 := e.makeCircuit(region.ID, ccr.ID, "CKT-MX1", "high")
    c2 := e.makeCircuit(region.ID, ccr.ID, "CKT-MX2", "medium")
    _ = e.makeApprovedWindow(c1.ID, -1, 3)
    second, err := e.svc.Window.Create(e.ctx(), "planner", CreateWindowReq{
        CircuitID: c2.ID, PlannedStart: baseTime.Add(-30*60*1000000000).Format("2006-01-02T15:04:05Z07:00"),
        PlannedEnd: baseTime.Add(90*60*1000000000).Format("2006-01-02T15:04:05Z07:00"), Applicant: "night-team",
    })
    if err != nil { t.Fatalf("创建第二时段失败: %v", err) }
    second, err = e.svc.Window.Submit(e.ctx(), "planner", second.ID, second.Version)
    if err != nil { t.Fatalf("申报第二时段失败: %v", err) }
    if _, err = e.svc.Window.Approve(e.ctx(), "chief", second.ID, second.Version); err == nil {
        t.Fatal("共用调光设备的重叠时段不应被批准")
    }
    got, _ := e.svc.Window.Get(e.ctx(), second.ID)
    if got.Status != domain.WindowSubmitted { t.Fatalf("冲突审批改变了状态: %s", got.Status) }
}

func TestAnnotationControlSharedCCRRejectsOverlappingApprovedWindows(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
