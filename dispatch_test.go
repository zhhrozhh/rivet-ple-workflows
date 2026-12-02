package pleworkflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/zhhrozhh/rivet-engine/dispatch"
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
	var tasks, acceptance []row
	for i, id := range []string{"a", "b", "sum"} {
		deps := []string{}
		goal := fmt.Sprintf("Write just the integer %d to the output.", i+1)
		expected := i + 1
		if id == "sum" {
			deps = []string{"a", "b"}
			goal = "Read the two verified input files and write their sum as an integer."
		}
		dest := filepath.Join(dir, "tasks", id, "answer.txt")
		scriptDir := filepath.Join(dir, "acceptance", id)
		if err := os.MkdirAll(scriptDir, 0755); err != nil {
			t.Fatal(err)
		}
		scriptPath := filepath.Join(scriptDir, "check.py")
		source := fmt.Sprintf("def check(outputs):\n    return [] if int(outputs[%q].read_text()) == %d else ['wrong integer']\ndef make_fixture(outputs, valid):\n    outputs[%q].write_text(str(%d if valid else -1))\n    return 'wrong integer'\n", id, expected, id, expected)
		if err := os.WriteFile(scriptPath, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		acceptance = append(acceptance, row{"id": id, "checks": []row{{"index": "0", "manual": "inspect the stored integer", "scripts": []string{scriptPath}}}})
		tasks = append(tasks, row{"id": id, "worker": "general", "goal": goal, "inputs": deps, "depends_on": deps,
			"outputs": []row{{"id": id, "path": dest, "contract": "one integer"}}, "checks": []row{{"output": id, "method": "Read and compare integer", "pass_condition": fmt.Sprintf("equals %d", expected)}}})
	}
	plan, _ := json.Marshal(row{"tasks": tasks})
	shell := func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		if name == "read_json" {
			var a struct{ Path string }
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, err
			}
			return os.ReadFile(a.Path)
		}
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
	if err := os.WriteFile(filepath.Join(dir, "final_task_plan.json"), plan, 0644); err != nil {
		t.Fatal(err)
	}
	intake := `{"task_summary":"Sum","objectives":[],"constraints":[],"deliverables":[],"open_issues":[],"task_plan":[],"notes":[],"file_catalog":{"files":[]}}`
	if err := os.WriteFile(filepath.Join(dir, "intake.json"), []byte(intake), 0644); err != nil {
		t.Fatal(err)
	}
	planner := *base
	planner.Model = func(_ context.Context, _ string, _ []engine.Tool, results []engine.Result) (engine.ModelStep, error) {
		if results == nil {
			return engine.ModelStep{Calls: []engine.Invocation{{Name: "save_acceptance_plan", Args: json.RawMessage(`{}`)}}}, nil
		}
		if results[0].Name == "save_acceptance_plan" && strings.Contains(string(results[0].Value), "source review incomplete") {
			return engine.ModelStep{Calls: []engine.Invocation{{Name: "attach_intake_references", Args: json.RawMessage(`{"references":[{"claims":["/task_summary"],"source":"instruction.md","locator":"line:1","quote":"Sum"}]}`)}}}, nil
		}
		if results[0].Name == "attach_intake_references" {
			if string(results[0].Value) != "1" {
				return engine.ModelStep{}, fmt.Errorf("legacy migration: %s", results[0].Value)
			}
			return engine.ModelStep{Calls: []engine.Invocation{{Name: "read_citation_context", Args: json.RawMessage(`{}`)}}}, nil
		}
		if results[0].Name == "read_citation_context" {
			if !strings.Contains(string(results[0].Value), "Sum") {
				return engine.ModelStep{}, fmt.Errorf("missing source evidence: %s", results[0].Value)
			}
			return engine.ModelStep{Calls: []engine.Invocation{{Name: "assess_citation_context", Args: json.RawMessage(`{"reviews":[{"index":0,"status":"partial","reason":"Sum does not specify precision.","search_terms":"rounding precision"}]}`)}}}, nil
		}
		if results[0].Name == "assess_citation_context" {
			if strings.Contains(string(results[0].Value), "supplemental_candidates") {
				return engine.ModelStep{Calls: []engine.Invocation{{Name: "assess_citation_context", Args: json.RawMessage(`{"reviews":[{"index":0,"status":"partial","reason":"Sum does not specify precision.","supplemental_assessment":"No other catalog sources establish a rounding rule."}]}`)}}}, nil
			}
			if !strings.Contains(string(results[0].Value), "remaining") {
				return engine.ModelStep{}, fmt.Errorf("unexpected review response: %s", results[0].Value)
			}
			payload, _ := json.Marshal(row{"schema_version": "1.0", "tasks": acceptance})
			return engine.ModelStep{Calls: []engine.Invocation{{Name: "save_acceptance_plan", Args: payload}}}, nil
		}
		if results[0].Name == "save_acceptance_plan" {
			if !strings.Contains(string(results[0].Value), `"ok": true`) {
				return engine.ModelStep{}, fmt.Errorf("acceptance plan save: %s", results[0].Value)
			}
			return engine.ModelStep{Calls: []engine.Invocation{{Name: "workflow_finish", Args: json.RawMessage(`{}`)}}}, nil
		}
		return engine.ModelStep{Text: "saved"}, nil
	}
	path, err := PlanAcceptance(context.Background(), &planner, engine.Task{Instruction: "Sum"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	live := os.Getenv("RIVET_TEST_LIVE_CLAUDE") == "1"
	sessions := make(chan string, 32)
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
			if strings.HasPrefix(prompt, "Audit the candidate reusable lesson") {
				return engine.ModelStep{Text: `{"abstract":true}`}, nil
			}
			if strings.HasPrefix(prompt, "After-action review.") {
				return engine.ModelStep{Text: `{"lessons":[]}`}, nil
			}
			if strings.HasPrefix(prompt, "Reflect on this assigned defect") {
				if id != "a" || !strings.Contains(prompt, "wrong integer") {
					return engine.ModelStep{}, fmt.Errorf("unexpected rework lesson context")
				}
				return engine.ModelStep{Text: `{"issue_tags":["value-mismatch"],"pattern":"Wrong integer","check":"Read back the stored value"}`}, nil
			}
			if strings.HasPrefix(prompt, "Classify this assignment") {
				return engine.ModelStep{Text: `{"task_tags":["arithmetic","integer","file-output","calculation","validation"],"read_tags":[]}`}, nil
			}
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
			// The first output deliberately fails its planned Python assertion.
			// The same work session must see the real diagnostic before the
			// verifier can start; a newly created session would restart at call 1.
			if id == "a" && calls == 4 {
				if !strings.Contains(prompt, "wrong integer") {
					return engine.ModelStep{}, fmt.Errorf("missing automatic-test diagnostic")
				}
				return call("shell", row{"command": "echo 1 > " + dest}), nil
			}
			if id == "a" && calls == 5 {
				return engine.ModelStep{Text: `{"disposition":"modified","evidence":"corrected the stored integer"}`}, nil
			}
			switch calls {
			case 1:
				cmd := "echo " + map[string]string{"a": "1", "b": "2"}[id] + " > " + dest
				if id == "a" {
					cmd = "echo 0 > " + dest
				}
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
	lessonDir := t.TempDir()
	t.Setenv("RIVET_LESSONS_DIR", lessonDir)
	if !live {
		t.Setenv("RIVET_TRAINING", "true")
	}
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
	if !live {
		records, _, err := readTaskLessons(filepath.Join(lessonDir, "task-lessons"))
		if err != nil || len(records) != 1 || !contains(records[0].IssueTags, "value-mismatch") {
			t.Fatalf("missing tagged rework lesson: %v %v", records, err)
		}
		t.Setenv("RIVET_TRAINING", "false")
		for len(sessions) > 0 {
			<-sessions
		}
		var events []string
		factory := func(ctx context.Context, name string) (engine.Step, error) {
			events = append(events, name)
			if !strings.HasPrefix(name, "acceptance-") {
				return newModel(ctx, name)
			}
			id := strings.TrimPrefix(name, "acceptance-")
			var report row
			for _, entry := range acceptance {
				if entry["id"] == id {
					report = entry
				}
			}
			n := 0
			return func(_ context.Context, _ string, _ []engine.Tool, results []engine.Result) (engine.ModelStep, error) {
				n++
				switch n {
				case 1:
					payload, _ := json.Marshal(row{"schema_version": "1.0", "tasks": []row{report}})
					return engine.ModelStep{Calls: []engine.Invocation{{Name: "save_acceptance_plan", Args: payload}}}, nil
				case 2:
					if !strings.Contains(string(results[0].Value), `"ok": true`) {
						return engine.ModelStep{}, fmt.Errorf("scoped save: %s", results[0].Value)
					}
					return engine.ModelStep{Calls: []engine.Invocation{{Name: "workflow_finish", Args: json.RawMessage(`{}`)}}}, nil
				default:
					return engine.ModelStep{Text: "ready"}, nil
				}
			}, nil
		}
		draft, e := os.ReadFile(filepath.Join(dir, "final_task_plan.json"))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = DispatchReady(ctx, draft, json.RawMessage(intake), engine.Task{}, dir, base, factory, 1); e != nil {
			t.Fatal(e)
		}
		if len(events) != 9 || events[1] != "work-"+strings.TrimPrefix(events[0], "acceptance-") {
			t.Fatalf("worker delayed: %v", events)
		}
	}
	// A broken checker on the last node must block even independent root workers.
	var saved struct{ Tasks []assignment }
	if err := json.Unmarshal(plan, &saved); err != nil {
		t.Fatal(err)
	}
	last := saved.Tasks[len(saved.Tasks)-1]
	if err := os.WriteFile(last.Scripts[0].Path, []byte("pass"), 0644); err != nil {
		t.Fatal(err)
	}
	noSession := func(context.Context, string) (engine.Step, error) {
		t.Fatal("session opened before all checker preflights passed")
		return nil, nil
	}
	_, err = Dispatch(ctx, plan, json.RawMessage(`{"constraints":[]}`), engine.Task{}, dir, base, noSession, 2)
	if err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("expected checker integrity failure, got %v", err)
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

func TestUpstreamReportPausesBatchAndResumesSameConversation(t *testing.T) {
	var turns int
	w := workerSession{model: func(_ context.Context, prompt string, _ []engine.Tool, results []engine.Result) (engine.ModelStep, error) {
		turns++
		if turns == 1 {
			return engine.ModelStep{Calls: []engine.Invocation{
				{Name: "report_upstream_issue", Args: json.RawMessage(`{"task_id":"source","artifact":"geometry","evidence":"length in inches","correction":"convert to feet"}`)},
				{Name: "shell", Args: json.RawMessage(`{}`)},
			}}, nil
		}
		if prompt != "recheck input" || len(results) != 2 || !strings.Contains(string(results[1].Value), "paused") {
			return engine.ModelStep{}, fmt.Errorf("lost pause receipts or rework prompt: %s, %v", prompt, results)
		}
		return engine.ModelStep{Text: "impact confirmed"}, nil
	}}
	create := func() *engine.ToolLoop {
		l := &engine.ToolLoop{Catalog: []engine.Tool{{Name: "shell"}}, Execute: func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			t.Fatal("executed after report")
			return nil, nil
		}}
		withReports(l, &w, map[string]bool{"source": true})
		return l
	}
	_, err := create().Turn(context.Background(), engine.Turn{Tools: true, Prompt: "execute"})
	var issue *dispatch.UpstreamIssue
	if !errors.As(err, &issue) || issue.Producer != "source" || !strings.Contains(issue.Detail, "length in inches") {
		t.Fatal(err)
	}
	answer, err := create().Turn(context.Background(), engine.Turn{Tools: true, Prompt: "recheck input"})
	if err != nil || answer != "impact confirmed" {
		t.Fatal(answer, err)
	}
}

func TestSpecificationObjectionStaysOutOfDeliveryRework(t *testing.T) {
	objection := "The boundary example in the plan is contradictory."
	if trace := os.Getenv("RIVET_REPLAY_VERIFIER"); trace != "" {
		f, e := os.Open(trace)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		var turn struct{ Answer engine.ModelStep }
		if e = json.NewDecoder(f).Decode(&turn); e != nil || turn.Answer.Text == "" {
			t.Fatal("unusable archived verdict", e)
		}
		objection = turn.Answer.Text
	}
	replies := 0
	l := engine.ToolLoop{Model: func(context.Context, string, []engine.Tool, []engine.Result) (engine.ModelStep, error) {
		replies++
		return engine.ModelStep{Text: objection}, nil
	}}
	_, e := verifyChecks(context.Background(), &l, "verify the artifact", 1)
	var issue *specificationIssue
	if !errors.As(e, &issue) || replies != 3 {
		t.Fatal(e, replies)
	}
	if concreteDetail.MatchString("specification/contract") || !concreteDetail.MatchString("at /tmp/input") {
		t.Fatal("incorrect lesson detail filter")
	}
}
