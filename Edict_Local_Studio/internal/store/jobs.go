package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Job struct {
	Number       int       `json:"number"`
	Goal         string    `json:"goal"`
	Dependencies []int     `json:"dependencies"`
	Attempts     []Attempt `json:"attempts"`
}
type Attempt struct {
	Number  int    `json:"number"`
	Role    string `json:"role"`
	Model   string `json:"model"`
	State   string `json:"state"`
	Started int64  `json:"started"`
	Output  int    `json:"output"`
}
type JobRef struct {
	TaskID  string `json:"taskId"`
	Version int    `json:"version"`
	Number  int    `json:"number"`
}

const leaseSeconds = 180

func (s *Store) Jobs(ctx context.Context, id string, version int) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT j.number,j.goal,j.dependencies,COALESCE(a.attempt,0),COALESCE(a.role,''),COALESCE(a.model,''),COALESCE(a.state,''),COALESCE(a.started,0),COALESCE(a.output,0)
 FROM text_jobs j LEFT JOIN text_attempts a ON a.task_id=j.task_id AND a.version=j.version AND a.job=j.number
 WHERE j.task_id=? AND j.version=? ORDER BY j.number,a.attempt DESC`, id, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []Job{}
	for rows.Next() {
		var j Job
		var a Attempt
		var deps string
		if err = rows.Scan(&j.Number, &j.Goal, &deps, &a.Number, &a.Role, &a.Model, &a.State, &a.Started, &a.Output); err != nil {
			return nil, err
		}
		if len(jobs) == 0 || jobs[len(jobs)-1].Number != j.Number {
			if err = json.Unmarshal([]byte(deps), &j.Dependencies); err != nil {
				return nil, err
			}
			j.Attempts = []Attempt{}
			jobs = append(jobs, j)
		}
		if a.Number != 0 {
			if a.State == "执行中" && a.Started <= time.Now().Unix()-leaseSeconds {
				a.State = "已中断"
			}
			last := &jobs[len(jobs)-1]
			last.Attempts = append(last.Attempts, a)
		}
	}
	return jobs, rows.Err()
}

func jobPlan(ctx context.Context, tx *sql.Tx, id string, version int, finishing bool) (string, error) {
	var state string
	err := tx.QueryRowContext(ctx, `SELECT p.state FROM text_plans p JOIN tasks t ON t.id=p.task_id JOIN projects r ON r.id=t.project_id
 WHERE p.task_id=? AND p.version=? AND p.updated=t.updated_at AND t.status NOT IN ('blocked','done') AND r.archived_at IS NULL
 AND p.version=(SELECT MAX(version) FROM text_plans WHERE task_id=p.task_id)`, id, version).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if state != "批准" && !(finishing && state == "已暂停") {
		return "", errors.New("请检查任务状态并使用当前已批准的计划")
	}
	return state, nil
}

func (s *Store) AddJob(ctx context.Context, id string, version int, goal string, deps []int) error {
	goal = strings.TrimSpace(goal)
	if goal == "" || len([]rune(goal)) > 2000 {
		return errors.New("请填写 1 至 2000 字的子任务目标")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = jobPlan(ctx, tx, id, version, false); err != nil {
		return err
	}
	var next int
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(number),0)+1 FROM text_jobs WHERE task_id=? AND version=?", id, version).Scan(&next); err != nil {
		return err
	}
	slices.Sort(deps)
	deps = slices.Compact(deps)
	for _, n := range deps {
		if n < 1 || n >= next {
			return errors.New("只能依赖本计划的已有子任务")
		}
	}
	if deps == nil {
		deps = []int{}
	}
	raw, err := json.Marshal(deps)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO text_jobs VALUES(?,?,?,?,?)", id, version, next, goal, string(raw)); err != nil {
		return err
	}
	if err = jobEvent(ctx, tx, JobRef{id, version, next}, "创建 · "+goal); err != nil {
		return err
	}
	return tx.Commit()
}

func jobEvent(ctx context.Context, tx *sql.Tx, r JobRef, detail string) error {
	return taskEvent(ctx, tx, r.TaskID, "activity", fmt.Sprintf("计划 v%d · 子任务 #%d · %s", r.Version, r.Number, detail), 0, "", time.Now().UTC().Format(time.RFC3339Nano))
}

// JobPrompt rebuilds the preview from immutable plan inputs. A nonempty preview
// requests a claim, which must match the text that the user actually reviewed.
func (s *Store) JobPrompt(ctx context.Context, r JobRef, role Role, model, preview string) (string, int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	if _, err = jobPlan(ctx, tx, r.TaskID, r.Version, false); err != nil {
		return "", 0, err
	}
	var plan, goal, sub, deps, title, description, spec, design string
	err = tx.QueryRowContext(ctx, `SELECT p.body,p.goal,j.goal,j.dependencies,t.title,t.description,
 COALESCE('v'||v.version||char(10)||v.body,'未绑定'),COALESCE('v'||d.version||char(10)||d.body,'未绑定')
 FROM text_jobs j JOIN text_plans p ON j.task_id=p.task_id AND j.version=p.version JOIN tasks t ON t.id=j.task_id
 LEFT JOIN task_details td ON td.task_id=t.id
 LEFT JOIN documents spec ON spec.id=t.document_id AND spec.project_id=t.project_id
 LEFT JOIN documents design ON design.id=td.design_id AND design.project_id=t.project_id
 LEFT JOIN document_versions v ON v.document_id=spec.id AND v.version=t.document_version AND v.status='confirmed'
 LEFT JOIN document_versions d ON d.document_id=design.id AND d.version=td.design_version AND d.status='confirmed'
 WHERE j.task_id=? AND j.version=? AND j.number=?`, r.TaskID, r.Version, r.Number).Scan(&plan, &goal, &sub, &deps, &title, &description, &spec, &design)
	if err != nil {
		return "", 0, err
	}
	var upstream []int
	if err = json.Unmarshal([]byte(deps), &upstream); err != nil {
		return "", 0, err
	}
	who := role.Department + " / " + role.Name
	parts := []string{"只生成文本建议。不要执行命令或声称已验证。将缺失信息标为 [待决策]。", who, "输入要求：" + role.Inputs, "输出格式：" + role.Outputs, "完成条件：" + role.Done, title, description, "绑定规格：" + spec, "绑定设计：" + design, "目标：" + goal, "审议计划：" + plan, "本次子任务：" + sub}
	for _, n := range upstream {
		var body string
		err = tx.QueryRowContext(ctx, `SELECT o.body FROM text_attempts a JOIN text_outputs o ON a.task_id=o.task_id AND a.version=o.version AND a.output=o.number
 WHERE a.task_id=? AND a.version=? AND a.job=? AND a.state='已完成'`, r.TaskID, r.Version, n).Scan(&body)
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, fmt.Errorf("等待子任务 #%d 的产物", n)
		}
		if err != nil {
			return "", 0, err
		}
		parts = append(parts, fmt.Sprintf("上游 #%d：%s", n, body))
	}
	prompt := strings.Join(parts, "\n")
	if len(prompt) > 256<<10 {
		return "", 0, errors.New("资料超过 256 KiB，请拆分任务")
	}
	if preview == "" {
		return prompt, 0, nil
	}
	if preview != prompt {
		return "", 0, errors.New("内容已变化，请重新预览")
	}
	now := time.Now().Unix()
	if _, err = tx.ExecContext(ctx, "UPDATE text_attempts SET state='已中断' WHERE state='执行中' AND started<=?", now-leaseSeconds); err != nil {
		return "", 0, err
	}
	var count, attempt int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM text_attempts WHERE state='执行中'").Scan(&count); err != nil {
		return "", 0, err
	}
	if count >= 2 {
		return "", 0, errors.New("已有两项文本子任务执行中，请稍后再试")
	}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(attempt),0)+1 FROM text_attempts WHERE task_id=? AND version=? AND job=?", r.TaskID, r.Version, r.Number).Scan(&attempt); err != nil {
		return "", 0, err
	}
	res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO text_attempts VALUES(?,?,?,?,?,?,'执行中',?,NULL)", r.TaskID, r.Version, r.Number, attempt, who, model, now)
	if err != nil {
		return "", 0, err
	}
	if changed, _ := res.RowsAffected(); changed != 1 {
		return "", 0, errors.New("子任务已完成或正在执行")
	}
	if err = jobEvent(ctx, tx, r, fmt.Sprintf("第 %d 次 · %s · %s", attempt, who, model)); err != nil {
		return "", 0, err
	}
	return prompt, attempt, tx.Commit()
}

func (s *Store) FinishJob(ctx context.Context, r JobRef, attempt int, body, state string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var who string
	var started int64
	err = tx.QueryRowContext(ctx, "SELECT role,started FROM text_attempts WHERE task_id=? AND version=? AND job=? AND attempt=? AND state='执行中'", r.TaskID, r.Version, r.Number, attempt).Scan(&who, &started)
	if err != nil {
		return err
	}
	var output any
	_, invalid := jobPlan(ctx, tx, r.TaskID, r.Version, true)
	if invalid != nil || started <= time.Now().Unix()-leaseSeconds {
		state = "已失效"
	} else if question := decisionQuestions(body); state == "已完成" && question != "" {
		if err = blockDecision(ctx, tx, r.TaskID, who, question); err != nil {
			return err
		}
		state = "待决策"
	}
	if state == "已完成" {
		var number int
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(number),0)+1 FROM text_outputs WHERE task_id=? AND version=?", r.TaskID, r.Version).Scan(&number); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO text_outputs VALUES(?,?,?,?,0,?)", r.TaskID, r.Version, number, who, body); err != nil {
			return err
		}
		output = number
	}
	if _, err = tx.ExecContext(ctx, "UPDATE text_attempts SET state=?,output=? WHERE task_id=? AND version=? AND job=? AND attempt=?", state, output, r.TaskID, r.Version, r.Number, attempt); err != nil {
		return err
	}
	if err = jobEvent(ctx, tx, r, fmt.Sprintf("第 %d 次 · %s · %s", attempt, who, state)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if state == "已失效" {
		return errors.New("任务、计划或认领已失效，未登记产物")
	}
	return nil
}
