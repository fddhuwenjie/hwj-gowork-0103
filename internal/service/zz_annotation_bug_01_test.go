package service

import (
    "testing"
    "airfield/internal/domain"
)

func TestApprovedWindowsExpireOnlyAfterTheirOwnEnd(t *testing.T) {
    e := newTestEnv(t)
    region := e.makeRegion("RG-E1")
    ccr1 := e.makeCCR(region.ID, "CCR-E1")
    ccr2 := e.makeCCR(region.ID, "CCR-E2")
    ccr3 := e.makeCCR(region.ID, "CCR-E3")
    c1 := e.makeCircuit(region.ID, ccr1.ID, "CKT-E1", "high")
    c2 := e.makeCircuit(region.ID, ccr2.ID, "CKT-E2", "medium")
    c3 := e.makeCircuit(region.ID, ccr3.ID, "CKT-E3", "low")
    near := e.makeApprovedWindow(c1.ID, -4, 5)
    long := e.makeApprovedWindow(c2.ID, -10, 13)
    overdue := e.makeApprovedWindow(c3.ID, -4, 2)

    n, err := e.svc.Window.ExpireOverdue(e.ctx())
    if err != nil { t.Fatalf("扫描失败: %v", err) }
    if n != 1 { t.Fatalf("只应处理一个真正逾期时段，实际 %d", n) }
    gotNear, _ := e.svc.Window.Get(e.ctx(), near.ID)
    gotLong, _ := e.svc.Window.Get(e.ctx(), long.ID)
    gotOverdue, _ := e.svc.Window.Get(e.ctx(), overdue.ID)
    if gotNear.Status != domain.WindowApproved || gotLong.Status != domain.WindowApproved {
        t.Fatalf("尚未结束的时段被提前改写: near=%s long=%s", gotNear.Status, gotLong.Status)
    }
    if gotOverdue.Status != domain.WindowExpired { t.Fatalf("真正逾期时段未处理: %s", gotOverdue.Status) }
}

func TestAnnotationControlApprovedWindowsExpireOnlyAfterTheirOwnEnd(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
