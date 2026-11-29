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
	"time"

	engine "github.com/zhhrozhh/rivet-engine"
	"github.com/zhhrozhh/rivet-engine/claudecli"
)

// Only synthetic integers are sent to the optional live local provider.
func TestSyntheticDispatch(t *testing.T) {
	dir := t.TempDir()
	type row = map[string]interface{}
	var tasks []row
	for i, id := range []string{"a", "b", "sum"} {
		deps := []string{}
		goal := fmt.Sprintf("Write just the integer %d to the output.", i+1)
		expected := i + 1
		if id == "sum" {
			deps = []string{"a", "b"}
			goal = "Read the two verified input files and write their sum as an integer."
		}
		dest := filepath.Join(dir, "tasks", id, "answer.txt")
		tasks = append(tasks, row{"id": id, "worker": "general", "goal": goal, "inputs": deps, "depends_on": deps,
			"outputs": []row{{"id": id, "path": dest, "contract": "one integer"}}, "checks": []row{{"output": id, "method": "Read and compare integer", "pass_condition": fmt.Sprintf("equals %d", expected)}}})
	}
	plan, _ := json.Marshal(row{"tasks": tasks})
	shell := func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		var r struct{ Command string }
		if err := json.Unmarshal(args, &r); err != nil {
			return nil, err
		}
		if name != "exec" && name != "shell" {
			return nil, fmt.Errorf("unexpected tool %s", name)
		}
		data, err := exec.CommandContext(ctx, "sh", "-c", r.Command).CombinedOutput()
		code := 0
		if err != nil {
			code = 1
		}
		return json.Marshal(row{"output": string(data), "exit_code": code})
	}
	base := &engine.ToolLoop{Execute: shell, Catalog: []engine.Tool{{Name: "shell", Description: "Execute a shell command", Schema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)}}}
	live := os.Getenv("RIVET_TEST_LIVE_CLAUDE") == "1"
	sessions := make(chan string, 6)
	newModel := func(ctx context.Context, name string) (engine.Step, error) {
		sessions <- name
		if live {
			client := claudecli.Client{Directory: dir, Model: "haiku"}
			return client.Step, nil
		}
		phase, id, _ := strings.Cut(name, "-")
		dest := filepath.Join(dir, "tasks", id, "answer.txt")
		calls := 0
		return func(_ context.Context, prompt string, _ []engine.Tool, _ []engine.Result) (engine.ModelStep, error) {
			calls++
			call := func(name string, args row) engine.ModelStep {
				b, _ := json.Marshal(args)
				return engine.ModelStep{Calls: []engine.Invocation{{Name: name, Args: b}}}
			}
			if phase == "verify" {
				if calls == 1 {
					return call("run_check", row{"index": 0, "command": "test \"$(cat " + dest + ")\" = " + map[string]string{"a": "1", "b": "2", "sum": "3"}[id]}), nil
				}
				return engine.ModelStep{Text: `{"passed":true,"evidence":"file matched expected integer"}`}, nil
			}
			switch calls {
			case 1:
				cmd := "echo " + map[string]string{"a": "1", "b": "2"}[id] + " > " + dest
				if id == "sum" {
					a := filepath.Join(dir, "tasks/a/answer.txt")
					b := filepath.Join(dir, "tasks/b/answer.txt")
					if !strings.Contains(prompt, a) || !strings.Contains(prompt, b) {
						return engine.ModelStep{}, fmt.Errorf("missing input paths")
					}
					cmd = "echo $(( $(cat " + a + ") + $(cat " + b + ") )) > " + dest
				}
				return call("shell", row{"command": cmd}), nil
			case 2:
				return call("workflow_finish", row{"summary": "saved"}), nil
			default:
				return engine.ModelStep{Text: "saved"}, nil
			}
		}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	report, err := Dispatch(ctx, plan, json.RawMessage(`{"constraints":[]}`), engine.Task{Instruction: "Synthetic addition only."}, dir, base, newModel, 2)
	if err != nil {
		t.Fatal(report, err)
	}
	if len(sessions) != 6 {
		t.Fatalf("session count %d", len(sessions))
	}
	data, err := os.ReadFile(filepath.Join(dir, "tasks/sum/answer.txt"))
	if err != nil || strings.TrimSpace(string(data)) != "3" {
		t.Fatal(string(data), err)
	}
	t.Log(report)
}

func TestVerifierCannotReleaseWithoutPassingReceipt(t *testing.T) {
	for _, mode := range []string{"omitted", "failed"} {
		t.Run(mode, func(t *testing.T) {
			n := 0
			l := engine.ToolLoop{Model: func(context.Context, string, []engine.Tool, []engine.Result) (engine.ModelStep, error) {
				n++
				if mode == "failed" && n == 1 {
					return engine.ModelStep{Calls: []engine.Invocation{{Name: "run_check", Args: json.RawMessage(`{"index":0,"command":"false"}`)}}}, nil
				}
				return engine.ModelStep{Text: `{"passed":true,"evidence":"claimed success"}`}, nil
			}, Execute: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{"exit_code":1}`), nil
			}}
			if _, err := verifyChecks(context.Background(), &l, "test", 1); err == nil {
				t.Fatal("accepted unverifiable result")
			}
		})
	}
}
