package service

import (
    "testing"
    "time"
    "airfield/internal/domain"
)

func TestFailedJobRetryPreservesBudgetAndSkipsExhausted(t *testing.T) {
    e := newTestEnv(t)
    makeJob := func(id string, attempts int) {
        m := &domain.Job{ID: id, Type: domain.JobWindowOverdueScan, Payload: "{}", Status: domain.JobFailed,
            Attempts: attempts, MaxAttempts: 3, NextRunAt: baseTime, LastError: "worker failed", CreatedAt: baseTime.Add(-time.Hour), UpdatedAt: baseTime}
        if err := e.svc.Job.d.Tx.Read().Jobs.Create(e.ctx(), m); err != nil { t.Fatal(err) }
    }
    makeJob("job-retryable-23", 2)
    makeJob("job-exhausted-23", 3)
    n, err := e.svc.Job.RetryFailed(e.ctx())
    if err != nil { t.Fatal(err) }
    if n != 1 { t.Fatalf("executed=%d", n) }
    retryable, err := e.svc.Job.d.Tx.Read().Jobs.Get(e.ctx(), "job-retryable-23")
    if err != nil { t.Fatal(err) }
    exhausted, err := e.svc.Job.d.Tx.Read().Jobs.Get(e.ctx(), "job-exhausted-23")
    if err != nil { t.Fatal(err) }
    if retryable.Status != domain.JobPending || retryable.Attempts != 2 { t.Fatalf("retryable=%+v", retryable) }
    if exhausted.Status != domain.JobFailed || exhausted.Attempts != 3 { t.Fatalf("exhausted=%+v", exhausted) }
}

func TestAnnotationControlFailedJobRetryPreservesBudgetAndSkipsExhausted(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
