package pleworkflows

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	engine "github.com/zhhrozhh/rivet-engine"
)

func TestCompletedRunLearning(t *testing.T) {
	dir, lessons := t.TempDir(), t.TempDir()
	t.Setenv("RIVET_LESSONS_DIR", lessons)
	feedback := "result was incomplete"
	calls, segments := 0, 0
	model := func(_ context.Context, p string, _ []engine.Tool, _ []engine.Result) (engine.ModelStep, error) {
		calls++
		var text string
		switch {
		case strings.Contains(p, "Inventory explicit"):
			text = `{"negatives":["missing result"]}`
		case strings.Contains(p, "Inspect this session segment"):
			segments++
			text = `{"observations":[{"observation":"lost at handoff","quote":"trace"}]}`
		case strings.Contains(p, "Return JSON with decisions"):
			text = `{"decisions":[{"feedback_items":[0],"finding":"missing result","cause":"first handoff omitted it; verifier accepted omission","evidence":[0,1],"status":"supported","lesson":{"task_tags":["planning","handoff","audit","verification","scope"],"issue_tags":["omission"],"pattern":"A requirement disappears at a handoff","check":"Trace each requirement to an independent acceptance check"}}],"limitations":""}`
		case strings.HasPrefix(p, "Audit the candidate"):
			text = `{"abstract":true}`
		default:
			t.Fatalf("unexpected prompt %s", p)
		}
		return engine.ModelStep{Text: text}, nil
	}
	write := func(name, body string) {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	t.Setenv("RIVET_TRAINING", "true")
	if _, e := LearnCompletedRun(ctx, dir, feedback, model); e == nil || calls != 0 {
		t.Fatal("unfinished run accepted")
	}
	write("completed.json", `{"version":1,"status":"completed","sessions":["planner","verifier"]}`)
	write("0001.jsonl", `{"prompt":"trace"}`)
	write("0002.jsonl", `{"answer":"trace"}`)
	t.Setenv("RIVET_TRAINING", "false")
	if _, e := LearnCompletedRun(ctx, dir, feedback, model); e == nil || calls != 0 {
		t.Fatal("training off accepted")
	}
	t.Setenv("RIVET_TRAINING", "true")
	path, e := LearnCompletedRun(ctx, dir, feedback, model)
	if e != nil || segments != 2 {
		t.Fatal(path, e, segments)
	}
	b, e := os.ReadFile(path)
	if e != nil || !json.Valid(b) {
		t.Fatal(e)
	}
	records, _, e := readTaskLessons(filepath.Join(lessons, "task-lessons"))
	if e != nil || len(records) != 1 {
		t.Fatal(records, e)
	}
}

func TestSpecificLessonRejectedBeforePublication(t *testing.T) {
	dir := t.TempDir()
	item := taskLesson{TaskTags: []string{"planning", "audit", "handoff", "execution", "geometry"}, IssueTags: []string{"counting"}, Pattern: "Panel S14 needs 2 embeds", Check: "Read drawing.pdf"}
	payload, _ := json.Marshal(item)
	l := engine.ToolLoop{Model: func(_ context.Context, p string, _ []engine.Tool, _ []engine.Result) (engine.ModelStep, error) {
		if strings.HasPrefix(p, "Audit") {
			return engine.ModelStep{Text: `{"abstract":true}`}, nil
		}
		return engine.ModelStep{Text: string(payload)}, nil
	}}
	if e := publishAbstractLesson(context.Background(), &l, dir, &item); e == nil {
		t.Fatal("specific lesson published")
	}
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) > 0 {
		t.Fatal(entries, e)
	}
}

func TestTerminalArchiveRequiresMeasuredFeedback(t *testing.T) {
	t.Setenv("RIVET_TRAINING", "true")
	t.Setenv("RIVET_LESSONS_DIR", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "terminal.json"), []byte(`{"version":1,"status":"failed","sessions":["worker"],"outcome":"failed"}`), 0600); err != nil {
		t.Fatal(err)
	}
	model := func(context.Context, string, []engine.Tool, []engine.Result) (engine.ModelStep, error) {
		t.Fatal("model was called without grading evidence")
		return engine.ModelStep{}, nil
	}
	if _, err := LearnCompletedRun(context.Background(), dir, "not graded", model); err == nil {
		t.Fatal("accepted ungraded failed run")
	}
}
