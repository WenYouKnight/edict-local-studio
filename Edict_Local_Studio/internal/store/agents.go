package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

func (s *Store) RecordApproval(ctx context.Context, purpose, scope string, allowed bool) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO approval_history(purpose,scope,allowed,created_at) VALUES(?,?,?,?)", purpose, scope, allowed, time.Now().Format(time.RFC3339))
	return err
}

func (s *Store) Approvals(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT created_at,purpose,scope,allowed FROM approval_history ORDER BY id DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []string{}
	for rows.Next() {
		var at, purpose, scope string
		var allowed bool
		if err = rows.Scan(&at, &purpose, &scope, &allowed); err != nil {
			return nil, err
		}
		decision := "拒绝"
		if allowed {
			decision = "允许一次"
		}
		result = append(result, at+" · "+purpose+" · "+decision+" · "+scope)
	}
	return result, rows.Err()
}

type Role struct {
	Name       string `json:"name"`
	Department string `json:"department"`
	Inputs     string `json:"inputs"`
	Outputs    string `json:"outputs"`
	Done       string `json:"done"`
}

func (s *Store) Roles(ctx context.Context) ([]Role, error) {
	roles := []Role{
		{"产品经理", "内容与文档", "目标、用户和约束", "Markdown PRD，含用户故事、范围、预期行为、优先级、验收标准和待决策", "未确认的假设逐条列为待决策"},
		{"架构师", "工程", "已确认规格和技术约束", "技术设计、接口、迁移和风险", "逐项追溯至规格"},
		{"UI 设计", "内容与文档", "用户流程和设计约束", "页面结构、组件和交互状态", "覆盖空态、异常和正常路径"},
		{"开发", "工程", "已确认规格及必要设计", "按验收标准拆解独立任务和实现建议", "列出依赖、影响范围和不确定项"},
		{"测试", "质量审核", "规格、设计和验收标准", "验证步骤和预期结果", "覆盖边界，禁止声称实际执行"},
		{"代码审查", "质量审核", "规格、设计和用户提供的差异", "逐项审查意见、风险和证据", "区分事实与待核实项"},
	}
	rows, err := s.db.QueryContext(ctx, "SELECT name,department,inputs,outputs,done FROM agent_roles ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Role
		if err = rows.Scan(&r.Name, &r.Department, &r.Inputs, &r.Outputs, &r.Done); err != nil {
			return nil, err
		}
		i := 0
		for i < len(roles) && roles[i].Name != r.Name {
			i++
		}
		if i == len(roles) {
			roles = append(roles, r)
		} else {
			roles[i] = r
		}
	}
	return roles, rows.Err()
}

func (s *Store) SaveRole(ctx context.Context, r Role) error {
	r.Name = strings.TrimSpace(r.Name)
	r.Department = strings.TrimSpace(r.Department)
	if err := validateOwner(r.Department, r.Name); err != nil {
		return err
	}
	if strings.TrimSpace(r.Inputs) == "" || strings.TrimSpace(r.Outputs) == "" || strings.TrimSpace(r.Done) == "" {
		return errors.New("请补齐输入、输出和完成条件")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_roles VALUES(?,?,?,?,?) ON CONFLICT(name) DO UPDATE SET department=excluded.department,inputs=excluded.inputs,outputs=excluded.outputs,done=excluded.done`, r.Name, r.Department, r.Inputs, r.Outputs, r.Done)
	return err
}

func (s *Store) Activity(ctx context.Context, id, expected, detail string) error {
	if id == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var updated string
	if err = tx.QueryRowContext(ctx, "SELECT updated_at FROM tasks WHERE id=?", id).Scan(&updated); err != nil {
		return err
	}
	if expected != updated {
		return errors.New("任务已变更，请重新加载")
	}
	kind := "activity"
	if strings.HasPrefix(detail, "[自动测试通过] ") {
		kind, detail = "test_result_pass", strings.TrimPrefix(detail, "[自动测试通过] ")
	} else if strings.HasPrefix(detail, "[自动测试失败] ") {
		kind, detail = "test_result_fail", strings.TrimPrefix(detail, "[自动测试失败] ")
	} else if strings.HasPrefix(detail, "[自动测试部分通过] ") {
		kind, detail = "test_result_partial", strings.TrimPrefix(detail, "[自动测试部分通过] ")
	} else if strings.HasPrefix(detail, "[自动测试未执行] ") {
		kind, detail = "test_result_not_run", strings.TrimPrefix(detail, "[自动测试未执行] ")
	}
	if err = taskEvent(ctx, tx, id, kind, detail, 0, "", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}
