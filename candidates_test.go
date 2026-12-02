package pleworkflows

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	engine "github.com/zhhrozhh/rivet-engine"
)

func TestDispatchRetainsCheaperVerifiedPublication(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "chosen.json")
	base := engine.ToolLoop{Catalog: []engine.Tool{{Name: "shell", Schema: json.RawMessage(`{"type":"object"}`)}}, Execute: func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		var req struct{ Command string }
		if err := json.Unmarshal(args, &req); err != nil {
			return nil, err
		}
		b, err := exec.CommandContext(ctx, "sh", "-c", req.Command).CombinedOutput()
		code := 0
		if err != nil {
			code = 1
		}
		return json.Marshal(map[string]interface{}{"exit_code": code, "output": string(b)})
	}}
	type row = map[string]interface{}
	var tasks []row
	for i, id := range []string{"original", "challenger"} {
		deps := []string{}
		milestone := "baseline"
		if i == 1 {
			deps = []string{"original"}
			milestone = "refinement"
		}
		tasks = append(tasks, row{"id": id, "worker": "general", "milestone": milestone, "depends_on": deps, "exclusive_locks": []string{"publication"},
			"outputs": []row{{"id": id, "path": filepath.Join(dir, "tasks", id, "value.json"), "delivers": []string{target}}},
			"checks":  []row{{"output": id}}, "auto_verification_scripts": []row{}, "acceptance_checks": []row{{"index": "0", "manual": "read price", "scripts": []string{}}},
			"candidate_policy": row{"files": []row{{"target": target, "output": id}}, "metrics": []row{{"name": "price", "unit": "USD", "role": "minimize", "output": id, "pointer": "/price"}}}})
	}
	plan, _ := json.Marshal(row{"tasks": tasks})
	intake, _ := json.Marshal(row{"deliverables": []row{{"target": target}}})
	session := func(_ context.Context, name string) (engine.Step, error) {
		phase, id, _ := strings.Cut(name, "-")
		value := 100
		if id == "challenger" {
			value = 105
		}
		dest := filepath.Join(dir, "tasks", id, "value.json")
		calls := 0
		return func(_ context.Context, prompt string, _ []engine.Tool, _ []engine.Result) (engine.ModelStep, error) {
			if strings.HasPrefix(prompt, "Classify this assignment") {
				return engine.ModelStep{Text: `{"task_tags":["cost","comparison","selection","verification","publication"],"read_tags":[]}`}, nil
			}
			calls++
			call := func(tool string, args row) engine.ModelStep {
				b, _ := json.Marshal(args)
				return engine.ModelStep{Calls: []engine.Invocation{{Name: tool, Args: b}}}
			}
			if phase == "verify" {
				if calls == 1 {
					if !strings.Contains(prompt, "Measured values:") {
						return engine.ModelStep{}, fmt.Errorf("missing metric context")
					}
					return call("run_check", row{"index": 0, "command": "test -s " + quote(dest)}), nil
				}
				return engine.ModelStep{Text: `{"passed":true,"evidence":"price checked"}`}, nil
			}
			switch calls {
			case 1:
				return call("shell", row{"command": fmt.Sprintf("echo '{\"price\":%d}' > %s", value, quote(dest))}), nil
			case 2:
				return call("workflow_finish", row{"summary": "saved"}), nil
			default:
				return engine.ModelStep{Text: "saved"}, nil
			}
		}, nil
	}
	report, err := Dispatch(context.Background(), plan, intake, engine.Task{}, dir, &base, session, 2)
	b, e := os.ReadFile(target)
	if err != nil || e != nil || strings.TrimSpace(string(b)) != `{"price":100}` || !strings.Contains(report, "retained incumbent") {
		t.Fatalf("%s %v %v %s", report, err, e, b)
	}
}
