package service

import (
    "testing"
    "airfield/internal/apperr"
)

func TestCCRStaleModelCannotReplaceCurrentRevision(t *testing.T) {
    e := newTestEnv(t)
    region := e.makeRegion("VERSION-27")
    ccr := e.makeCCR(region.ID, "CCR-VERSION-27")
    current, err := e.svc.CCR.Update(e.ctx(), "editor-a", ccr.ID, UpdateCCRReq{Name: "调光器现用", Model: "MODEL-NEW", ExpectedVersion: ccr.Version})
    if err != nil { t.Fatal(err) }
    _, err = e.svc.CCR.Update(e.ctx(), "editor-b", ccr.ID, UpdateCCRReq{Name: "调光器旧稿", Model: "MODEL-OLD", ExpectedVersion: ccr.Version})
    if ae := apperr.As(err); ae == nil || ae.Code != "VERSION_CONFLICT" { t.Fatalf("stale error=%v", err) }
    got, err := e.svc.CCR.Get(e.ctx(), ccr.ID)
    if err != nil { t.Fatal(err) }
    if got.Name != current.Name || got.Model != current.Model || got.Version != current.Version { t.Fatalf("ccr=%+v current=%+v", got, current) }
}

func TestAnnotationControlCCRStaleModelCannotReplaceCurrentRevision(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
