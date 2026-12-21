package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

func (s *Store) FlowLinks(ctx context.Context, project, scenario string) (string, error) {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT links FROM flow_links WHERE project_id=? AND scenario=?", project, scenario).Scan(&data)
	if !errors.Is(err, sql.ErrNoRows) {
		return data, err
	}
	// Older scenarios and imported copies can have a different folder order.
	var key []string
	if json.Unmarshal([]byte(scenario), &key) != nil || len(key) < 3 {
		return "", nil
	}
	slices.Sort(key[1:])
	rows, err := s.db.QueryContext(ctx, "SELECT scenario, links FROM flow_links WHERE project_id=?", project)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var raw, value string
		if err := rows.Scan(&raw, &value); err != nil {
			return "", err
		}
		var old []string
		if json.Unmarshal([]byte(raw), &old) != nil || len(old) != len(key) || old[0] != key[0] {
			continue
		}
		slices.Sort(old[1:])
		if slices.Equal(old, key) {
			if found && data != value {
				return "", errors.New("同一目录组合存在多份不同的历史标注，请核对原选择顺序")
			}
			data, found = value, true
		}
	}
	return data, rows.Err()
}
func (s *Store) SaveFlowLinks(ctx context.Context, project, scenario, data string) error {
	var keys []string
	var links []struct{ From, To, Note string }
	if json.Unmarshal([]byte(scenario), &keys) != nil || len(keys) < 2 || json.Unmarshal([]byte(data), &links) != nil {
		return errors.New("连线数据无效")
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO flow_links(project_id,scenario,links) VALUES(?,?,?) ON CONFLICT(project_id,scenario) DO UPDATE SET links=excluded.links", project, scenario, data)
	return err
}

type FlowHistory struct {
	ProjectID string `json:"projectId"`
	Entry     string `json:"entry"`
	Scope     string `json:"scope"`
	Summary   string `json:"summary"`
	CreatedAt string `json:"createdAt"`
}

func (s *Store) SaveFlow(ctx context.Context, h FlowHistory) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO flow_history(project_id,entry,scope,summary,created_at) VALUES(?,?,?,?,?)", h.ProjectID, h.Entry, h.Scope, h.Summary, h.CreatedAt)
	return err
}

func (s *Store) ListFlowHistory(ctx context.Context, projectID string) ([]FlowHistory, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT entry,scope,summary,created_at FROM flow_history WHERE project_id=? ORDER BY id DESC LIMIT 50", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []FlowHistory{}
	for rows.Next() {
		h := FlowHistory{ProjectID: projectID}
		if err = rows.Scan(&h.Entry, &h.Scope, &h.Summary, &h.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, h)
	}
	return result, rows.Err()
}
