package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type TextPlan struct {
	Version  int          `json:"version"`
	Updated  string       `json:"updated"`
	Goal     string       `json:"goal"`
	Planner  string       `json:"planner"`
	Body     string       `json:"body"`
	State    string       `json:"state"`
	Reviewer string       `json:"reviewer"`
	Reason   string       `json:"reason"`
	Outputs  []TextOutput `json:"outputs"`
}
type TextOutput struct {
	Role       string `json:"role"`
	Dependency int    `json:"dependency"`
	Body       string `json:"body"`
}
type PlanStep struct {
	Version    int    `json:"version"`
	Goal       string `json:"goal"`
	Stage      string `json:"stage"`
	Role       string `json:"role"`
	Dependency int    `json:"dependency"`
}

func (s *Store) Plans(ctx context.Context, id string) ([]TextPlan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.version,p.updated,p.goal,p.planner,p.body,p.state,p.reviewer,p.reason,COALESCE(o.role,''),COALESCE(o.dependency,0),COALESCE(o.body,'')
 FROM text_plans p LEFT JOIN text_outputs o ON o.task_id=p.task_id AND o.version=p.version WHERE p.task_id=? ORDER BY p.version DESC,o.number`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := []TextPlan{}
	for rows.Next() {
		var p TextPlan
		var o TextOutput
		if err = rows.Scan(&p.Version, &p.Updated, &p.Goal, &p.Planner, &p.Body, &p.State, &p.Reviewer, &p.Reason, &o.Role, &o.Dependency, &o.Body); err != nil {
			return nil, err
		}
		if len(plans) == 0 || plans[len(plans)-1].Version != p.Version {
			p.Outputs = []TextOutput{}
			plans = append(plans, p)
		}
		if o.Role != "" {
			last := &plans[len(plans)-1]
			last.Outputs = append(last.Outputs, o)
		}
	}
	return plans, rows.Err()
}

var ErrDecisionRequired = errors.New("任务已阻塞，请在任务详情核对待决策问题")

func decisionQuestions(body string) string {
	var questions []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimLeft(strings.TrimSpace(line), "-*+ ")
		if q, ok := strings.CutPrefix(line, "[待决策]"); ok {
			if q = strings.Trim(q, " :：*\t"); q != "" {
				questions = append(questions, q)
			}
		}
	}
	return strings.Join(questions, "\n")
}

func blockDecision(ctx context.Context, tx *sql.Tx, id, who, question string) error {
	now := time.Now()
	stamp := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_details(task_id,priority,tags,due,impact,question)
 VALUES(?,'标准','','','',?) ON CONFLICT(task_id) DO UPDATE SET question=excluded.question`, id, question); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET status='blocked',updated_at=? WHERE id=?", stamp, id); err != nil {
		return err
	}
	if err := taskEvent(ctx, tx, id, "blocked", who+" · 待决策\n"+question, 0, "", stamp); err != nil {
		return err
	}
	return recordTaskMilestone(ctx, tx, id, "blocked", now.Format(time.DateOnly), stamp)
}

// PlanAction validates the same task and plan revision before sending and before recording a result.
func (s *Store) PlanAction(ctx context.Context, id, expected string, step PlanStep, result string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var updated, status string
	if err = tx.QueryRowContext(ctx, "SELECT t.updated_at,t.status FROM tasks t JOIN projects p ON t.project_id=p.id WHERE t.id=? AND p.archived_at IS NULL", id).Scan(&updated, &status); err != nil {
		return err
	}
	stale := errors.New("任务或计划已变化，请重新载入")
	if updated != expected || status == "done" || status == "blocked" && step.Stage != "取消" {
		return stale
	}
	var p TextPlan
	err = tx.QueryRowContext(ctx, "SELECT version,updated,planner,state,goal FROM text_plans WHERE task_id=? ORDER BY version DESC LIMIT 1", id).Scan(&p.Version, &p.Updated, &p.Planner, &p.State, &p.Goal)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if step.Stage != "文本建议" && (step.Version != p.Version || step.Stage != "制定计划" && (p.Version == 0 || p.Updated != expected)) {
		return stale
	}
	if strings.TrimSpace(step.Role) == "" {
		return errors.New("请选择角色")
	}
	question := decisionQuestions(result)
	stop := func() error {
		if e := blockDecision(ctx, tx, id, step.Stage+" · "+step.Role, question); e != nil {
			return e
		}
		if e := tx.Commit(); e != nil {
			return e
		}
		return ErrDecisionRequired
	}
	switch step.Stage {
	case "文本建议":
		if question != "" {
			return stop()
		}
		return nil
	case "制定计划":
		if strings.TrimSpace(step.Goal) == "" {
			return errors.New("请填写目标")
		}
		if result == "" {
			return nil
		}
		if question != "" {
			return stop()
		}
		p.Version++
		_, err = tx.ExecContext(ctx, "INSERT INTO text_plans(task_id,version,updated,goal,planner,body,state) VALUES(?,?,?,?,?,?,'待审议')", id, p.Version, expected, step.Goal, step.Role, result)
	case "独立审议":
		if p.State != "待审议" || step.Role == p.Planner || step.Goal != p.Goal {
			return errors.New("请选择独立角色审议最新计划")
		}
		if result == "" {
			return nil
		}
		if question != "" {
			return stop()
		}
		first, reason, _ := strings.Cut(strings.TrimSpace(result), "\n")
		decision := "退回"
		if strings.TrimSpace(first) == "批准" && strings.TrimSpace(reason) != "" {
			decision = "批准"
		} else if strings.TrimSpace(first) != "退回" || strings.TrimSpace(reason) == "" {
			reason = "审议格式无效，无法确认批准。\n" + result
		}
		_, err = tx.ExecContext(ctx, "UPDATE text_plans SET state=?,reviewer=?,reason=? WHERE task_id=? AND version=?", decision, step.Role, reason, id, p.Version)
	case "按计划建议":
		if p.State != "批准" || p.Goal != step.Goal || step.Dependency < 0 {
			return errors.New("计划未获批准或已停止")
		}
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM text_outputs WHERE task_id=? AND version=?", id, p.Version).Scan(&count); err != nil {
			return err
		}
		if step.Dependency > count {
			return errors.New("依赖产物尚未就绪")
		}
		if result == "" {
			return nil
		}
		if question != "" {
			return stop()
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO text_outputs VALUES(?,?,?,?,?,?)", id, p.Version, count+1, step.Role, step.Dependency, result)
	case "暂停", "恢复", "取消":
		next := map[string]string{"暂停": "已暂停", "恢复": "批准", "取消": "已取消"}[step.Stage]
		if !(step.Stage == "暂停" && p.State == "批准" || step.Stage == "恢复" && p.State == "已暂停" || step.Stage == "取消" && (p.State == "待审议" || p.State == "批准" || p.State == "已暂停")) {
			return stale
		}
		_, err = tx.ExecContext(ctx, "UPDATE text_plans SET state=? WHERE task_id=? AND version=?", next, id, p.Version)
	default:
		return errors.New("不支持该计划操作")
	}
	if err != nil {
		return err
	}
	if err = taskEvent(ctx, tx, id, "activity", fmt.Sprintf("文本计划 v%d · %s · %s", p.Version, step.Stage, step.Role), 0, "", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}
