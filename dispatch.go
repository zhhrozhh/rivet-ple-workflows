package pleworkflows

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"

	engine "github.com/zhhrozhh/rivet-engine"
	"github.com/zhhrozhh/rivet-engine/dispatch"
	"github.com/zhhrozhh/rivet-engine/workflow"
)

type artifact struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Contract string `json:"contract"`
}
type assignment struct {
	dispatch.Node
	Worker                     string
	Apps, Inputs, Requirements []string
	Outputs                    []artifact
	Checks                     []json.RawMessage
}
type sessionFactory func(context.Context, string) (engine.Step, error)

// Dispatch consumes the compiler's graph, including derived artifact edges and locks.
func Dispatch(ctx context.Context, plan, intake json.RawMessage, original engine.Task, dir string, base *engine.ToolLoop, session sessionFactory, limit int) (string, error) {
	var graph struct{ Tasks []json.RawMessage }
	var brief struct{ Constraints []json.RawMessage }
	if err := json.Unmarshal(plan, &graph); err != nil {
		return "", err
	}
	if err := json.Unmarshal(intake, &brief); err != nil {
		return "", err
	}
	library, err := workflow.ReadLibrary(files, "workflows")
	if err != nil {
		return "", err
	}
	workers := map[string]*workflow.Workflow{}
	for _, w := range library {
		workers[w.Name] = w
	}
	assignments := map[string]assignment{}
	nodes := make([]dispatch.Node, 0, len(graph.Tasks))
	artifacts := map[string]artifact{}
	owners := map[string]string{}
	for _, raw := range graph.Tasks {
		var a assignment
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", err
		}
		if workers[a.Worker] == nil || len(a.Checks) == 0 || len(a.Outputs) == 0 {
			return "", fmt.Errorf("%s: missing worker, checks or outputs", a.ID)
		}
		for _, out := range a.Outputs {
			if _, dup := artifacts[out.ID]; dup || out.ID == "" || path.Dir(out.Path) != path.Join(dir, "tasks", a.ID) {
				return "", fmt.Errorf("%s: invalid compiled artifact %q", a.ID, out.ID)
			}
			artifacts[out.ID] = out
			owners[out.ID] = a.ID
		}
		assignments[a.ID] = a
		nodes = append(nodes, a.Node)
	}
	prompts := map[string]string{}
	for i, n := range nodes {
		a := assignments[n.ID]
		inputs := map[string]artifact{}
		for _, id := range a.Inputs {
			v, ok := artifacts[id]
			if !ok || !contains(n.DependsOn, owners[id]) {
				return "", fmt.Errorf("%s: missing producer dependency for %s", a.ID, id)
			}
			inputs[id] = v
		}
		constraints := map[string]json.RawMessage{}
		for _, ref := range a.Requirements {
			index, e := strconv.Atoi(strings.TrimPrefix(ref, "/constraints/"))
			if e != nil || ref != fmt.Sprintf("/constraints/%d", index) || index < 0 || index >= len(brief.Constraints) {
				return "", fmt.Errorf("%s: invalid constraint reference %s", a.ID, ref)
			}
			constraints[ref] = brief.Constraints[index]
		}
		b, err := json.Marshal(map[string]interface{}{"assignment": graph.Tasks[i], "verified_input_artifacts": inputs, "constraints": constraints})
		if err != nil {
			return "", err
		}
		prompts[n.ID] = "Project context:\n" + original.Instruction + "\nWork only on the following assignment. Use the exact private output paths and publish only its declared targets. Create parent directories as needed.\n" + string(b)
	}
	makeLoop := func(ctx context.Context, id, phase string) (*engine.ToolLoop, error) {
		model, err := session(ctx, phase+"-"+id)
		if err != nil {
			return nil, err
		}
		apps := assignments[id].Apps
		l := &engine.ToolLoop{Model: model}
		for _, tool := range base.Catalog {
			if len(apps) == 0 && (tool.Name == "find_app_tools" || tool.Name == "call_app_tool") {
				continue
			}
			l.Catalog = append(l.Catalog, tool)
		}
		l.Execute = func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
			if name == "call_app_tool" {
				var request struct{ Server string }
				if json.Unmarshal(args, &request) != nil || !contains(apps, request.Server) {
					return nil, fmt.Errorf("undeclared app server")
				}
			}
			if name == "find_app_tools" {
				var request map[string]interface{}
				if err := json.Unmarshal(args, &request); err != nil {
					return nil, err
				}
				if request == nil {
					request = map[string]interface{}{}
				}
				request["allowed_servers"] = apps
				args, _ = json.Marshal(request)
			}
			return base.Call(ctx, name, args)
		}
		return l, nil
	}
	execute := func(ctx context.Context, id string) error {
		if _, err := intakeExec(ctx, base, "mkdir -p -- "+quote(path.Join(dir, "tasks", id))); err != nil {
			return err
		}
		l, err := makeLoop(ctx, id, "work")
		if err != nil {
			return err
		}
		a := assignments[id]
		_, err = l.RunDocument(ctx, workers[a.Worker], engine.Task{Instruction: prompts[id], Tools: a.Apps}, "Complete the assigned outputs and finish with a short handoff.")
		return err
	}
	var evidence sync.Map
	verify := func(ctx context.Context, id string) error {
		a := assignments[id]
		var paths []string
		for _, o := range a.Outputs {
			paths = append(paths, o.Path)
		}
		blob, _ := json.Marshal(map[string]interface{}{"paths": paths, "rules": map[string]interface{}{}})
		script, _ := files.ReadFile("validate_delivery.py")
		result, err := intakeExec(ctx, base, "python3 - "+quote(string(blob))+"<<'RIVET_CHECK'\n"+string(script)+"\nRIVET_CHECK")
		if err != nil {
			return err
		}
		var problems []string
		if err := json.Unmarshal([]byte(result), &problems); err != nil || result == "null" || len(problems) > 0 {
			return fmt.Errorf("artifact checks: %s", result)
		}
		l, err := makeLoop(ctx, id, "verify")
		if err != nil {
			return err
		}
		detail, err := verifyChecks(ctx, l, prompts[id], len(a.Checks))
		if err == nil {
			evidence.Store(id, detail)
		}
		return err
	}
	states, err := dispatch.Run(ctx, nodes, limit, execute, verify)
	evidence.Range(func(k, v interface{}) bool {
		id := k.(string)
		o := states[id]
		o.Detail = v.(string)
		states[id] = o
		return true
	})
	report, _ := json.Marshal(states)
	if err != nil {
		return string(report), fmt.Errorf("dispatch: %w: %s", err, report)
	}
	return string(report), nil
}
func contains(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func verifyChecks(ctx context.Context, l *engine.ToolLoop, prompt string, count int) (string, error) {
	passed := map[int]bool{}
	original := l.Execute
	l.Catalog = append(l.Catalog, engine.Tool{Name: "run_check", Description: "Run one read-only acceptance test in the task container. Use the zero-based check index and a command that inspects the real artifacts and exits nonzero on failure.", Schema: json.RawMessage(`{"type":"object","properties":{"index":{"type":"integer"},"command":{"type":"string"}},"required":["index","command"]}`)})
	l.Execute = func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		if name != "run_check" {
			return original(ctx, name, args)
		}
		var r struct {
			Index   *int
			Command string
		}
		if err := json.Unmarshal(args, &r); err != nil || r.Index == nil || *r.Index < 0 || *r.Index >= count || strings.TrimSpace(r.Command) == "" {
			return nil, fmt.Errorf("invalid acceptance test")
		}
		passed[*r.Index] = false
		request, _ := json.Marshal(map[string]interface{}{"command": r.Command, "timeout_sec": 120})
		result, err := original(ctx, "exec", request)
		if err != nil {
			return nil, err
		}
		var receipt struct {
			Exit     *int `json:"exit_code"`
			TimedOut bool `json:"timed_out"`
		}
		if err := json.Unmarshal(result, &receipt); err != nil {
			return nil, err
		}
		passed[*r.Index] = receipt.Exit != nil && *receipt.Exit == 0 && !receipt.TimedOut
		return result, nil
	}
	answer, err := l.Turn(ctx, engine.Turn{Prompt: prompt + "\nYou are the independent verifier. Inspect the saved outputs and any published targets without changing them. Test every declared pass condition using run_check (one zero-based index per check). Fail closed on missing evidence. Return JSON {\"passed\":true/false,\"evidence\":\"specific observations\"}.", Tools: true})
	if err != nil {
		return "", err
	}
	var verdict struct {
		Passed   bool
		Evidence string
	}
	if json.Unmarshal([]byte(engine.JSONText(answer)), &verdict) != nil || !verdict.Passed || strings.TrimSpace(verdict.Evidence) == "" {
		return "", fmt.Errorf("verifier rejected assignment: %s", answer)
	}
	for i := 0; i < count; i++ {
		if !passed[i] {
			return "", fmt.Errorf("check %d lacks a passing command receipt", i)
		}
	}
	return verdict.Evidence, nil
}
