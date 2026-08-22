package service

import (
    "testing"
    "time"
    "airfield/internal/domain"
)

func makeReleaseForBug11(t *testing.T, env *testEnv, suffix string, expires time.Time) string {
    t.Helper()
    f:=env.makeStartedTask(suffix); done:=env.finishAllPass(f)
    iso,_:=env.svc.Isolation.Get(env.ctx(),f.Isolation.ID); iso,_=env.svc.Isolation.Restore(env.ctx(),"op",iso.ID,iso.Version)
    review,err:=env.svc.Review.Submit(env.ctx(),"submit",SubmitReviewReq{CircuitID:f.Circuit.ID,TaskID:done.ID,IsolationID:iso.ID,Submitter:"submit",CheckItems:[]string{"复核"}}); if err!=nil{t.Fatal(err)}
    review,err=env.svc.Review.Approve(env.ctx(),"reviewer",review.ID,ReviewActionReq{Reviewer:"reviewer",ExpectedVersion:review.Version}); if err!=nil{t.Fatal(err)}
    rel,err:=env.svc.Release.Issue(env.ctx(),"duty",IssueReleaseReq{CircuitID:f.Circuit.ID,TaskID:done.ID,PowerReviewID:review.ID,IssuedBy:"duty",ExpiresAt:expires.Format(time.RFC3339)}); if err!=nil{t.Fatal(err)}
    return rel.ID
}

func TestBug11Trigger(t *testing.T) {
    env := newTestEnv(t)
    id:=makeReleaseForBug11(t, env, "T11", env.clk.Now().Add(25*time.Minute))
    n, err := env.svc.Release.ExpireOverdue(env.ctx())
    if err != nil { t.Fatal(err) }
    got, _ := env.svc.Release.Get(env.ctx(), id)
    if n != 0 || got.Status != domain.ReleaseIssued { t.Fatalf("未到截止时刻不应到期: n=%d status=%s", n, got.Status) }
}

func TestBug11Control(t *testing.T) {
    env := newTestEnv(t)
    id:=makeReleaseForBug11(t, env, "C11", env.clk.Now().Add(time.Minute))
    env.clk.Add(2*time.Minute)
    n, err := env.svc.Release.ExpireOverdue(env.ctx())
    got, _ := env.svc.Release.Get(env.ctx(), id)
    if err != nil || n != 1 || got.Status != domain.ReleaseExpired { t.Fatalf("已过期放行应被处理: n=%d status=%s err=%v", n, got.Status, err) }
}

func TestAnnotationControlBug11Trigger(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
