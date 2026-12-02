package pleworkflows

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	engine "github.com/zhhrozhh/rivet-engine"
	"github.com/zhhrozhh/rivet-engine/dispatch"
)

func TestCheckerFailureOwnership(t *testing.T) {
	const original = "import json\nfrom pathlib import Path\nvalue=json.loads(Path(%q).read_text())\nlookup={'pass':1}\nlookup[value]\n"
	const repair = `import json
def check(outputs):
    v=json.loads(outputs['x'].read_text())
    return [] if v['status']=='pass' else ['status must be pass']
def make_fixture(outputs,valid):
    outputs['x'].write_text(json.dumps({'status':'pass' if valid else 'fail'}))
    return 'status must be pass'
`
	for _, owner := range []string{"delivery", "checker", "undetermined", "broken_repair"} {
		t.Run(owner, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "data.json")
			if err := os.WriteFile(dest, []byte(`{"status":"pass"}`), 0600); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(dir, "check.py")
			src := fmt.Sprintf(original, dest)
			if err := os.WriteFile(p, []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			a := assignment{Scripts: []acceptanceScript{{p, fmt.Sprintf("%x", sha256.Sum256([]byte(src)))}}, Outputs: []artifact{{ID: "x", Path: dest}}}
			a.ID = "sample"
			base := &engine.ToolLoop{Execute: func(ctx context.Context, _ string, args json.RawMessage) (json.RawMessage, error) {
				var req struct{ Command string }
				if err := json.Unmarshal(args, &req); err != nil {
					return nil, err
				}
				b, err := exec.CommandContext(ctx, "sh", "-c", req.Command).CombinedOutput()
				code := 0
				if err != nil {
					var e *exec.ExitError
					if !errors.As(err, &e) {
						return nil, err
					}
					code = e.ExitCode()
				}
				return json.Marshal(map[string]interface{}{"output": string(b), "exit_code": code})
			}}
			sessions := 0
			contract := "artifact x must contain a status string"
			if owner == "delivery" {
				contract = "artifact x must be a string"
			}
			factory := func(_ context.Context, id string) (engine.Step, error) {
				if id != "checker-sample" {
					t.Fatalf("wrong session: %s", id)
				}
				sessions++
				return func(_ context.Context, prompt string, _ []engine.Tool, _ []engine.Result) (engine.ModelStep, error) {
					if !strings.Contains(prompt, contract) || !strings.Contains(prompt, "TypeError") {
						t.Fatal("missing contract/traceback")
					}
					d := diagnosis{Owner: owner, Evidence: contract, Observed: "x contains an object with status=pass", Replacement: repair}
					if owner == "broken_repair" {
						d.Owner = "checker"
						d.Replacement = "raise SystemExit(0)"
					}
					b, _ := json.Marshal(d)
					return engine.ModelStep{Text: string(b)}, nil
				}, nil
			}
			revisions := map[string]checkerRevision{}
			run := func() error { return runScripts(context.Background(), base, a, contract, dir, factory, revisions) }
			err := run()
			var rework *dispatch.Rework
			switch owner {
			case "checker":
				if err != nil || len(revisions) != 1 {
					t.Fatal(err, revisions)
				}
				if err = os.WriteFile(dest, []byte(`{"status":"fail"}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err = run(); !errors.As(err, &rework) {
					t.Fatalf("true violation after repair: %v", err)
				}
			case "delivery":
				if !errors.As(err, &rework) {
					t.Fatal(err)
				}
			default:
				if err == nil || errors.As(err, &rework) {
					t.Fatalf("unexpected verdict %v", err)
				}
			}
			if sessions != 1 {
				t.Fatalf("diagnosed %d times", sessions)
			}
		})
	}
}

func TestPeerPredicateAtRuntime(t *testing.T) {
	dir := t.TempDir()
	source := artifact{ID: "geometry", Path: filepath.Join(dir, "geometry.json")}
	result := artifact{ID: "summary", Path: filepath.Join(dir, "summary.json")}
	a := assignment{Inputs: []string{"geometry"}, Outputs: []artifact{result}, Checks: []json.RawMessage{
		json.RawMessage(`{"output":"summary","rule":{"basis_kind":"explicit","predicates":[{"pointer":"/ids/*","operator":"equals_artifact","expected_json":"{\"artifact\":\"geometry\",\"pointer\":\"/ids/*\"}"}]}}`),
	}}
	all := map[string]artifact{"geometry": source, "summary": result}
	base := &engine.ToolLoop{Execute: func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		var req struct{ Command string }
		if err := json.Unmarshal(args, &req); err != nil {
			return nil, err
		}
		out, err := exec.CommandContext(ctx, "sh", "-c", req.Command).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("%w: %s", err, out)
		}
		return json.Marshal(map[string]interface{}{"exit_code": 0, "output": string(out)})
	}}
	for _, out := range []artifact{source, result} {
		if err := os.WriteFile(out.Path, []byte(`{"ids":[1,2]}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := runPredicates(context.Background(), base, a, all); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(result.Path, []byte(`{"ids":[1,3]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var rework *dispatch.Rework
	if err := runPredicates(context.Background(), base, a, all); !errors.As(err, &rework) || !strings.Contains(err.Error(), "peer [1, 2]") {
		t.Fatalf("missing peer diagnostic: %v", err)
	}
}
