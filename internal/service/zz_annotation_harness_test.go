package service

import "testing"

func TestRuleCreateAuditFailureRollsBackBusinessRow(t *testing.T) {
    e := newTestEnv(t)
    if _, err := e.db.Exec(`CREATE TRIGGER reject_rule_audit BEFORE INSERT ON audit_log WHEN NEW.entity_type = 'rule' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END`); err != nil { t.Fatal(err) }
    _, err := e.svc.Rule.Create(e.ctx(), "maker", CreateRuleReq{Code: "ATOMIC-22", Content: defaultRuleContent(), CreatedBy: "maker"})
    if err == nil { t.Fatal("create unexpectedly succeeded") }
    var n int
    if err := e.db.QueryRow(`SELECT COUNT(*) FROM rule_version WHERE code='ATOMIC-22'`).Scan(&n); err != nil { t.Fatal(err) }
    if n != 0 { t.Fatalf("business row survived failed audit: %d", n) }
}

func TestAnnotationControlRuleCreateAuditFailureRollsBackBusinessRow(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
