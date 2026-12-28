package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

type workArea struct {
	folder   store.Folder
	key      string
	readOnly bool
	failed   bool
	tree     *sourceTree
	sent     map[string]string
}

func selectAreas(folders []store.Folder, writable, readOnly []string, testOnly bool) ([]workArea, error) {
	if len(writable) == 0 && (!testOnly || len(readOnly) == 0) {
		return nil, errors.New("请选择测试目录或允许编码的目录")
	}
	available := map[string]store.Folder{}
	for _, f := range folders {
		available[fmt.Sprintf("%s:%d", f.ID, f.Revision)] = f
	}
	var areas []workArea
	for i, k := range slices.Concat(writable, readOnly) {
		f, ok := available[k]
		if !ok {
			return nil, errors.New("目录已变更或重复，请重新选择")
		}
		delete(available, k)
		areas = append(areas, workArea{folder: f, key: fmt.Sprintf("w%d", i+1), readOnly: testOnly || i >= len(writable)})
	}
	return areas, nil
}

const contextBudget = 512 << 10

var codeWord = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9_]{2,}`)

func rankedFiles(files map[string]string, query string) []string {
	query = strings.ToLower(query)
	words := codeWord.FindAllString(query, 64)
	scores := map[string]int{}
	names := make([]string, 0, len(files))
	for name, body := range files {
		names = append(names, name)
		file := strings.ToLower(name)
		score := 0
		if strings.Contains(query, file) {
			score += 1000
		} else if strings.Contains(query, path.Base(file)) {
			score += 500
		}
		if file == "go.mod" {
			score += 5
		}
		if strings.HasSuffix(file, "_test.go") {
			score++
		}
		for _, word := range words {
			if strings.Contains(file, word) {
				score += 5
			}
		}
		for _, word := range codeWord.FindAllString(body, 512) {
			if slices.Contains(words, strings.ToLower(word)) {
				score += 2
				break
			}
		}
		scores[name] = score
	}
	slices.SortFunc(names, func(a, b string) int {
		if n := cmp.Compare(scores[b], scores[a]); n != 0 {
			return n
		}
		return cmp.Compare(a, b)
	})
	return names
}

// Keep the local test snapshot separate from the subset visible to the model.
func codingPayload(job store.ExecutionInput, goal, failure string, areas []workArea) (string, error) {
	type workspace struct {
		ID, Name, Role string
		ReadOnly       bool
		Files          map[string]string
	}
	input := struct {
		Title, Description, Spec, Design, Goal, Failure string
		Workspaces                                      []workspace
	}{job.Title, job.Description, job.Spec, job.Design, goal, failure, nil}
	query := strings.Join([]string{failure, goal, job.Title, job.Description, job.Spec, job.Design}, " ")
	queues := make([][]string, len(areas))
	for i, a := range areas {
		areas[i].sent = map[string]string{}
		input.Workspaces = append(input.Workspaces, workspace{a.key, a.folder.Name, a.folder.Role, a.readOnly || failure != "" && !a.failed, areas[i].sent})
		queues[i] = rankedFiles(a.tree.files, query)
	}
	base, err := json.Marshal(input)
	if err != nil || len(base) > contextBudget {
		return "", errors.New("任务和文档超过 512 KiB，请精简")
	}
	left := contextBudget - len(base)
	for added := true; added; {
		added = false
		for i, a := range areas {
			for len(queues[i]) > 0 {
				name := queues[i][0]
				queues[i] = queues[i][1:]
				body := a.tree.files[name]
				if len(body) > left {
					continue
				}
				pair, _ := json.Marshal(map[string]string{name: body})
				cost := len(pair) - 2
				if len(a.sent) > 0 {
					cost++
				}
				if cost > left {
					continue
				}
				a.sent[name] = body
				left -= cost
				added = true
				break
			}
		}
	}
	for _, a := range areas {
		if len(a.tree.files) > 0 && len(a.sent) == 0 {
			return "", fmt.Errorf("%s 没有可放入上下文的完整文件，请缩小范围", a.folder.Name)
		}
	}
	payload, err := json.Marshal(input)
	if err != nil || len(payload) > contextBudget {
		return "", errors.New("编码请求超过 512 KiB")
	}
	return string(payload), nil
}

func preparePlan(areas []workArea, plan codePlan, repair bool) ([]map[string]string, error) {
	if len(plan.Edits) == 0 {
		return nil, errors.New("未修改文件：" + plan.Summary)
	}
	if len(plan.Edits) > 40 {
		return nil, errors.New("单次修改超过 40 项")
	}
	groups := make([][]codeEdit, len(areas))
	for _, edit := range plan.Edits {
		i := slices.IndexFunc(areas, func(a workArea) bool { return a.key == edit.Workspace })
		if i < 0 || areas[i].readOnly || repair && !areas[i].failed {
			return nil, errors.New("拒绝写入未知或只读工作区")
		}
		if repair && (!strings.HasSuffix(edit.Path, ".go") || strings.HasSuffix(strings.ToLower(edit.Path), "_test.go")) {
			return nil, errors.New("自动修复只允许修改失败目录的 Go 实现，不能修改测试用例")
		}
		groups[i] = append(groups[i], edit)
	}
	changes := make([]map[string]string, len(areas))
	count := 0
	for i, a := range areas {
		view := *a.tree
		view.files = a.sent
		pending, err := view.prepare(groups[i])
		if err != nil {
			return nil, fmt.Errorf("%s：%w", a.folder.Name, err)
		}
		for name, body := range pending {
			if a.tree.files[name] == body {
				delete(pending, name)
			}
		}
		changes[i] = pending
		count += len(pending)
	}
	if count == 0 {
		return nil, errors.New("方案没有实际改动")
	}
	return changes, nil
}
