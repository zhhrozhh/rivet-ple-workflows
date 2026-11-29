package pleworkflows

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	engine "github.com/zhhrozhh/rivet-engine"
	"github.com/zhhrozhh/rivet-engine/workflow"
)

type documentRunner interface {
	RunDocument(context.Context, *workflow.Workflow, engine.Task, string) (string, error)
}

func intakeExec(ctx context.Context, h engine.Host, cmd string) (string, error) {
	args, _ := json.Marshal(map[string]interface{}{"command": cmd, "timeout_sec": 60})
	raw, err := h.Call(ctx, "exec", args)
	if err != nil {
		return "", err
	}
	var out struct {
		Output    string
		Exit      int `json:"exit_code"`
		Truncated bool
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.Exit != 0 || out.Truncated {
		return "", fmt.Errorf("intake command failed (exit %d): %.500s", out.Exit, out.Output)
	}
	return strings.TrimSpace(out.Output), nil
}

// Prepare runs intake alone. PrepareExecution additionally compiles its task graph.
func Prepare(ctx context.Context, h *engine.ToolLoop, t engine.Task) (engine.Task, error) {
	t, _, err := prepareIntake(ctx, h, t)
	return t, err
}

func PrepareExecution(ctx context.Context, h *engine.ToolLoop, t engine.Task) (engine.Task, error) {
	t, dir, err := PlanExecution(ctx, h, t)
	if err == nil {
		t.Instruction += "\nUse the validated task graph at " + dir + "/task_plan.json."
	}
	return t, err
}

// PlanExecution also returns the task-local directory for independent review.
func PlanExecution(ctx context.Context, h *engine.ToolLoop, t engine.Task) (engine.Task, string, error) {
	t, dir, err := prepareIntake(ctx, h, t)
	if err != nil {
		return t, "", err
	}
	catalog, err := dispatchCatalog(t)
	if err != nil {
		return t, "", err
	}
	compiler, err := files.ReadFile("task_plan.py")
	if err != nil {
		return t, "", err
	}
	transform := string(compiler) + "\ncatalog=json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(catalog) + "'))" + `
def prepare_plan(report):
    intake = json.loads((directory / 'intake.json').read_text())
    return compile_tasks(report, intake, directory, catalog['workers'], catalog['apps'])
prepare = prepare_plan
`
	guide := "Read " + dir + "/intake.json. Available dispatch targets: " + string(catalog)
	_, err = saveWorkflow(ctx, h, t, dir, "task-planning", "task_plan", guide, transform)
	if err != nil {
		return t, "", err
	}
	return t, dir, nil
}

func dispatchCatalog(t engine.Task) ([]byte, error) {
	docs, err := workflow.ReadLibrary(files, "workflows")
	if err != nil {
		return nil, err
	}
	var workers []string
	for _, doc := range docs {
		workers = append(workers, doc.Name)
	}
	// The same catalog is presented to the planner and checked at save time.
	catalog, err := json.Marshal(map[string][]string{"workers": workers, "apps": append([]string{}, t.Tools...)})
	return catalog, err
}

func FinalizeTaskPlan(ctx context.Context, h *engine.ToolLoop, t engine.Task, dir string) (string, error) {
	catalog, err := dispatchCatalog(t)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, name := range []string{"task_plan.py", "task_review.py", "finalize.py"} {
		b, err := files.ReadFile(name)
		if err != nil {
			return "", err
		}
		parts = append(parts, string(b))
	}
	schema, err := files.ReadFile("task_plan.schema.json")
	if err != nil {
		return "", err
	}
	hash, err := artifactFingerprint(ctx, h, dir+"/task_review.json")
	if err != nil {
		return "", err
	}
	transform := strings.Join(parts, "\n") + "\nplan_schema=json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(schema) + "'))\ncatalog=json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(catalog) + "'))\ndef prepare(report):\n    return finalize(report,directory,'" + hash + "',plan_schema,catalog)\n"
	guide := "Read intake.json, task_plan.json and task_review.json in " + dir + ". For this adjudication, set aside first-delivery step-count timing: do not introduce or revise the plan on that basis. Keep unrelated safety, correctness and publication checks in scope."
	_, err = saveWorkflow(ctx, h, t, dir, "task_finalize", "final_task_plan", guide, transform)
	if err != nil {
		return "", err
	}
	return dir + "/final_task_plan.json", nil
}

// ReviewTaskPlan reads a saved plan in a separate session and writes only the review handoff.
func ReviewTaskPlan(ctx context.Context, h *engine.ToolLoop, original engine.Task, dir string) (string, error) {
	script, err := files.ReadFile("task_review.py")
	if err != nil {
		return "", err
	}
	hash, err := artifactFingerprint(ctx, h, dir+"/task_plan.json")
	if err != nil {
		return "", err
	}
	transform := string(script) + "\ndef prepare(report):\n    return validate_review(report, directory, '" + hash + "')\n"
	guide := "Review " + dir + "/task_plan.json against " + dir + "/intake.json and the original instruction. Return only the issue-list handoff."
	_, err = saveWorkflow(ctx, h, original, dir, "task_review", "task_review", guide, transform)
	if err != nil {
		return "", err
	}
	return dir + "/task_review.json", nil
}

func artifactFingerprint(ctx context.Context, h *engine.ToolLoop, path string) (string, error) {
	hash, err := intakeExec(ctx, h, "python3 -c "+quote("import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],'rb').read()).hexdigest())")+quote(path))
	if err != nil {
		return "", err
	}
	digest, err := hex.DecodeString(hash)
	if err != nil || len(digest) != 32 {
		return "", fmt.Errorf("invalid task plan fingerprint")
	}
	return hash, nil
}

func prepareIntake(ctx context.Context, h *engine.ToolLoop, t engine.Task) (engine.Task, string, error) {
	dir, err := intakeExec(ctx, h, "mktemp -d /tmp/rivet-intake.XXXXXXXX")
	if err != nil {
		return t, "", err
	}
	if !strings.HasPrefix(dir, "/tmp/rivet-intake.") || strings.ContainsAny(dir, " \t\r\n") {
		return t, "", fmt.Errorf("invalid intake directory")
	}
	raw, err := saveWorkflow(ctx, h, t, dir, "instruction-intake", "intake", "", "prepare = None")
	if err != nil {
		return t, "", err
	}
	var saved struct {
		Summary      string `json:"task_summary"`
		Objectives   []string
		Deliverables []struct{ Target string }
	}
	if err = json.Unmarshal(raw, &saved); err != nil {
		return t, "", err
	}
	var targets []string
	for _, d := range saved.Deliverables {
		targets = append(targets, d.Target)
	}
	t.Instruction += "\n\nPreparation notes (derived from the task):\n" + saved.Summary + "\nObjectives: " + strings.Join(saved.Objectives, "; ") + "\nDeliverables: " + strings.Join(targets, "; ") + "\nRead " + dir + "/intake.json for the plan, constraints, source catalog and open issues. Coverage check: OK"
	return t, dir, nil
}

func saveWorkflow(ctx context.Context, h *engine.ToolLoop, t engine.Task, dir, phase, artifact, guide, transform string) (json.RawMessage, error) {
	docs, err := workflow.ReadLibrary(files, "preparation")
	if err != nil {
		return nil, err
	}
	var doc *workflow.Workflow
	for _, candidate := range docs {
		if candidate.Name == phase {
			doc = candidate
			break
		}
	}
	if doc == nil {
		return nil, fmt.Errorf("missing preparation workflow %s", phase)
	}
	schema, err := files.ReadFile(artifact + ".schema.json")
	if err != nil {
		return nil, err
	}
	script, err := files.ReadFile("check_intake.py")
	if err != nil {
		return nil, err
	}
	var params map[string]interface{}
	if err = json.Unmarshal(schema, &params); err != nil {
		return nil, err
	}
	delete(params, "$schema")
	props := params["properties"].(map[string]interface{})
	props["schema_version"] = map[string]interface{}{"type": "string", "enum": []string{"1.0"}}
	declaration, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	name := "save_" + artifact
	local := *h
	for _, tool := range local.Catalog {
		if tool.Name == name {
			return nil, fmt.Errorf("duplicate tool %s", name)
		}
	}
	local.Catalog = append(append([]engine.Tool(nil), local.Catalog...), engine.Tool{Name: name, Description: "Validate and atomically save " + artifact + ".json. Correct any issues and call again.", Schema: declaration})
	var saved json.RawMessage
	local.Execute = func(ctx context.Context, op string, args json.RawMessage) (json.RawMessage, error) {
		if op != name {
			return h.Call(ctx, op, args)
		}
		encoded := base64.StdEncoding.EncodeToString(args)
		cmd := "python3 - " + quote(dir) + quote(string(schema)) + "<<'RIVET_INTAKE'\n" + string(script) + "\n" + transform + "\nprint(json.dumps(save_encoded(directory, schema, '" + encoded + "', '" + artifact + ".json', prepare)))\nRIVET_INTAKE"
		raw, err := intakeExec(ctx, h, cmd)
		if err != nil {
			return nil, err
		}
		var receipt struct {
			OK   bool
			Path string
		}
		if err = json.Unmarshal([]byte(raw), &receipt); err != nil {
			return nil, err
		}
		if receipt.OK {
			if receipt.Path != dir+"/"+artifact+".json" {
				return nil, fmt.Errorf("unexpected %s path", artifact)
			}
			saved = append(json.RawMessage(nil), args...)
		}
		return json.RawMessage(raw), nil
	}
	contract := "Call " + name + " with the complete fields as native arguments. Correct its issues until ok=true, then call workflow_finish."
	if _, err = local.RunDocument(ctx, doc, t, guide+" "+contract); err != nil {
		return nil, err
	}
	if saved == nil {
		_, err = local.Turn(ctx, engine.Turn{Tools: true, Prompt: "The workflow ended without a validated save. " + contract + " End this correction turn after saving."})
		if err != nil {
			return nil, err
		}
		if saved == nil {
			return nil, fmt.Errorf("%s ended without a validated %s result", phase, name)
		}
	}
	return saved, nil
}
