package pleworkflows

import (
	"context"
	engine "github.com/zhhrozhh/rivet-engine"
	"github.com/zhhrozhh/rivet-engine/workflow"
	"os"
	"strings"
	"testing"
)

func TestReviewPolicyModes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RIVET_LESSONS_DIR", dir)
	t.Setenv("RIVET_TRAINING", "true")
	t.Setenv("RIVET_FAST", "false")
	p, e := loadReviewPolicy()
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	h := &engine.ToolLoop{Model: func(context.Context, string, []engine.Tool, []engine.Result) (engine.ModelStep, error) {
		calls++
		if calls == 1 {
			return engine.ModelStep{Text: `{"lessons":[]}`}, nil
		}
		return engine.ModelStep{Text: `{"lessons":[{"pattern":"Unchecked assumption","check":"Trace the governing exception","findings":[1,2]}]}`}, nil
	}}
	if e = p.reflect(context.Background(), h, "two findings", 2); e != nil || calls != 2 {
		t.Fatalf("reflect %v %d", e, calls)
	}
	for _, fast := range []string{"false", "true"} {
		t.Setenv("RIVET_FAST", fast)
		t.Setenv("RIVET_TRAINING", "false")
		p, e = loadReviewPolicy()
		if e != nil || !strings.Contains(p.summary, "2 | Unchecked assumption") {
			t.Fatal(p, e)
		}
		docs, e := workflow.ReadLibrary(files, "preparation")
		if e != nil {
			t.Fatal(e)
		}
		for _, doc := range docs {
			if doc.Name == "task_review" {
				d := p.document(doc)
				if (len(d.Parsed.Steps) == 1) != (fast == "true") || !d.Parsed.Steps[len(d.Parsed.Steps)-1].Final {
					t.Fatal(d.Body)
				}
			}
		}
		if e = p.reflect(context.Background(), nil, "", 0); e != nil {
			t.Fatal(e)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal(entries)
	}
}
