package store

import "testing"

func TestExecutionGate(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	task := startOrder(t, s)
	if _, err := s.Execution(ctx, task.ID, "stale", false); err == nil {
		t.Fatal("stale task accepted")
	}
	job, err := s.Execution(ctx, task.ID, task.UpdatedAt, true)
	check(t, err)
	if job.Spec != orderSpec {
		t.Fatal("wrong version")
	}
	_, err = s.UpdateTaskStatus(ctx, task.ID, "review")
	check(t, err)
	rows, err := s.ListTasks(ctx, task.ProjectID)
	check(t, err)
	if _, err = s.Execution(ctx, task.ID, rows[0].UpdatedAt, true); err == nil {
		t.Fatal("review task accepted")
	}
}
